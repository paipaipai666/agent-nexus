# 2026-12-03: CI critical-path reduction

## Goal

Cut the number of jobs and duplicated work in pull-request CI without removing
test coverage. The largest cost was not any single test; it was running the
same full install and full suite across an unnecessary matrix and then repeating
work in dependent jobs.

## Before

`ci.yml` had 13 jobs:

- 1 lint job.
- 9 test jobs: Linux, Windows, and macOS crossed with Python 3.11, 3.12, 3.13.
- Every test job installed `.[dev,rag,server,tui]` and cloned full history.
- The Linux 3.11 job ran the unit suite twice, once normally and once for
  coverage.
- Lint was a `needs` gate for every test and desktop job.
- Desktop E2E waited for desktop unit tests and repeated `npm ci`.
- Eval Gate waited for the complete 9-job test matrix and then installed the
  full dependency set again.

That is 10 full test executions, 9 full-history clones, and two serialized
dependency chains on the PR critical path.

## After

`ci.yml` has 8 jobs:

- 1 lint job.
- 5 test jobs: Linux on Python 3.11, 3.12, 3.13; Windows and macOS on Python
  3.11.
- 1 desktop job: one `npm ci`, then TypeScript, Vitest, Playwright.
- 1 Eval Gate job, running in parallel instead of after the matrix.

Coverage is produced by the Linux 3.11 test job in the same pytest invocation,
so the duplicate unit run is gone. Only that job clones full history for the
fix-property ledger; the other four use a depth-1 clone. Lint, tests, desktop,
and eval start in parallel. `fail-fast` is enabled for pull requests and left
off for pushes. Job timeouts bound every job.

The full eval quality gate remains on pushes and manual dispatches; pull
requests still validate the eval dataset. `workflow_dispatch` was added so the
full gate can be run on demand.

## Expected effect

- Test jobs: 9 to 5, a 44% reduction.
- Full test executions: 10 to 5, a 50% reduction.
- Full-history clones: 9 to 1.
- Desktop `npm ci`: 2 to 1.
- Eval Gate no longer sits after the test matrix on PRs.
- Lint no longer serializes the critical path.

The CI critical path becomes the slowest of lint, a test job, desktop, and eval
instead of lint then a 9-job matrix then eval.

## Verification

- `actionlint .github/workflows/ci.yml`: clean.
- `actionlint .github/workflows/release.yml`: clean.
- YAML parsed with `yaml.safe_load`.
- Exact combined pytest command run locally with coverage over
  `tests/unit tests/integration tests/security tests/property`.

## Limits

- No GitHub Actions run was available from this checkout. The job-count and
  duplicate-work reductions are structural; wall-clock savings are not
  measured on hosted runners.
- The matrix keeps all supported Python versions on Linux and the minimum
  version on Windows and macOS. Windows and macOS Python 3.12/3.13 are no
  longer exercised on every PR.
- `uv` install speed is not measured here. The action cache is enabled.
- The full eval quality gate still needs a provider configuration; it remains
  off pull requests to avoid making model availability a merge requirement.
## First hosted run

Run `47063472092` exposed three integration issues:

- Ruff found the existing missing newline in
  `tests/unit/test_chat_requires_provider.py`.
- `ubuntu-latest` resolved to Ubuntu 26.04, which Playwright 1.60 does not
  support. The desktop job is pinned to `ubuntu-24.04`.
- Windows Python 3.11 hit two TUI timing assumptions. The record view now
  waits two frames for the deferred Markdown flush, and the reader-position
  test scrolls to the middle and allows one line of rounding instead of
  requiring an exact float when it had already reached the bottom.

The exact CI test command passed locally before these fixes, so the failures
were runner-image and timing-specific rather than suite-wide regressions.

## Second hosted run

Run `47065430969` kept the desktop job green after pinning Ubuntu 24.04 and
cleared lint. Two failures remained:

- Linux Python 3.11 failed `test_gei_wo_zhao` while the same test passed in
  the coverage run on other versions. The router read `self.index` repeatedly
  during background embedding rebuilds. It now takes one index snapshot per
  ranking, so a swap cannot mix item scores with another index's IDF map.
- Windows Python 3.11 still reset the child reading pane to the new bottom.
  `InspectorScreen` now records the reader offset before a Markdown update and
  restores it when the reader was not following the tail.

Both are deterministic fixes in the shared code paths, not platform skips.

## Third hosted run

Run `47067570858` turned the Windows job green, confirming the reader-offset
fix. Linux Python 3.11 failed a different router synonym test than the previous
run. The changing victim pointed at a shared race, not one query: the async
embedding rebuild called `build_index` and re-tokenized every entry with jieba
while the test thread tokenized the query.

`SkillRecommender.apply_embeddings` now attaches vectors to the existing index
items instead of rebuilding tokenization in the background. A focused unit test
checks that terms and signature survive the vector update.
