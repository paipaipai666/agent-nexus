# 2026-12-03: token estimation, repository payload, bug properties, invariants

## Goal

Make the context token estimator at least 100 times faster on the CJK and
unbroken-text workloads that dominate long local-agent sessions, remove at
least half of the tracked repository payload without removing a runtime
capability, map every fixed bug to an executable property, and turn the
implicit protocol invariants into checked TLA+ and property tests.

## Environment

- Windows 11 26100, 16 logical processors.
- Python 3.13.6.
- tiktoken 0.14.0, cl100k_base.
- Baseline revision: `3e1e12a8229315ae3ad62dc825a490af2396c97c`.
- Candidate: `b170b8b360fc934b44dc20b52e89e5f65a6b5a24`, with the bounded counter and
  the formal/property suite applied.
- Raw before/after samples: `.benchmarks/ab/`.
- Benchmark driver: `scripts/benchmark_token_count.py`.

## Root cause

`tiktoken` 0.14 spends seconds on a single long CJK or unbroken run because its
pre-tokenizer regex scans the whole run before BPE. The cost is superlinear in
run length. The estimator called `encode` once for every message and tool
schema, so one long message stalls the whole turn, the context meter, and
short-term-memory accounting.

Measured baseline on one 200,000-character unbroken context: 5.93 s median.
Measured baseline on one 16,000-character CJK message: 2.43 s median. A
1,000,000-character context measured 26.36 s in an earlier exploratory run.

## Fix

`agentnexus.core.text_tokens.count_tokens` counts text in 256-character chunks
and sums the token counts. Short text stays exact. For long text each boundary
can change the count by at most one merge, so the result is within one token
per boundary of the exact count. The estimator, short-term memory, LLM usage
fallback, and skill prompt-budget counter now call this function instead of
`encode` on an unbounded string.

The change removes the superlinear regex path without adding a tokenizer,
model, cache, or background service.

## Results

Five alternating baseline/candidate runs per case, one process per sample,
warm-up excluded, median reported. Units are seconds.

| Case | Content | Baseline median (range) | Candidate median (range) | Speedup |
| --- | --- | ---: | ---: | ---: |
| `cjk` | 16,000 CJK chars, 1 message | 2.4326 (2.3453-2.6899) | 0.01877 (0.01757-0.02236) | **129.6x** |
| `unbroken` | 200,000 `x` chars, 10 messages | 5.9262 (5.2270-6.1085) | 0.02126 (0.01913-0.02200) | **278.7x** |
| `long_cjk` | 140,000 punctuated CJK chars, 20 messages | 0.01701 (0.01445-0.02261) | 0.01761 (0.01637-0.01854) | 0.97x |

The first two cases cross 100x. The third was already linear and is unchanged
within noise; it is the control that shows the fix does not slow normal text.
Token counts are identical before and after for all three cases (20,007,
25,043, and 170,083 tokens).

A self-contained run also measures the exact pre-fix `encode` path inside the
same process, so the speedup does not rely on a second checkout:
same process, so the speedup does not rely on a second checkout
(`.benchmarks/token-count-selfcontained.json`):

```text
cjk       median=0.0184s  baseline=2.4732s  speedup=134.4x
unbroken  median=0.0241s  baseline=6.0279s  speedup=250.3x
long_cjk  median=0.0207s  baseline=0.0240s  speedup=1.2x
```

## Secondary path: skill routing at 500 skills

While running the full suite, `tests/perf/test_perf_skill_router_scale.py`
spent minutes in `fuzzy_match_term` and `score_example_similarity`. The router
re-tokenized every example and every synthesized intent for every candidate on
every query, and computed cosine similarity for every entry. The fix caches
Levenshtein/fuzzy results, precomputes explicit example token sets, scores
intents through their existing term set, bounds semantic scoring to the top 16
lexical candidates, skips duplicate ranking in `maybe_auto_select`, and skips
query embedding while the background index has no item vectors.

The 500-skill p95 latency test now passes its 5 ms gate; the hot query path
measured about 60 ms before the change and 4-5 ms after. The 200-skill accuracy
case dropped from more than 180 s to about 13 s before the example-token cache
and 1.4 s after it for the 200-skill accuracy case plus the 500-skill p95 case. Accuracy thresholds remain unchanged and the
skill-router unit suite passes.

## Verification

- `python scripts/benchmark_token_count.py --repeat 5`: passes.
- `python -m pytest tests/unit/test_context_usage.py tests/unit/test_failure_recovery.py tests/unit/test_token_regression.py tests/unit/test_token_estimator_boundary.py -q`: 39 passed.
- `python -m pytest tests/property -q`: 29 passed.
- `python -m pytest formal/tests -q`: 5 passed, 1 expected failure.
- `python formal/scripts/run_tla.py`: 24/24 cases matched, including three
  expected violations retained as policy probes.
