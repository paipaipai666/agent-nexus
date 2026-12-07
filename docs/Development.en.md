> **[中文](Development.md) | [English](Development.en.md)**

# 🛠 Development Guide

## Environment Setup

The Go backend is the release target. The desktop app remains Electron/React.

```bash
cd go
go test ./... -count=1
cd ../desktop
npm ci
npm run build:backend
npm run build
```

Optional runtimes: `bubblewrap` (Linux native sandbox), Docker, `sandbox-exec` (macOS built in), Windows 10/11 Low Integrity sandbox.

Python remains the parity oracle:

```bash
pip install -e ".[dev,eval]"
```

## Development Commands

```bash
cd go
gofmt -w .
go vet ./...
go test ./... -count=1
go test -race ./... -count=1
go build ./cmd/nexus ./cmd/agentnexus
```

Desktop:

```bash
cd desktop
npm run build:backend   # current-platform Go backend -> desktop/backend
npm run electron:dev    # build backend and start Electron in dev mode
npx tsc --noEmit
npx vitest run
npm run test:electron:real # real Electron + Go backend integration
npm run build           # Go backend + Vite + electron-builder
```

Python oracle:

```bash
ruff check agentnexus/ tests/
python -m pytest tests/ -v
```

## Test Directory

| Directory | Style | Content |
|------|------|------|
| `tests/unit/` | class-based | Module unit tests |
| `tests/integration/` | function-based | Cross-component integration |
| `tests/regression/` | function-based | Full-feature regression |
| `tests/perf/` | function-based + benchmark | Performance benchmarks (26) |
| `tests/security/` | function-based | Security penetration (8 categories) |
| `tests/evals/` | JSONL | 9 evaluation datasets |

## Fixtures

```python
temp_agentnexus_home  # Temporary isolated data directory
mock_llm              # Mock AgentLLM.think()
```

## Release Build

`desktop/scripts/build-backend.mjs` cross-compiles the Go backend. `electron-builder` copies only Go binaries; it no longer packages `_internal` or a PyInstaller directory.

CI pipeline:

```
push/PR -> Go fmt/vet/test/race -> desktop typecheck/unit/e2e -> eval validate
tag v* -> cross-compile Windows/Linux/macOS Go backends -> electron-builder -> smoke test
```

## Sync Checklist

| Change | Sync Update |
|------|----------|
| New CLI command | `docs/commands.md` |
| New config item | `docs/configuration.md` |
| New shell backend | `go/internal/tools/shell_native_*.go` and its tests |
| New desktop resource | `desktop/electron-builder.yml` and `desktop/scripts/build-backend.mjs` |
| New tool | `docs/architecture.md` tool table |

## Known Issues

- **Dual ChromaDB clients**: RAG and LTM each create independent `PersistentClient` pointing to same directory
- **BM25 not persisted**: In-memory only, rebuilt per session
- **Trace crash safety**: Only flushes on `end_trace()`, crash loses data
- **PII masking**: 12 unit tests covering
- **ChromaDB 1.5.8 numpy compat**: `get("embeddings")` needs explicit `is not None`
