"""SkillRecommender — ranks skills by relevance without making routing decisions.

The recommender scores and ranks candidate skills based on metadata alignment,
fuzzy matching, intent extraction, and semantic similarity. It does NOT decide
whether to activate a skill — that decision is made by the LLM with access to
conversation context and user preferences.
"""

from __future__ import annotations

from dataclasses import dataclass, field, replace
from typing import Any, Callable

from agentnexus.skills.registry import SkillEntry
from agentnexus.skills.router.normalize import tokenize
from agentnexus.skills.router.parse import extract_intent_signals
from agentnexus.skills.router.rank import (
    adaptive_shortlist_len,
    best_candidate_is_intent_confident,
    cosine_similarity,
    rerank_with_intent,
    score_example_similarity,
    score_fuzzy_match,
    score_indexed_entry,
    score_metadata_alignment,
)
from agentnexus.skills.router.retrieve import build_index, entries_signature
from agentnexus.skills.router.types import (
    IndexedSkillMetadata,
    IntentSignals,
    SkillRoute,
    SkillRouteDecision,
    SkillRouterIndex,
)


def format_reason(entry: SkillEntry, matched: list[str], score: float) -> str:
    terms = ", ".join(matched[:8]) or "-"
    return f"{entry.qualified_id} matched metadata terms: {terms} (score={score:.1f})"


@dataclass
class _QueryScoreContext:
    """Per-query inputs shared by all index scorers."""
    terms: set[str]
    idf: dict[str, float]
    intent: IntentSignals
    query_embedding: list[float] | None


@dataclass
class _ItemScoreState:
    """Per-candidate accumulator written by the scorer chain (reset per item)."""
    base_score: float = 0.0
    semantic_score: float = 0.0
    matched: list[str] = field(default_factory=list)


def _clean_matched_terms(route: SkillRoute) -> set[str]:
    """Query-side terms a candidate matched (unwrap fuzzy markers, drop semantic)."""
    terms: set[str] = set()
    for term in route.matched_terms:
        if term.startswith("semantic_match("):
            continue
        if term.startswith("fuzzy("):
            term = term[len("fuzzy("):].split("→")[0]
        terms.add(term)
    return terms


def _select_distinct_intent_candidates(
    text: str, candidates: list[SkillRoute],
) -> list[SkillRoute]:
    """Pick candidates covering disjoint query terms, ordered by first mention.

    Disjointness prevents one intent with overlapping vocabulary from being
    split into two; position ordering makes the first-mentioned intent primary.
    """
    selected: list[tuple[int, SkillRoute]] = []
    used_terms: set[str] = set()
    for cand in candidates:
        terms = _clean_matched_terms(cand)
        if not terms or not terms.isdisjoint(used_terms):
            continue
        positions = [text.find(t) for t in terms if text.find(t) >= 0]
        earliest = min(positions) if positions else len(text)
        selected.append((earliest, cand))
        used_terms |= terms
    selected.sort(key=lambda x: x[0])
    return [cand for _, cand in selected]


