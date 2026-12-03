from hypothesis import given, settings
from hypothesis import strategies as st

from agentnexus.services.subagents import TERMINAL_STATUSES, SubagentRegistry, _sanitize_name

STATUSES = ["thinking", "running", "cancelling", "waiting", "completed", "failed", "interrupted"]


@given(st.lists(st.tuples(st.sampled_from(STATUSES), st.booleans()), max_size=40))
@settings(max_examples=150)
def test_terminal_status_is_absorbing_and_finished_at_is_stable(updates):
    registry = SubagentRegistry()
    entry = registry.register("s1", "r1", "worker", "tester", "task")
    terminal_seen = False
    finished_at = None
    for status, cancel in updates:
        if cancel:
            entry.cancel_event.set()
        before = entry.status
        registry.update(entry, status=status, steps_used=len(updates))
        if terminal_seen:
            assert entry.status == before
            assert entry.finished_at == finished_at
        if entry.status in TERMINAL_STATUSES:
            terminal_seen = True
            finished_at = entry.finished_at
            assert finished_at is not None


@given(st.lists(st.text(min_size=1, max_size=80), max_size=30))
@settings(max_examples=100)
def test_registry_names_are_unique_and_sanitized(names):
    registry = SubagentRegistry()
    assigned = []
    for hint in names:
        entry = registry.register("s1", "r1", hint, "role", "task")
        assigned.append(entry.name)
        assert entry.name == _sanitize_name(entry.name)
        assert len(entry.name) <= 40
    assert len(assigned) == len(set(assigned))


@given(st.sampled_from(sorted(TERMINAL_STATUSES)))
@settings(max_examples=20)
def test_cancel_never_reopens_a_terminal_entry(status):
    registry = SubagentRegistry()
    entry = registry.register("s1", "r1", "worker", "role", "task")
    registry.update(entry, status=status)
    before = entry.status
    assert registry.cancel(entry.subagent_id) is False
    assert entry.status == before
