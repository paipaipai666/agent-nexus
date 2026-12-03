"""Drive the real FSM engine with a deterministic script and check its shape."""

from __future__ import annotations

from agentnexus.agents.fsm import StateMachine
from agentnexus.agents.react_transitions import TRANSFER_TABLE
from agentnexus.agents.react_types import (
    ExecutionContext,
    ReActEvent,
    ReActEventType,
    ReActState,
)

TABLE = {(row.state, row.event): row.next_state for row in TRANSFER_TABLE}


def _handlers() -> dict:
    rounds = {"count": 0}

    def on_init(ctx, event):
        return []

    def on_round(ctx, event):
        rounds["count"] += 1
        if rounds["count"] == 1:
            return [ReActEvent(ReActEventType.TOOLS_REQUESTED)]
        ctx.last_answer = "done"
        return [ReActEvent(ReActEventType.ANSWER_READY)]

    def on_round_advance(ctx, event):
        return []

    def on_tools_requested(ctx, event):
        return [ReActEvent(ReActEventType.TOOLS_DONE)]

    def on_answer_ready(ctx, event):
        return []

    def on_recover(ctx, event):
        return [ReActEvent(ReActEventType.ROUND_READY)]

    def on_vetoed(ctx, event):
        return []

    def on_error_abort(ctx, event):
        return []

    def on_emit_answer(ctx, event):
        return []

    return {
        "_on_init": on_init,
        "_on_round": on_round,
        "_on_round_advance": on_round_advance,
        "_on_tools_requested": on_tools_requested,
        "_on_answer_ready": on_answer_ready,
        "_on_recover": on_recover,
        "_on_vetoed": on_vetoed,
        "_on_error_abort": on_error_abort,
        "_on_emit_answer": on_emit_answer,
    }


def test_real_engine_follows_the_generated_table():
    fsm = StateMachine(TRANSFER_TABLE)
    observed: list[tuple[ReActState, ReActEventType | None, ReActState]] = []
    fsm.subscribe(lambda event, before, after: observed.append(
        (before, event.type if event is not None else None, after)
    ))
    context = ExecutionContext(question="trace")
    answer, _steps = fsm.run_loop(
        ReActEvent(ReActEventType.START),
        context,
        _handlers(),
    )
    assert fsm.current_state is ReActState.DONE
    assert answer == "done"
    assert observed
    for before, event, after in observed:
        assert TABLE.get((before, event)) == after

