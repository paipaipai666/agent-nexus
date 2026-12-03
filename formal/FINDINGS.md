# Findings

F1, F2, and F5 are fixed. F3 is a design decision, not a code defect. F4 is a
contract note. Each finding states what was checked, the evidence, the fix or
the decision, and the tests that guard it.

## F1. Terminal subagent status can regress to `cancelling`

**Status.** Fixed.
**Severity.** Medium.

Before the fix, `SubagentRegistry.update` wrote whatever `status` the caller passed
(`agentnexus/services/subagents.py:93`). It only forces `cancelling` when the
cancel event is set and the current status is not terminal; it does not protect
a terminal status from a later non-terminal event.

A terminal event can be followed by a cancellation event in the same attempt.
`_run_selected_subagent_attempt` emits `cancelling` in its cleanup paths after
the attempt has already emitted `finished` (`agentnexus/tools/subagent.py:345`,
`agentnexus/tools/subagent.py:383`). `ChatService._subagent_emit` forwards that
status into the registry (`agentnexus/services/chat.py:444`).

Reproduce:

```bash
python -m pytest formal/tests/test_state_regressions.py::test_terminal_subagent_status_does_not_regress -q
```

The test now passes. `SubagentRegistry.update` ignores any status change once
the entry is terminal, while still accepting non-status fields and preserving
`finished_at`. The registry is the shared sink for every event path, so the
producer cleanup order was left unchanged. `tests/unit/test_subagent_visibility.py`
also guards the same behavior with `test_terminal_subagent_status_is_absorbing`.

## F2. The half-open circuit admits concurrent probes

**Status.** Fixed.
**Severity.** Medium.

Before the fix, `CircuitBreaker.should_allow` returned `True` in `HALF_OPEN` and moves `OPEN` to
`HALF_OPEN` without a single-flight gate
(`agentnexus/memory/circuit_breaker.py:98`). Two callers can therefore both be
admitted. `record_failure` in `HALF_OPEN` reopens the circuit
(`agentnexus/memory/circuit_breaker.py:117`), while a concurrent success can
close it. The docstring describes a single "probe", but the implementation has
no lock or `probe_in_flight` flag.

TLC counterexample before the fix (`formal/tla/CircuitBreakerProbe.cfg`):

```text
closed --failure--> closed --failure--> open
open --tick x3--> open --CallExpired--> half_open (probes=1)
half_open --CallHalfOpen--> half_open (probes=2)
```

Reproduce:

```bash
python -m pytest formal/tests/test_state_regressions.py::test_half_open_admits_one_probe -q
```

The breaker now holds an `RLock` and a single `_probe_in_flight` flag.
`_admit` grants one half-open probe; other callers receive `False` or
`CircuitOpenError` until `record_success` or `record_failure` clears the flag.
`CircuitBreakerProbe.cfg` now passes `AtMostOneProbe` and `HalfOpenHasProbe`.
`CircuitBreakerProbeRacy.cfg` sets `SingleFlight = FALSE` and still produces the
`probes = 2` counterexample, so the config can falsify the property rather than
restating it. The deterministic test is no longer `xfail`, and
`tests/unit/test_circuit_breaker.py` adds a sequential case plus an eight-thread
case that asserts exactly one admission.

## F3. Confirmed capability evidence is last-write-wins

**Status.** Design decision, not fixed.
**Severity.** Low to medium, depending on whether revocation is intended.

`CapabilityDiscovery._run` merges a new probe over the cached result with
`{**current.result, **evidence.values}`
(`agentnexus/core/capability_discovery.py:210`). `record` overwrites a
different confirmed value without a threshold
(`agentnexus/core/capability_discovery.py:183`). A forced re-probe can
therefore turn a confirmed `false` into `true`, or a confirmed `true` into
`false`.

TLC counterexample (`formal/tla/CapabilityEvidence.cfg`):

```text
unknown --Start--> probing --FinishReady(tool_calling=false)--> ready
ready --ForceStart--> probing --FinishReady(tool_calling=true)--> ready
```

Reproduce:

```bash
python -m pytest formal/tests/test_state_regressions.py::test_confirmed_evidence_is_monotone -q
```

The test records `true`, then `false`, and asserts the confirmed value stays
`true`; it is marked `xfail(strict=True)`.

