> **[中文](Wiki-System-Detailed.md) | [English](Wiki-System-Detailed.en.md)**

# 📚 Wiki Knowledge System (Detailed)

## Overview

The Wiki system is a structured knowledge layer above RAG. The current Go implementation deterministically derives statements from RAG chunks, computes trust mechanically, and routes queries by confidence. Key capabilities:

- **Mechanical verification**: Jaccard string overlap + embedding cosine similarity, no LLM calls, reproducible.
- **Confidence routing**: a page-level rule tree decides direct answer, with sources, with disclaimer, or RAG fallback.
- **Trust propagation**: dependents inherit the minimum confidence on degradation and are re-verified on recovery.
- **Calibration**: grid search over human-labeled samples with a confusion matrix.

Entry points: `go/internal/wiki/service.go`, `calibrate.go`, `propagation.go`, `store.go`.

## Architecture

```
┌─────────────────────────────────────────────────────────────┐
│                        WikiService                           │
│  ┌──────────┐  ┌──────────┐  ┌──────────┐  ┌──────────┐   │
│  │Ingestion │→│ Verifier │→│ Router   │→│ Store    │   │
│  │(chunks)  │  │(mechanical)│ │(rules) │  │(SQLite)  │   │
│  └──────────┘  └──────────┘  └──────────┘  └──────────┘   │
│       │              │             │             │           │
│       ▼              ▼             ▼             ▼           │
│  ┌──────────┐  ┌──────────┐  ┌──────────┐  ┌──────────┐   │
│  │Propagation│ │ Linter  │  │Calibration│ │ RAG      │   │
│  │ Engine   │  │(3 checks)│ │(grid)     │  │ Service  │   │
│  └──────────┘  └──────────┘  └──────────┘  └──────────┘   │
└─────────────────────────────────────────────────────────────┘
```

## Data Model

**File**: `go/internal/wiki/service.go`

### Page

```go
type Page struct {
    PageID               string
    Title                string
    PageType             string
    Content              string
    Statements           []Statement
    Confidence           string
    Flags                []string
    SourceNamespace      string
    Metadata             map[string]any
    CanonicalDefinitions map[string]CanonicalDefinition
    CreatedAt            string
    UpdatedAt            string
}
```

### Statement

```go
type Statement struct {
    StatementID       string
    PageID            string
    Text              string
    SynthesisLevel    string
    SourceChunkIDs    []string
    CanonicalTerm     *string
    VerifiedSynthesis *string
    Metadata          map[string]any
    CreatedAt         string
    UpdatedAt         string
}
```

### CanonicalDefinition

```go
type CanonicalDefinition struct {
    Definitions      []map[string]any
    Consensus        *string
    Divergence       float64
    LastRecalculated string
}
```

### Enums

**SynthesisLevel**

| Level | Trust rank | Verification |
|------|----------|----------|
| `direct_quote` | 3 | Jaccard ≥ 0.6 |
| `paraphrase` | 2 | Jaccard ≥ 0.4 and cosine ≥ 0.7, or cosine ≥ 0.7 |
| `cross_reference` | 1 | At least 2 sources with cosine ≥ 0.35 |
| `synthesis` | 0 | No valid source |

**ConfidenceLevel**

| Level | Meaning | Query routing |
|------|------|----------|
| `high` | 80%+ high-trust statements | Use Wiki directly |
| `medium` | 50%+ high-trust | Wiki + source chunks |
| `low` | Contains synthesis | Wiki + disclaimer |
| `untrusted` | Supported by router | RAG fallback; never emitted by current computation |

## Ingestion

**Entry**: `Service.Ingest(sourceText, sourceURI, namespace, pageType)`

1. `RAG.Catalog.ChunksForSource(sourceURI)` loads chunks already ingested for the document.
2. Each chunk becomes a Statement: text truncated to 500 chars, `SynthesisLevel="direct_quote"`, `SourceChunkIDs=[chunkID]`.
3. If there are no chunks, one `synthesis` statement is created from the first 500 chars of the source.
4. Page content is the first 2000 chars; title is the sourceURI file name.
5. `verifyPage()` sets `VerifiedSynthesis` on every statement.
6. `computeConfidence()` computes page confidence.
7. If a page with the same title exists in the namespace, its page_id is reused, old statements are deleted, and new ones replace them.
8. `UpsertPage` + `UpsertStatement` per statement.
9. `OnRAGIngest(chunkIDs)` triggers chunk → statement re-verification.

