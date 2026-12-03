from pathlib import Path

from hypothesis import given, settings
from hypothesis import strategies as st

from agentnexus.skills.registry import SkillEntry
from agentnexus.skills.router.decide import SkillRecommender
from agentnexus.skills.workflow import Workflow


def _entry(skill_id, name, description):
    workflow = Workflow.model_validate({
        "id": skill_id,
        "version": "1",
        "display_name": name,
        "description": description,
        "prompt_profile": {"system": "react"},
        "tool_policy": {"max_risk": "low"},
        "steps": [{"type": "prompt", "id": "guide", "prompt": f"Use {name}."}],
        "success_criteria": ["Done."],
    })
    return SkillEntry("default", skill_id, name, description, Path("SKILL.md"), workflow, source_kind="skill")


ENTRIES = [
    _entry("docx", "DOCX", "Create edit inspect and format Microsoft Word documents"),
    _entry("pdf", "PDF", "Read split merge rotate and extract content from PDF files"),
    _entry("xlsx", "XLSX", "Analyze edit calculate formulas in spreadsheets"),
    _entry("pptx", "PPTX", "Create edit and inspect PowerPoint presentations"),
    _entry("code", "Code", "Write review debug and refactor source code"),
    _entry("search", "Search", "Full text web search with query expansion"),
]


@given(st.text(max_size=120))
@settings(max_examples=120)
def test_ranking_is_deterministic_ordered_and_unique(query):
    router = SkillRecommender(use_embeddings=False, max_candidates=4)
    router.rebuild(ENTRIES)
    first = router.rank(query, ENTRIES)
    second = router.rank(query, ENTRIES)
    assert [route.entry.qualified_id for route in first] == [route.entry.qualified_id for route in second]
    assert len(first) <= 4
    assert len({route.entry.qualified_id for route in first}) == len(first)
    assert [route.score for route in first] == sorted((route.score for route in first), reverse=True)
    assert all(route.score >= router.min_score for route in first)


@given(st.text(max_size=120))
@settings(max_examples=80)
def test_empty_queries_never_route(query):
    router = SkillRecommender(use_embeddings=False)
    router.rebuild(ENTRIES)
    if not query.strip():
        assert router.rank(query, ENTRIES) == []
