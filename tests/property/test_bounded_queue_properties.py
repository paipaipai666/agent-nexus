import queue

from hypothesis import given, settings
from hypothesis import strategies as st

from agentnexus.services.chat import _enqueue_bounded


@given(st.integers(min_value=1, max_value=50), st.integers(min_value=1, max_value=200))
@settings(max_examples=150)
def test_bounded_queue_never_exceeds_capacity_and_keeps_the_newest(capacity, events):
    target = queue.Queue(maxsize=capacity)
    for index in range(events):
        evicted = not _enqueue_bounded(target, index)
        assert target.qsize() <= capacity
        assert evicted is (index >= capacity)
    contents = []
    while not target.empty():
        contents.append(target.get_nowait())
    assert len(contents) == min(events, capacity)
    assert contents == list(range(max(0, events - capacity), events))
