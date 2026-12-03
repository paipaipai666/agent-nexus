from hypothesis import given, settings
from hypothesis import strategies as st

from agentnexus.agents.fsm import StateMachine
from agentnexus.agents.react_transitions import TRANSFER_TABLE
from agentnexus.agents.react_types import ReActEventType, ReActState
from agentnexus.core.exceptions import FSMError


def test_every_state_has_an_exit_and_done_is_absorbing():
    keys = {(transition.state, transition.event) for transition in TRANSFER_TABLE}
    assert len(keys) == len(TRANSFER_TABLE)
    for state in ReActState:
        if state is not ReActState.DONE:
            assert any(key[0] is state for key in keys), f"{state.name} has no exit"
        for event in ReActEventType:
            transition = next((t for t in TRANSFER_TABLE if t.state is state and t.event is event), None)
            if transition is not None:
                assert transition.next_state in ReActState
            if state is ReActState.DONE:
                assert transition is None, f"DONE accepts {event.name}"


@given(st.lists(st.sampled_from(TRANSFER_TABLE), min_size=1))
@settings(max_examples=100)
def test_duplicate_transition_rows_are_always_rejected(rows):
    try:
        StateMachine(rows + [rows[-1]])
    except FSMError:
        return
    raise AssertionError("duplicate transition row was accepted")


@given(st.lists(st.sampled_from(list(ReActEventType)), max_size=40))
@settings(max_examples=100)
def test_lookup_never_returns_a_transition_from_another_state(events):
    machine = StateMachine(TRANSFER_TABLE)
    for event_type in events:
        for state in ReActState:
            machine._state = state
            transition = machine._lookup(type("Event", (), {"type": event_type})())
            if transition is not None:
                assert transition.state is state
                assert transition.next_state in ReActState
                assert transition.event in (None, event_type)