class SkillRecommender:
    """Rank skills by relevance to a user query.

    This class only recommends — it does not decide whether to activate
    a skill. The LLM makes that decision with full context.
    """

    def __init__(
        self,
        *,
        min_score: float = 2.0,
        margin: float = 0.75,
        max_terms: int = 8,
        max_candidates: int = 8,
        use_embeddings: bool = True,
        keyword_weight: float = 0.6,
        semantic_weight: float = 0.4,
        semantic_threshold: float = 0.3,
        semantic_shortlist: int = 16,
    ):
        self.min_score = min_score
        self.margin = margin
        self.max_terms = max_terms
        self.max_candidates = max_candidates
        self.use_embeddings = use_embeddings
        self.keyword_weight = keyword_weight
        self.semantic_weight = semantic_weight
        self.semantic_threshold = semantic_threshold
        self.semantic_shortlist = max(0, semantic_shortlist)
        self.index = SkillRouterIndex.build([], compute_embeddings=False)
        self._query_cache: dict[str, list[float]] = {}
        self._lexical_scorers: list[
            Callable[[_QueryScoreContext, IndexedSkillMetadata, _ItemScoreState], None]
        ] = [
            self._score_keyword_exact,
            self._score_metadata,
            self._score_example,
        ]

    def rebuild(
        self,
        entries: list[SkillEntry],
        *,
        compute_embeddings: bool | None = None,
        embeddings: list[tuple[float, ...]] | None = None,
    ) -> None:
        self.index = build_index(
            entries,
            compute_embeddings=self.use_embeddings if compute_embeddings is None else compute_embeddings,
            embeddings=embeddings,
        )
        self._query_cache.clear()

    def rank(
        self, text: str, entries: list[SkillEntry] | None = None,
    ) -> list[SkillRoute]:
        """Return top-K candidate skills ranked by relevance.

        Does NOT make routing decisions — only recommends.
        Returns an empty list if no skills match.
        """
        if entries is not None:
            signature = entries_signature(entries)
            if signature != self.index.signature:
                self.rebuild(entries)
        return self._rank_indexed(text)

    def apply_embeddings(self, entries: list[SkillEntry], embeddings: list[tuple[float, ...]]) -> None:
        """Attach precomputed vectors without re-tokenizing the index."""
        index = self.index
        if len(index.items) != len(entries) or index.signature != entries_signature(entries):
            self.rebuild(entries, embeddings=embeddings)
            return
        items = tuple(
            replace(item, embedding=tuple(embedding))
            for item, embedding in zip(index.items, embeddings)
        )
        self.index = SkillRouterIndex(items=items, idf=index.idf, signature=index.signature)
        self._query_cache.clear()

    def rank_indexed(self, text: str) -> list[SkillRoute]:
        """Rank against the already-built index without rechecking the entries."""
        return self._rank_indexed(text)

    def _rank_indexed(self, text: str) -> list[SkillRoute]:
        """Score all indexed skills and return top-K sorted by score."""
        index = self.index
        query_terms = set(tokenize(text))
        meaningful = {
            t for t in query_terms
            if len(t) >= 2 or ("一" <= t <= "鿿") or ("가" <= t <= "힯")
        }
        if not meaningful:
            return []

        has_item_embeddings = any(item.embedding for item in index.items)
        query_embedding = (
            self._get_query_embedding(text)
            if self.use_embeddings and has_item_embeddings else None
        )
        intent = extract_intent_signals(text, meaningful)
        ctx = _QueryScoreContext(
            terms=meaningful,
            idf=index.idf,
            intent=intent,
            query_embedding=query_embedding,
        )

        states: list[tuple[IndexedSkillMetadata, _ItemScoreState]] = []
        for item in index.items:
            state = _ItemScoreState()
            for scorer in self._lexical_scorers:
                scorer(ctx, item, state)
            states.append((item, state))

        strongest = max((state.base_score for _, state in states), default=0.0)
        fuzzy_all = strongest < self.min_score or len(states) <= 50
        for item, state in states:
            if fuzzy_all or state.base_score > 0:
                self._score_fuzzy(ctx, item, state)

        if query_embedding and self.semantic_shortlist:
            shortlist = sorted(states, key=lambda pair: pair[1].base_score, reverse=True)
            for item, state in shortlist[: self.semantic_shortlist]:
                self._score_semantic(ctx, item, state)

        scored: list[SkillRoute] = []
        for item, state in states:
            base_score = state.base_score
            semantic_score = state.semantic_score
            has_signal = (
                base_score > 0 or semantic_score > self.semantic_threshold
            )
            if has_signal:
                combined_score = self._combine_scores(base_score, semantic_score)
                enhanced = self._enhance_matched_terms(
                    state.matched, meaningful, item, semantic_score,
                )
                scored.append(SkillRoute(
                    entry=item.entry,
                    score=combined_score,
                    matched_terms=tuple(enhanced[: self.max_terms]),
                    reason=format_reason(item.entry, enhanced, combined_score),
                ))

        if not scored:
            return []

        scored.sort(key=lambda r: r.score, reverse=True)

        if len(scored) > 1:
            scored = rerank_with_intent(scored, intent, index)

        keep = adaptive_shortlist_len(
            [r.score for r in scored],
            min_k=min(3, self.max_candidates),
            max_k=self.max_candidates,
        )
        return [r for r in scored[:keep] if r.score >= self.min_score]

    def _score_keyword_exact(
        self, ctx: _QueryScoreContext, item: IndexedSkillMetadata, state: _ItemScoreState,
    ) -> None:
        """Exact keyword match."""
        matched = sorted(ctx.terms & item.terms)
        state.matched.extend(matched)
        state.base_score += score_indexed_entry(ctx.terms, item, matched, ctx.idf)

    def _score_metadata(
        self, ctx: _QueryScoreContext, item: IndexedSkillMetadata, state: _ItemScoreState,
    ) -> None:
        """Structured metadata match."""
        state.base_score += score_metadata_alignment(
            ctx.terms, item, ctx.idf, fuzzy=False, intent=ctx.intent,
        )

    def _score_fuzzy(
        self, ctx: _QueryScoreContext, item: IndexedSkillMetadata, state: _ItemScoreState,
    ) -> None:
        """Fuzzy keyword match — short-circuits when an exact keyword hit exists.

        Only keyword and metadata scorers run before this one, and neither
        leaves terms in ``state.matched`` except the keyword scorer, so the
        accumulator is the exact-match list here.
        """
        if state.matched:
            return
        fuzzy_matched, fuzzy_score = score_fuzzy_match(ctx.terms, item, ctx.idf)
        state.matched.extend(fuzzy_matched)
        state.base_score += fuzzy_score

    def _score_example(
        self, ctx: _QueryScoreContext, item: IndexedSkillMetadata, state: _ItemScoreState,
    ) -> None:
        """Worked-example similarity."""
        example_matched, example_score = score_example_similarity(
            ctx.terms, item, ctx.idf,
        )
        state.matched.extend(example_matched)
        state.base_score += example_score

    def _score_semantic(
        self, ctx: _QueryScoreContext, item: IndexedSkillMetadata, state: _ItemScoreState,
    ) -> None:
        """Embedding cosine similarity."""
        if ctx.query_embedding and item.embedding:
            state.semantic_score = cosine_similarity(
                ctx.query_embedding, item.embedding,
            )

    def llm_rerank(
        self,
        text: str,
        candidates: list[SkillRoute],
        llm_client: Any = None,
    ) -> list[SkillRoute]:
        """Optional listwise LLM polish for close candidates (P2)."""
        if llm_client is None or len(candidates) < 2:
            return list(candidates)
        if candidates[0].score - candidates[1].score >= self.min_score * 0.75:
            return list(candidates)
        from agentnexus.skills.router.llm_fallback import rerank_with_llm

        return rerank_with_llm(text, list(candidates), llm_client)

    def _compute_confidence(
        self,
        scored: list[SkillRoute],
        intent: IntentSignals,
    ) -> float:
        """Compute confidence in [0, 1] for the top candidate."""
        if not scored:
            return 0.0
        best = scored[0]
        if best.score <= 0:
            return 0.0
        base = min(best.score / (self.min_score * 3), 1.0)
        if len(scored) > 1:
            margin = best.score - scored[1].score
            margin_bonus = min(margin / 1.5, 0.3)
        else:
            margin_bonus = 0.3
        intent_bonus = 0.0
        if intent.primary_action or intent.primary_object:
            intent_bonus = 0.1
        return min(base * 0.6 + margin_bonus + intent_bonus, 1.0)

    def _get_query_embedding(self, text: str) -> list[float] | None:
        if not text:
            return None
        cache_key = text.strip().lower()
        if cache_key in self._query_cache:
            return self._query_cache[cache_key]
        try:
            from agentnexus.rag.embeddings import embed_texts
            embedding = embed_texts([text])[0]
            self._query_cache[cache_key] = embedding
            if len(self._query_cache) > 1000:
                keys_to_remove = list(self._query_cache.keys())[:500]
                for key in keys_to_remove:
                    del self._query_cache[key]
            return embedding
        except Exception:
            return None

    def _combine_scores(self, keyword_score: float, semantic_score: float) -> float:
        if keyword_score <= 0 and semantic_score <= 0:
            return 0.0
        normalized_keyword = min(keyword_score / 10.0, 1.0)
        combined = (
            self.keyword_weight * normalized_keyword
            + self.semantic_weight * semantic_score
        )
        return combined * 10.0

    def _enhance_matched_terms(
        self,
        matched: list[str],
        query_terms: set[str],
        item: IndexedSkillMetadata,
        semantic_score: float,
    ) -> list[str]:
        enhanced = list(matched)
        if not matched and semantic_score > self.semantic_threshold:
            enhanced.append(f"semantic_match({semantic_score:.2f})")
        return enhanced

    def _top2_gap(self, candidates: list[SkillRoute]) -> float | None:
        """Score gap between the top two candidates (None when fewer than two)."""
        if len(candidates) < 2:
            return None
        return candidates[0].score - candidates[1].score

    def _intent_breaks_tie(
        self,
        best: SkillRoute,
        runner_up: SkillRoute,
        intent: IntentSignals,
    ) -> bool:
        """Whether intent signals confidently favor `best` over a close runner-up."""
        return best_candidate_is_intent_confident(best, runner_up, intent, self.index)

    def decide(self, text: str, entries: list[SkillEntry]) -> SkillRouteDecision:
        """Backward-compat: return a SkillRouteDecision from ranking."""
        candidates = self.rank(text, entries)
        if not candidates:
            return SkillRouteDecision(None, (), False, "no candidates", mode="abstain")
        best = candidates[0]
        intent = extract_intent_signals(text, set(tokenize(text)))
        confidence = self._compute_confidence(candidates, intent)
        if intent.priority_mode == "parallel" and len(candidates) > 1:
            selected = _select_distinct_intent_candidates(text, candidates)
            if len(selected) > 1:
                return SkillRouteDecision(
                    selected[0], tuple(candidates), False, selected[0].reason,
                    mode="multi_intent", confidence=confidence,
                    secondary_skills=tuple(c.entry.qualified_id for c in selected[1:]),
                )
        gap = self._top2_gap(candidates)
        if gap is not None and gap < self.min_score * 0.375:
            if self._intent_breaks_tie(best, candidates[1], intent):
                return SkillRouteDecision(
                    best, tuple(candidates), False, best.reason,
                    mode="single", confidence=confidence,
                )
            return SkillRouteDecision(
                None, tuple(candidates), True, "candidate scores are too close",
                mode="ambiguous", confidence=confidence,
            )
        return SkillRouteDecision(
            best, tuple(candidates), False, best.reason,
            mode="single", confidence=confidence,
        )

    def decide_indexed(self, text: str) -> SkillRouteDecision:
        """Backward-compat: decide using the current index."""
        return self.decide(text, None)

    def route(self, text: str, entries: list[SkillEntry]) -> SkillRoute | None:
        """Backward-compat: return top candidate or None."""
        candidates = self.rank(text, entries)
        return candidates[0] if candidates else None

    def route_with_llm(
        self,
        text: str,
        entries: list[SkillEntry],
        llm_client: Any = None,
        candidates: list[SkillRoute] | None = None,
    ) -> SkillRoute | None:
        """Rank (or reuse a caller's ranking), then fall back to the LLM when close."""
        candidates = self.rank(text, entries) if candidates is None else candidates
        if not candidates:
            return None
        if len(candidates) == 1:
            return candidates[0]
        gap = self._top2_gap(candidates)
        if gap is not None and gap >= self.margin:
            return candidates[0]
        intent = extract_intent_signals(text, set(tokenize(text)))
        if self._intent_breaks_tie(candidates[0], candidates[1], intent):
            return candidates[0]
        if llm_client is None:
            return None
        from agentnexus.skills.router.llm_fallback import route_with_llm as _rwl
        return _rwl(text, tuple(candidates), "recommender top candidates", llm_client)


SkillRouter = SkillRecommender