The current Go ingestion does not call an LLM to generate pages, statements, or canonical definitions. The schema retains the fields needed for such extensions.

## Mechanical Verifier

**Entry**: `verifyStatement(statement, chunkTexts, settings, embedder)`

### Single source

```go
jac := jaccardSimilarity(statement.Text, primary)
if jac >= settings.WikiJaccardDirectQuote { return "direct_quote" }
if jac >= settings.WikiJaccardParaphrase {
    if cosine >= settings.WikiCosineParaphrase { return "paraphrase" }
    return "cross_reference"
}
if cosine >= settings.WikiCosineParaphrase { return "paraphrase" }
```

### Multiple sources

```go
valid := 0
for _, id := range statement.SourceChunkIDs {
    if cosine(statement.Text, chunkTexts[id]) >= settings.WikiCosineSource {
        valid++
    }
}
if valid > 1 { return "cross_reference" }
return "synthesis"
```

### Tokenization

`verifierTokens()` splits on non-alphanumeric whitespace:

- Chinese characters become individual tokens;
- contiguous English words/numbers stay whole;
- punctuation is stripped.

`jaccardSimilarity()` uses token-set intersection/union; `cosineSimilarity()` encodes both texts and computes a normalized dot product.

### Thresholds

| Config | Default |
|------|------|
| `wiki_jaccard_direct_quote` | 0.6 |
| `wiki_jaccard_paraphrase` | 0.4 |
| `wiki_cosine_paraphrase` | 0.7 |
| `wiki_cosine_source` | 0.35 |

## Confidence Router

**Entry**: `computeConfidence(page)`

Rules in order:

1. No statements → `high` (empty pages are treated as high confidence).
2. High-trust (direct_quote / paraphrase) ratio ≥ 0.8 → `high`.
3. Ratio ≥ 0.5 → `medium`.
4. Any `synthesis` → `low`.
5. Otherwise → `medium`.

**Routing** `route(confidence)`:

```go
case "untrusted": return "fallback_to_rag"
case "high":      return "use_wiki"
case "medium":    return "use_wiki_with_sources"
default:          return "use_wiki_with_disclaimer"
```

`Query()` behavior:

1. `forceRAG` immediately runs `RAG.Search(... view="section")`.
2. `Store.SearchPages(namespace, question, 5)` scores pages by query-term occurrences in title, content, and statements.
3. Take the highest-scoring page; no page or no match falls back to RAG.
4. High/medium/low confidence return joined statement text; low adds the disclaimer.
5. `SourceChunks` aggregates chunk IDs from all statements.
6. RAG fallback answer is the first result's `ContextText`, otherwise `Text`.

## Propagation Engine

**File**: `go/internal/wiki/propagation.go`

### Degradation

`PropagateDegradation(pageID, depth)`:

- stops at depth 3;
- iterates `ListDependents(pageID)`;
- `confidence = min(dependent.Confidence, source.Confidence)`;
- if changed, `UpdatePageConfidence(dependentID, confidence, "depends_on_degraded_page:"+sourceID)`;
- recurses.

### Recovery

`PropagateRecovery(pageID, depth)`:

- does not directly restore dependents;
- calls `reverifyPage()` for each dependent, re-verifying statements and recomputing confidence;
- recurses to depth 3.

### RAG → Wiki

`OnChunkUpdate(chunkIDs)`:

1. `FindStatementsByChunks()` locates all statements referencing those chunks.
2. Re-run `verifyStatement`.
3. Compare old/new trust rank: degradation triggers `PropagateDegradation`, recovery triggers `PropagateRecovery`.
4. Recompute confidence for every affected page.

The dependency graph is stored in `wiki_dependency_graph`; `AddDependency` writes edges. Current ingestion does not create dependency edges automatically.

## Lint System

**Entry**: `Service.Lint(namespace, enqueue)`

