> **[中文](Development.md) | [English](Development.en.md)**

# 🛠 Development Guide

## Environment Setup

The desktop app uses MyGo, React and the local Go service. Desktop builds require Go 1.27.3+ and Node.js 22. See [platform requirements](../mygo-desktop/RELEASE.md).

```bash
cd go
go test ./... -count=1
cd ../desktop
npm ci
npm run build:backend
npm run build
```

Optional runtimes: `bubblewrap` (Linux native sandbox), Docker, `sandbox-exec` (macOS built in), Windows 10/11 Low Integrity sandbox.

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
npm run mygo:dev
npx tsc --noEmit
npx vitest run
npm run build
```

## Test Directory

| Directory | Style | Content |
|------|------|------|
| `go/internal/*/*_test.go` | Go testing | Module unit tests |
| `go/integration/` | Go testing | Cross-component integration |
| `go/regression/` | Go testing | Regression |
| `go/security/` | Go testing | Security and sandbox |
| `go/property/` | Go testing | Invariants and property tests |
| `parity/fixtures/` | JSON | Frozen parity fixtures |

## Fixtures

Go tests use `t.TempDir()` for isolated homes and `httptest` for LLM and external services.

## Release Build

`mygo-desktop/build.mjs` builds the host, UI and backend for the current platform. `mygo-desktop/package.mjs` writes installers to `mygo-desktop/build/packages/`. Windows uses the NSIS packaging tools from electron-builder with prebuilt MyGo files.

CI pipeline:

```
push/PR -> Go fmt/vet/test/race -> desktop typecheck/unit/e2e -> eval validate
tag v* -> native MyGo build and launch checks -> verify five packages -> GitHub Release
```

## Sync Checklist

| Change | Sync Update |
|------|----------|
| New CLI command | `docs/Commands.md` |
| New config item | `docs/Configuration.md` |
| New shell backend | `go/internal/tools/shell_native_*.go` and its tests |
| New desktop resource | `mygo-desktop/package.mjs` and `mygo-desktop/build.mjs` |
| New tool | `docs/Architecture.md` tool table |

## Known Issues

- **Windows sandbox**: Low Integrity does not guarantee read isolation; use Docker when strict isolation is required
- **macOS sandbox**: `sandbox-exec` is deprecated; read isolation is not guaranteed
- **TUI parity**: Bubble Tea is functionally equivalent but has no pixel-level snapshots
