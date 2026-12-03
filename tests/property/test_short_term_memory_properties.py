from hypothesis import given, settings
from hypothesis import strategies as st

from agentnexus.memory.short_term import ShortTermMemory


@given(st.lists(st.text(max_size=120), max_size=40), st.integers(min_value=1, max_value=10))
@settings(max_examples=150)
def test_incremental_token_accounting_matches_a_recount(texts, max_messages):
    memory = ShortTermMemory(max_messages=max_messages)
    for text in texts:
        memory.append("user", text)
    assert len(memory.get_all()) <= max_messages
    assert memory.token_count >= 0
    assert memory.token_count == memory.estimate_tokens()


@given(st.lists(st.text(min_size=1, max_size=80), min_size=4, max_size=20), st.integers(0, 3))
@settings(max_examples=120)
def test_compaction_preserves_summary_and_recent_tail(texts, keep_recent):
    memory = ShortTermMemory(max_messages=30)
    for text in texts:
        memory.append("user", text)
    tail = memory.get_all()[-keep_recent:] if keep_recent else []
    memory.compact("summary text", keep_recent=keep_recent)
    assert memory.get_summary() == "summary text"
    if keep_recent:
        assert memory.get_all()[-keep_recent:] == tail
    assert memory.token_count == memory.estimate_tokens()


@given(st.lists(st.text(max_size=60), max_size=40))
@settings(max_examples=100)
def test_replacing_the_snapshot_recomputes_tokens(texts):
    messages = [{"role": "user", "content": text, "ts": 0.0} for text in texts]
    memory = ShortTermMemory(max_messages=100)
    memory.replace_messages(messages)
    assert memory.token_count == memory.estimate_tokens()
    assert [message["content"] for message in memory.get_all()] == texts