| Check | Implementation | Priority | Enqueue condition |
|------|------|--------|----------|
| Low-confidence page | confidence is `low`/`untrusted` | P2 | Always |
| Definition conflict | same term consensus cosine < 0.4 across pages | P1 | When canonical_definitions exist |
| Semantic drift | statement vs canonical consensus cosine < `wiki_drift_threshold` | P2 | Statement has canonical_term and definition has consensus |
| Coverage | RAG chunk not referenced by any statement | P3 | At most 20, page_id empty |

With `enqueue=true`, `Store.EnqueueReview(pageID, statementID, description, priority, deadline)` is called; deadlines use `wiki_review_sla_p{1,2,3}_days`.

### Review processing

- `review list` filters by status and orders by priority/creation time.
- `review resolve` marks the item `resolved`.
- `review process` reads pending items, marks overdue ones `resolved`, and returns `{"item_id", "action": "auto_resolved"}`.

There is no `auto_degraded` status, and overdue items do not automatically degrade pages.

## Calibration

**Entry**: `Service.Calibrate(samples)`

Grid:

- `jaccard_direct_quote`: 0.5, 0.55, 0.6, 0.65, 0.7, 0.75, 0.8
- `jaccard_paraphrase`: 0.3, 0.35, 0.4, 0.45, 0.5, 0.55 (must be lower than direct)
- `cosine_paraphrase`: 0.5, 0.6, 0.7, 0.8, 0.85
- `cosine_source`: fixed at 0.35

Objective: `errorTotal*100 + mistakes`, where error is the accumulated trust-rank difference. The best result is stored in `wiki_calibration` and returns:

- `false_degradation_rate`: predicted rank below human rank;
- `miss_rate`: predicted rank above human rank;
- `misclassified`: number of rank mismatches;
- `rounds`: number of combinations (210).

Empty samples return defaults `{0.6, 0.4, 0.7, 0.35}`, a zeroed confusion matrix, and `rounds=0`.

## Storage

**File**: `go/internal/wiki/store.go`

Shares `rag_catalog.db` with the RAG catalog:

| Table | Key columns |
|----|--------|
| `wiki_pages` | page_id, title, page_type, confidence, flags_json, metadata_json |
| `wiki_statements` | statement_id, page_id, text, synthesis_level, source_chunk_ids_json, verified_synthesis_level |
| `wiki_canonical_definitions` | page_id, term, definitions_json, consensus, divergence |
| `wiki_dependency_graph` | source_page_id, dependent_page_id, relation_type |
| `wiki_review_queue` | item_id, priority, page_id, statement_id, status, deadline |
| `wiki_calibration` | thresholds_json, confusion_matrix_json, sample_size, calibrated_at |

`SearchPages()` is not vector search: it loads up to 500 pages in the namespace and orders them by query-term occurrences. Semantic retrieval happens in the RAG fallback path.

## Configuration

| Config | Default | Description |
|------|------|------|
| `wiki_enabled` | false | Enable the Wiki module |
| `wiki_namespace` | `"wiki"` | Default namespace for server APIs |
| `wiki_jaccard_direct_quote` | 0.6 | direct_quote threshold |
| `wiki_jaccard_paraphrase` | 0.4 | paraphrase Jaccard threshold |
| `wiki_cosine_paraphrase` | 0.7 | paraphrase cosine threshold |
| `wiki_cosine_source` | 0.35 | cross_reference source threshold |
| `wiki_drift_threshold` | 0.5 | drift detection threshold |
| `wiki_propagation_max_depth` | 3 | Config field; the engine currently hardcodes 3 |
| `wiki_calibration_retrigger_pct` | 0.5 | Config field; no automatic recalibration |
| `wiki_review_sla_p1_days` | 7 | P1 review deadline |
| `wiki_review_sla_p2_days` | 14 | P2 review deadline |
| `wiki_review_sla_p3_days` | 30 | P3 review deadline |

## Known Limits

- Ingestion does not summarize with an LLM; page quality depends on RAG chunk quality.
- `untrusted` exists only in routing and schema; the current verifier never emits it.
- Definition-conflict and drift checks depend on `canonical_definitions`, which default ingestion does not populate.
- `review process` only closes overdue items; it does not auto-degrade.
- Query candidate pages use keyword counts, not vector retrieval.