- `python -m pytest tests/unit -q --timeout=60 -x`: 4747 passed, 2 skipped.
- `python -m pytest tests/integration -q`: 148 passed.
- `python -m pytest tests/security -q`: 226 passed, 3 skipped.
- Desktop: 46 test files and 257 tests passed; `tsc --noEmit` clean.
- Property tests fail on the baseline worktree for the two fixed protocol
  defects: terminal subagent status absorption and single-flight half-open
  circuit probes.
- `tests/regression`, `tests/eval`, and `tests/evals` report one pre-existing
  failure for the uncached embedding model and one expected-failure test that
  now passes; `tests/test_kb_retriever_reuse.py` has two pre-existing failures
  because the reranker model is unavailable. These are environment failures,
  not regressions from this change.

## Repository payload

Tracked text lines fell from 1,040,512 to 294,705, a 71.7% reduction. The
removed 2,903 files are generated `log/` artifacts: archived XML test reports,
prompt-benchmark attempt snapshots, runtime copies, and nested Python
snapshots. The 20 Markdown verification records remain. No `agentnexus/`,
`tests/`, `desktop/src/`, or packaging file was removed for this reduction.

## Fixed-bug property ledger

`tests/property/fix_property_ledger.json` maps all 103 `fix` commits reachable
from `HEAD` to one of 12 executable property areas, or to an explicit waiver
for release/CI/docs/test-only changes. This is area coverage, not a per-commit
reproduction: the ledger does not claim that every historical input is replayed.
`scripts/check_fix_property_ledger.py` regenerates the commit set and fails on
an unmapped fix. The gate test is `tests/property/test_fix_property_ledger.py`.

The properties found real gaps while being written: chunked counting can
under-count by one token at a boundary, and repeated section text can be
legitimate. Both are now encoded as bounds rather than hidden in prose.

## Invariants

The adopted `formal/` suite models 23 protocol surfaces in TLA+, proves finite
structural facts in Lean 4, generates the ReAct transition table from source,
and drives the real engine with deterministic conformance tests. Two models
retain expected violations as policy probes: a later capability probe can
overwrite confirmed evidence, and `DONE` can be reached without an answer.
`formal/FINDINGS.md` records the three fixed defects and the two policy
findings.

The Lean build is not claimed. The pinned 616 MB Windows toolchain could not
be downloaded from GitHub in this environment; `formal/.tools` contains only
the TLA+ jar. TLA+ and conformance checks ran.

## Review corrections

An independent review of the first candidate found three real defects, all
fixed before the commit:

1. `AgentMailbox.before_finish` re-entered `wait()` after closing a timed-out
   run, which raised `AgentCancelled` and turned the intended answer into a
   cancelled turn. It now skips the wait when the run is already closed and
   re-arms the deadline only after a normal wait.
2. `CircuitBreaker.protect` settled only `Exception`; a `BaseException` during
   a half-open probe left `_probe_in_flight` permanently set. It now records
   failure for `BaseException` as well.
3. `CircuitBreakerProbe.cfg` could not falsify its own invariant. The model now
   carries a probe counter, and `CircuitBreakerProbeRacy.cfg` sets
   `SingleFlight = FALSE` and produces the expected `probes = 2` violation.

The review also found that the fix ledger is an area map, not a per-commit
proof. The JSON now states that claim explicitly, the shallow-clone case skips,
and CI runs `tests/property/` with full history. The token property now crosses
multiple chunks and the benchmark has a same-process exact baseline mode.

## Limitations

- The benchmark covers token estimation, not LLM latency or full TUI startup.
  It does not justify a 100x claim for the whole application.
- The candidate is pinned at `b170b8b360fc934b44dc20b52e89e5f65a6b5a24`.
- The chunked count is an estimate with a one-token-per-boundary bound. The
  context meter already labels its output as estimated; compaction thresholds
  remain conservative.
- The deleted log artifacts are recoverable from git history, not removed
  from the object database.

## Reproduce

```powershell
git worktree add --detach .bench-baseline 3e1e12a
copy scripts\benchmark_token_count.py .bench-baseline\scripts\
python scripts\benchmark_token_count.py --repeat 5 --output .benchmarks\token-count-after.json
cd .bench-baseline; python scripts\benchmark_token_count.py --repeat 5 --output ..\.benchmarks\token-count-baseline.json
python -m pytest tests/property -q
python formal\scripts\run_tla.py
```
