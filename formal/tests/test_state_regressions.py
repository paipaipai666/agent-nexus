"""Deterministic checks for findings the TLA+ models surfaced."""

from __future__ import annotations

import pytest

from agentnexus.agents.fsm import StateMachine
from agentnexus.agents.react_transitions import TRANSFER_TABLE
from agentnexus.agents.react_types import (
    ExecutionContext,
    ReActEvent,
    ReActEventType,
    ReActState,
)
from agentnexus.core import capability_discovery
from agentnexus.memory.circuit_breaker import CircuitBreaker, CircuitState
from agentnexus.services.subagents import SubagentRegistry
from agentnexus.services.turn import TurnRuntime


def test_abort_reaches_done_without_an_answer():
    def on_init(ctx, event):
        return []

    def on_round(ctx, event):
        return [ReActEvent(ReActEventType.FAULT, {"fatal": True, "detail": "fatal"})]

    def on_recover(ctx, event):
        return [ReActEvent(ReActEventType.ABORT)]

    def empty(ctx, event):
        return []

    handlers = {
        "_on_init": on_init,
        "_on_round": on_round,
        "_on_round_advance": empty,
        "_on_tools_requested": empty,
        "_on_answer_ready": empty,
        "_on_recover": on_recover,
        "_on_vetoed": empty,
        "_on_error_abort": empty,
        "_on_emit_answer": empty,
    }
    fsm = StateMachine(TRANSFER_TABLE)
    context = ExecutionContext(question="abort")
    answer, _steps = fsm.run_loop(ReActEvent(ReActEventType.START), context, handlers)
    assert fsm.current_state is ReActState.DONE
    assert answer is None


def test_turn_terminal_status_is_immutable():
    turn = TurnRuntime(run_id="run", session_id="session", question="question")
    turn.finish("answer")
    assert turn.record_snapshot.status == "finished"
    turn.fail("later failure")
    assert turn.record_snapshot.status == "finished"


def test_terminal_subagent_status_does_not_regress():
    registry = SubagentRegistry()
    entry = registry.register("session", "run", "worker", "explorer", "task")
    registry.update(entry, status="completed")
    registry.update(entry, status="cancelling")
    assert entry.status == "completed"


def test_half_open_admits_one_probe():
    breaker = CircuitBreaker(failure_threshold=1, recovery_seconds=0)
    breaker.record_failure()
    assert breaker.state is CircuitState.OPEN
    first = breaker.should_allow()
    second = breaker.should_allow()
    assert first is True
    assert second is False


@pytest.mark.xfail(reason="a later probe can overwrite confirmed evidence", strict=True)
def test_confirmed_evidence_is_monotone(tmp_path, monkeypatch):
    monkeypatch.setattr(capability_discovery, "get_config_dir", lambda: tmp_path)
    discovery = capability_discovery.CapabilityDiscovery("model", "https://endpoint", "key", {})
    discovery.record("tool_calling", True)
    discovery.record("tool_calling", False)
    result = discovery.snapshot().result or {}
    assert result.get("tool_calling") is True
