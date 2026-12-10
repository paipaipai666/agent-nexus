# Findings

F1 and F2 have Go regression coverage. F3 records a policy decision and F4
records the ReAct termination contract. F5 documents a historical fix in the
Python backend.

## F1. Late cancellation can overwrite a terminal subagent result

The original Python registry could process a `cancelling` event after a worker
had already emitted `finished`. The Go port had a similar race.
`Runtime.CancelSubagent` overwrote a completed or failed record, and worker
cleanup could then overwrite a cancelled record with `failed`.

Cancellation and worker completion now finalize the record under the same lock.
The first terminal transition records the outcome and finish time. A later
cancel returns the recorded status, and a late worker exit leaves the cancelled
record intact. `SubagentLifecycle.cfg` checks terminal absorption and the finish
timestamp invariant.

```bash
go -C go test ./internal/app -run '^TestCancelSubagent' -count=1
```

Repeated cancellations also exposed incorrect provider failure accounting.
A request cancelled by its caller now exits without increasing the provider's
failure count. Genuine provider failures still trigger cooldown. The Go
client tests exercise both cases.

## F2. The half-open circuit admits concurrent probes

Before the original fix, the circuit breaker admitted two callers in
`HALF_OPEN`. One caller could reopen the circuit on failure while a concurrent
success could close it.

TLC produced this counterexample. It remains reproducible in
`CircuitBreakerProbeRacy.cfg` with `SingleFlight = FALSE`.

```text
closed --failure--> closed --failure--> open
open --tick x3--> open --CallExpired--> half_open (probes=1)
half_open --CallHalfOpen--> half_open (probes=2)
```

The Go breaker guards admission with a mutex and tracks one probe in flight.
The Go tests cover sequential and concurrent callers. The model checks
`AtMostOneProbe` and `HalfOpenHasProbe` in `CircuitBreakerProbe.cfg`.

```bash
go -C go test ./internal/memory -run '^TestCircuitBreaker(HalfOpenSingleFlight|ConcurrentProbe)Port$' -count=1
```

## F3. Confirmed capability evidence is last-write-wins

The original Python cache was keyed by endpoint, model and credential.
An explicit rejection could update the cache, and a manual refresh could
confirm the value again. The TLC suite retains the expected `EvidenceMonotone`
violation in `CapabilityEvidence.cfg` as a probe of that policy.

```text
unknown --Start--> probing --FinishReady(tool_calling=false)--> ready
ready --ForceStart--> probing --FinishReady(tool_calling=true)--> ready
```

## F4. DONE can follow a fatal abort

`ReActAnswer.cfg` produces a counterexample to the claim that `DONE` always
implies an answer.

```text
INIT --START--> AWAIT_MODEL --FAULT--> RECOVER --ABORT--> DONE
last_answer = FALSE, aborted = TRUE
```

The main `ReAct.cfg` checks `DONE => last_answer \/ aborted`. The Go regression
drives the same fatal path through the real state machine.

```bash
go -C go test ./internal/react -run '^TestTransferTableFatalFaultReachesDone$' -count=1
```

## F5. Mailbox veto bypassed the hook-veto cap

In the Python backend, the stop hook asked the collaboration mailbox before
incrementing its hook-veto counter. The mailbox could keep the parent waiting
while any child remained active. A child that ignored cancellation could
therefore prevent the parent from answering after exhausting the hook budget.

The Python fix bounded the post-cancellation wait with `_CANCEL_GRACE_SEC` and
closed the collaboration run with `parent_wait_timeout` after its finish
deadline. The old backend's deterministic tests covered the deadline and
normal wait.

## Modeling correction for MCP reconnect attempts

An early `McpLifecycle` model preserved `attempts` across a successful
reconnect and reported a violation of `ReconnectAvailable`. In the original
implementation, disconnect removed the runtime and connect created a new one
with an attempt count of zero. The model resets `attempts` on `ConnectOk` and
`ProbeOk`. `McpLifecycleReconnect.cfg` checks that behavior.

## TLC runner and liveness checks

The runner used substring matching for expected violations. A violation of
`AtMostOneProbeShadow` could therefore satisfy an expectation for
`AtMostOneProbe`. The runner now checks the exit status and exact diagnostic
and verifies that each configuration on disk has one registered case. The jar
installer can replace a corrupt cache of the expected size and publishes a
download after verifying its size and SHA256.

The original recovery and delivery formulas could pass in their initial
states. The current formulas start from an open breaker, in-flight desktop
recovery, or pending stream data. Four stalled configurations remove the
fairness assumptions and produce counterexamples to those progress properties.
The normal configurations check recovery and stream catch-up under their
declared fairness assumptions. Stream isolation also checks that another run's
traffic leaves the current run's delivery state intact.

`ToolGovernance` originally tracked execution with a boolean, so repeating an
execution could leave the tracked value unchanged and satisfy `NoDoubleExecute`.
It now counts executions. `ToolGovernanceReplay.cfg` demonstrates that repeating
a completed call violates the bound.

## Verification limits

TLC results apply to each configuration's bounded model. The ReAct conformance
test compares the dispatch table to the Go implementation. The other models
describe protocol behavior through hand-written transitions, with the Go
regressions above exercising specific implementation paths.
