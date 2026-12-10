# Formal verification

## Method

TLC checks the safety and liveness properties of the TLA+ models within
the constants in each configuration and the fairness assumptions in its
specification. The findings report records violations and their Go regression
coverage. [FINDINGS.md](FINDINGS.md)

`ReActTable.tla` mirrors the dispatch rows in Go's `TransferTable`. The model
derives its state and event sets from the rows. The Go suite checks every row
through `TestReActTableMatchesTLA`. When the table changes, that test prints the
updated contents to put in `ReActTable.tla`. [Go transition table](../go/internal/react/transitions.go)

## Toolchain

- TLA+ tools `v1.7.4` (TLC 2.19), jar in `formal/.tools/tla2tools.jar`,
  SHA256 `936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88`.
- Java 21 and Python 3.10 or later. The Python scripts use the standard library.
- The full check also uses the toolchain required by [`go/go.mod`](../go/go.mod).

## Reproduce

```bash
python formal/scripts/fetch_toolchain.py
python formal/scripts/check.py
```

`fetch_toolchain.py` verifies the cached jar and downloads a verified replacement
when needed. `check.py` runs the Go table check with `-count=1`, the tooling
tests, and every TLC configuration. A clean run prints `3/3 stages passed`.

To run the model checks on their own, use `python formal/scripts/run_tla.py`.

## Results

The suite runs 27 configurations. Eight configurations expect a counterexample.

| Module | Config | Properties checked | Result |
|---|---|---|---|
| `ReAct` | `ReAct.cfg` | type, queue bound, head validity, no halt, DONE queue empty, ANSWER has answer, DONE has answer or abort | pass |
| `ReAct` | `ReActAnswer.cfg` | DONE implies an answer | violated, expected |
| `ReActPolicy` | `ReActPolicy.cfg` | bounds, strategy monotonicity, termination, DONE absorbing | pass |
| `ToolGovernance` | `ToolGovernance.cfg` | gate order, rate bound, executed implies allowed, audit after outcome, at most one execution | pass |
| `ToolGovernance` | `ToolGovernanceReplay.cfg` | replaying a completed tool call violates the execution bound | violated, expected |
| `ConfirmChannel` | `ConfirmChannel.cfg` | run binding, executed implies allowed, decision stability, eventual decision | pass |
| `Collaboration` | `Collaboration.cfg` | delivery and question terminality, reply target, one reply, request uniqueness, closed inbox, no resurrection | pass |
| `RunLifecycle` | `RunLifecycle.cfg` | terminal immutability, persist only after terminal, bounded retries, eventual terminal and storage settlement | pass |
| `RunLifecycle` | `RunLifecycleFail.cfg` | same with storage unavailable | pass |
| `Submission` | `Submission.cfg` | one run id, cancel before start, receipt/run consistency, no duplicate run, eventual settlement | pass |
| `StreamResume` | `StreamResume.cfg` | sequence bounds, delivered prefixes, run isolation, eventual catch-up or disconnect | pass |
| `StreamResume` | `StreamResumeStalled.cfg` | event delivery can stall with pending events when delivery fairness is removed | violated, expected |
| `StreamResume` | `StreamResumeTokenStalled.cfg` | token delivery can stall with pending tokens when delivery fairness is removed | violated, expected |
| `CircuitBreaker` | `CircuitBreaker.cfg` | state domain, failure bound, half-open after backoff, one probe in flight, eventual exit from open | pass |
| `CircuitBreaker` | `CircuitBreakerStalled.cfg` | a breaker can stay open when recovery fairness is removed | violated, expected |
| `CircuitBreaker` | `CircuitBreakerProbe.cfg` | at most one half-open probe | pass |
| `CircuitBreaker` | `CircuitBreakerProbeRacy.cfg` | ungated half-open admission violates one-probe bound | violated, expected |
| `Compaction` | `Compaction.cfg` | summary requires archive and drain, summary blocked while open, failure preserves tokens | pass |
| `McpLifecycle` | `McpLifecycle.cfg` | state domain, healthy has runtime, closed has no runtime, attempt and backoff bounds, closed terminal | pass |
| `McpLifecycle` | `McpLifecycleReconnect.cfg` | attempts reset after a successful reconnect | pass |
| `CapabilityProtocol` | `CapabilityProtocol.cfg` | discovery single-flight, status/owner agreement, evidence domain | pass |
| `CapabilityProtocol` | `CapabilityEvidence.cfg` | confirmed evidence is monotone | violated, expected policy probe |
| `WorkflowRuntime` | `WorkflowRuntime.cfg` | one running step, completed means all steps terminal, step terminality absorbing, eventual completion | pass |
| `DesktopSupervision` | `DesktopSupervision.cfg` | healthy has no recovery in flight, restart stops first, started recovery settles | pass |
| `DesktopSupervision` | `DesktopSupervisionStalled.cfg` | recovery can remain in flight when settlement fairness is removed | violated, expected |
| `Approvals` | `Approvals.cfg` | rejection keeps plan mode, approval disables, plan decision requires request, pending memory terminality | pass |
| `SubagentLifecycle` | `SubagentLifecycle.cfg` | terminal state and finish timestamp set together, first terminal result persists, eventual terminal under fair finish or cancel | pass |

## Bounds

Each `.cfg` declares the bounds for its run.

| Model | Constants |
|---|---|
| `ReAct` | queue length 1 |
| `ReActPolicy` | steps 3, retries 2, vetoes 2, degrades 3 |
| `Collaboration` | 2 children, 3 message slots, `MaxReq = 1` |
| `CircuitBreaker` | threshold 2, recovery 3, time 6, single-flight on except in `CircuitBreakerProbeRacy.cfg` |
| `McpLifecycle` | attempts 3 (2 for reconnect), delay 1 to 4, time 8 |
| `CapabilityProtocol` | backoff 2, time 4 |
| `WorkflowRuntime` | 3 steps |
| `StreamResume` | 3 events, 2 runs |

## Layout

```text
formal/
  tla/          TLA+ modules and TLC configs
  scripts/      TLC jar installation and verification entry points
  tests/        regression tests for tool installation and TLC results
  FINDINGS.md   violated properties and contract notes
```
