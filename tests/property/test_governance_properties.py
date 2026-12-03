from hypothesis import given, settings
from hypothesis import strategies as st

from agentnexus.tools.registry import ToolMeta, ToolRegistry


@given(
    st.booleans(),
    st.booleans(),
    st.sampled_from(["tester", "intruder"]),
)
@settings(max_examples=100)
def test_denied_calls_never_run_and_always_leave_an_audit_entry(enabled, allowed, caller):
    calls = []
    audit = []
    registry = ToolRegistry(audit_log=audit)
    registry.register(
        ToolMeta(
            name="demo",
            description="demo",
            param_schema={},
            allowed_agents=["tester"] if not allowed else ["*"],
            enabled=enabled,
        ),
        lambda: calls.append(caller) or "ok",
    )
    try:
        before = len(audit)
        try:
            result = registry.invoke("demo", {}, caller=caller)
        except PermissionError:
            assert calls == []
        else:
            assert result == "ok"
            assert calls == [caller]
        assert len(audit) == before + 1
    finally:
        registry.close()


@given(st.integers(min_value=1, max_value=20), st.integers(min_value=0, max_value=25))
@settings(max_examples=60)
def test_rate_limit_is_enforced_without_running_over_budget(limit, attempted):
    calls = []
    audit = []
    registry = ToolRegistry(audit_log=audit)
    registry.register(
        ToolMeta(name="limited", description="limited", param_schema={}, rate_limit_per_min=limit),
        lambda: calls.append(1) or "ok",
    )
    try:
        for _ in range(attempted):
            try:
                registry.invoke("limited", {})
            except RuntimeError:
                pass
        assert len(calls) == min(attempted, limit)
        assert len(audit) == attempted
    finally:
        registry.close()
