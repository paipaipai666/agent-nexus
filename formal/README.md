# Formal verification

## Goal

Define the project's state machines and protocols in TLA+ and Lean 4, check
their safety and liveness properties, and record every violated property
without changing product code.

The companion report is `FINDINGS.md`.

## Method

Three layers, each with a different claim.

1. TLA+ models the transition tables, concurrency, and bounded liveness.
   TLC explores every reachable state inside the declared constants.
2. Lean 4 proves unbounded structural facts about the same finite state sets:
   totality, determinism, terminal absorption, no resurrection, monotone
   strategy rank, and confidence ordering.
3. Deterministic Python tests drive the real engine and the real finite
   machines, so a model that silently disagrees with the code fails.

The ReAct table is generated from `agentnexus/agents/react_transitions.py` by
`formal/scripts/extract_spec.py`. `--check` regenerates and diffs the committed
TLA+ and Lean copies, so a source edit that is not reflected in the models
fails the pipeline.

This is not a refinement proof of the Python implementation. The models are
hand-written abstractions; the generated table and the deterministic tests are
the bridge. Claims that are only model-level are labelled as such in
`FINDINGS.md`.

## Toolchain

- TLA+ tools `v1.7.4` (TLC 2.19), jar in `formal/.tools/tla2tools.jar`,
  SHA256 `936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88`.
- Java 21.
- Lean `4.36.0`, portable in `formal/.tools/lean-4.36.0-windows`, pinned by
  `formal/lean/lean-toolchain`.
- `formal/.tools/`, `formal/lean/.lake/`, and `formal/tla/states/` are
  git-ignored.

`formal/scripts/fetch_toolchain.py` downloads and verifies both toolchains with
HTTP range requests, because the release CDN resets long single-shot
connections. The download is resumable and checksum-verified.

## Reproduce

```bash
python formal/scripts/fetch_toolchain.py
python formal/scripts/check.py
python -m pytest formal/tests -q
```

`check.py` runs the generated-table drift check, all TLC cases, `lake build`,
and the deterministic tests. A clean run prints `4/4 stages passed`.

## Results

TLA+ cases, all executed in this repository (24 cases):

| Module | Config | Properties checked | Result |
|---|---|---|---|
| `ReAct` | `ReAct.cfg` | type, queue bound, head validity, no halt, DONE queue empty, ANSWER has answer, DONE has answer or abort | pass |
| `ReAct` | `ReActAnswer.cfg` | DONE implies an answer | violated, expected |
| `ReActPolicy` | `ReActPolicy.cfg` | bounds, strategy monotonicity, termination, DONE absorbing | pass |
| `ToolGovernance` | `ToolGovernance.cfg` | gate order, rate bound, executed implies allowed, audit after outcome | pass |
| `ConfirmChannel` | `ConfirmChannel.cfg` | run binding, executed implies allowed, decision stability, eventual decision | pass |
| `Collaboration` | `Collaboration.cfg` | delivery and question terminality, reply target, one reply, request uniqueness, closed inbox, no resurrection | pass |
| `RunLifecycle` | `RunLifecycle.cfg` | terminal immutability, persist only after terminal, bounded retries, eventual terminal and persisted | pass |
| `RunLifecycle` | `RunLifecycleFail.cfg` | same with storage unavailable | pass |
| `Submission` | `Submission.cfg` | one run id, cancel before start, receipt/run consistency, no duplicate run, eventual settlement | pass |
| `StreamResume` | `StreamResume.cfg` | sequence bounds, delivered prefix, token prefix, resume without duplicates, eventual delivery | pass |
| `CircuitBreaker` | `CircuitBreaker.cfg` | state domain, failure bound, half-open after backoff, one probe in flight, eventual exit from open | pass |
| `CircuitBreaker` | `CircuitBreakerProbe.cfg` | at most one half-open probe | pass |
| `CircuitBreaker` | `CircuitBreakerProbeRacy.cfg` | ungated half-open admission violates one-probe bound | violated, expected |
| `Compaction` | `Compaction.cfg` | summary requires archive and drain, summary blocked while open, failure preserves tokens | pass |
| `McpLifecycle` | `McpLifecycle.cfg` | state domain, healthy has runtime, closed has no runtime, attempt and backoff bounds, closed terminal | pass |
| `McpLifecycle` | `McpLifecycleReconnect.cfg` | attempts reset after a successful reconnect | pass |
| `CapabilityProtocol` | `CapabilityProtocol.cfg` | discovery single-flight, status/owner agreement, evidence domain | pass |
| `CapabilityProtocol` | `CapabilityEvidence.cfg` | confirmed evidence is monotone | violated, expected policy probe |
| `WorkflowRuntime` | `WorkflowRuntime.cfg` | one running step, completed means all steps terminal, step terminality absorbing, eventual completion | pass |
| `ModelAssets` | `ModelAssets.cfg` | state domain, lock implies active, settled implies unlocked, single-flight | pass |
| `WikiConfidence` | `WikiConfidence.cfg` | route totality, untrusted fallback, min propagation, review terminality, eventual review | pass |
| `DesktopSupervision` | `DesktopSupervision.cfg` | single-flight recovery, healthy has no flight, restart stops first | pass |
| `Approvals` | `Approvals.cfg` | rejection keeps plan mode, approval disables, plan decision requires request, pending memory terminality | pass |
| `SubagentLifecycle` | `SubagentLifecycle.cfg` | status domain, terminal absorbing, finished timestamp, cancel eventually terminal | pass |