The cache is keyed by endpoint, model, and credential, so this is not
cross-endpoint pollution. The current behavior is deliberate: explicit
rejection evidence is persisted, and manual refresh can re-confirm a value.
`tests/unit/test_capability_evidence.py::test_forced_refresh_failure_keeps_each_confirmed_fact`
already asserts that explicit evidence survives a transient refresh failure.
`EvidenceMonotone` therefore encodes a policy the product does not claim; the
expected violation is retained as a policy probe, and the strict xfail remains.
If revocation protection is wanted later, use a cache v3 with separate
`confirmed` and `last_probe` maps and a two-explicit-rejection threshold for
downgrades.

## F4. `DONE` does not imply an answer

**Status.** Confirmed by TLC. Contract note, not a defect.
**Severity.** Informational.

The FSM reaches `DONE` through `RECOVER + ABORT` and returns `ctx.last_answer`,
which can be `None` (`agentnexus/agents/fsm.py:92`). `_on_error_abort` returns
no event (`agentnexus/agents/re_act_agent.py:961`). The turn layer maps an empty
answer to `empty_answer` (`agentnexus/services/turn.py:152`), so the user still
gets a persisted outcome.

TLC counterexample (`formal/tla/ReActAnswer.cfg`):

```text
INIT --START--> AWAIT_MODEL --FAULT--> RECOVER --ABORT--> DONE
last_answer = FALSE, aborted = TRUE
```

The main `ReAct.cfg` checks the weaker, true contract
`DONE => last_answer \/ aborted`. Direction, not applied: if the distinction
matters to a caller, split the terminal state into `DONE_ANSWER` and
`DONE_ABORT`, or document `ReActResult.answer is None` on fatal abort.

## F5. Mailbox veto bypasses the hook-veto cap

**Status.** Fixed. Code reading plus deterministic tests.
**Severity.** Medium, conditional on a child that never terminates.

Before the fix, `_fire_agent_stop` asked the collaboration mailbox before the hook veto counter
(`agentnexus/agents/re_act_agent.py:978`). A mailbox veto returns a reason
immediately and does not increment `stop_vetoes`, so the `>= 2` cap at
`agentnexus/agents/re_act_agent.py:980` does not apply. `before_finish` waits
while the run is active and no non-progress message is pending
(`agentnexus/services/collaboration.py:97`), then returns true while children
remain active.

Consequence: a parent cannot emit an answer while a child remains active, even
after the hook-veto budget is exhausted. `tools/subagent.py` now bounds the
post-grace wait with `_CANCEL_GRACE_SEC` and abandons a worker that ignores
cancel. `CollaborationRun` has a `finish_timeout`; `before_finish` closes the
run with `parent_wait_timeout` when the deadline expires and returns false so
the parent can emit. `test_parent_finish_deadline_allows_answer` covers the
deadline; the existing `test_parent_finalization_waits_without_new_model_rounds`
still covers the normal wait. The mailbox-veto loop itself still has no TLA+
model; the deadline is the guard.

## Modeling correction: MCP reconnect attempts

An early `McpLifecycle` model kept `attempts` across a successful reconnect and
reported `ReconnectAvailable` as violated. Code review showed the model was
wrong: `disconnect_server` pops the old runtime
(`agentnexus/tools/mcp/lifecycle.py:127`) and `connect_server` creates a new
`ServerRuntime` (`agentnexus/tools/mcp/lifecycle.py:83`), so
`reconnect_attempts` starts at zero after a successful reconnect. The model now
resets `attempts` on `ConnectOk` and `ProbeOk`, and
`McpLifecycleReconnect.cfg` passes. This is a modeling correction, not a
product finding.

## Verification limits

- The models are abstractions. No refinement proof connects every Python branch
  to a TLA+ action or a Lean definition.
- TLC properties hold inside the constants listed in `README.md`. Unbounded
  parameters are not proven.
- The generated-table drift check covers the ReAct table only. Status sets,
  thresholds, and protocol constants are hand-mirrored; a status-set edit can
  drift without failing the pipeline.
- Deterministic conformance covers the FSM engine, the subagent registry, the
  circuit breaker, the capability cache, and the mailbox finish deadline.
  Concurrent protocols are model-checked, not exercised against the live
  server.
- The mailbox-veto loop has no TLA+ module or Lean theorem; its deadline is
  covered by a deterministic test.
- F1, F2, and F5 are fixed. F3 is intentionally unchanged as a policy decision,
  and F4 is a contract note.