Lean modules under `formal/lean/Formal`:

| Module | Main results |
|---|---|
| `Machine` | reachability invariant, deterministic step lemma |
| `ReAct` | 14-row table sound, 6 states, no duplicate keys, DONE absorbing, every state has an exit, unlisted events have no transition, deterministic dispatch |
| `Lifecycles` | turn/subagent/MCP/workflow/asset terminal domains and counts |
| `Collaboration` | delivery and question terminal absorption, only open questions can be replied to, terminal questions cannot be replied to |
| `Memory` | half-open failure reopens, success closes, evidence availability, strategy rank non-increasing, compaction stages |
| `Transport` | sequence append length, cursor drop length, submission terminality, run-id stability |
| `Governance` | only the exec gate executes, only HITL allow executes, rejection keeps plan mode, approval disables, pending memory absorbing |
| `Knowledge` | confidence ordering, min propagation, untrusted fallback, degradation lowers rank |

Deterministic tests:

| Test | Result | Meaning |
|---|---|---|
| `test_real_engine_follows_the_generated_table` | pass | the real `StateMachine` follows the generated transition table |
| `test_abort_reaches_done_without_an_answer` | pass | records the DONE-without-answer contract |
| `test_turn_terminal_status_is_immutable` | pass | terminal turn status does not regress |
| `test_terminal_subagent_status_does_not_regress` | pass | `FINDINGS.md` F1, fixed |
| `test_half_open_admits_one_probe` | pass | `FINDINGS.md` F2, fixed |
| `test_confirmed_evidence_is_monotone` | expected failure | `FINDINGS.md` F3, policy decision |

The product suite also carries
`tests/unit/test_subagent_visibility.py::test_terminal_subagent_status_is_absorbing`,
`tests/unit/test_circuit_breaker.py::TestHalfOpenSingleFlight`, and
`tests/unit/test_collaboration_run.py::test_parent_finish_deadline_allows_answer`
for F1, F2, and F5.

## Bounds

The checked models use these finite constants. Properties hold inside these
bounds, not for unbounded parameters.

| Model | Constants |
|---|---|
| `ReAct` | queue length 1 |
| `ReActPolicy` | steps 3, retries 2, vetoes 2, degrades 3 |
| `Collaboration` | 2 children, 3 message slots, 2 request ids |
| `CircuitBreaker` | threshold 2, recovery 3, time 6, one probe in flight |
| `McpLifecycle` | attempts 3, delay 1 to 4, time 8 |
| `CapabilityProtocol` | backoff 2, time 4 |
| `WorkflowRuntime` | 3 steps |
| `WikiConfidence` | 2 pages |
| `StreamResume` | 3 events, 2 runs |

## Layout

```text
formal/
  tla/          TLA+ modules and TLC configs
  lean/         Lean library, lakefile, pinned toolchain
  scripts/      toolchain fetch, table extraction, TLC and Lean runners
  tests/        deterministic conformance tests
  FINDINGS.md   violated properties and contract notes
```