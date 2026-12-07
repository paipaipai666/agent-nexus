> **[中文](Contributing.md) | [English](Contributing.en.md)**

# 🤝 Contributing Guide

## Issue Guidelines

### Bug Reports
- AgentNexus version, Go version, OS
- Minimal reproduction steps
- Expected vs actual behavior
- Corresponding Trace ID from `~/.agentnexus/traces/`

### Feature Requests
- Use case
- Expected API
- Impact scope

## PR Process

1. Fork repo -> `git checkout -b feat/my-feature`
2. Read [Architecture](Architecture.en.md) and [Development](Development.en.md)
3. Code must pass formatting, vet and tests

```bash
cd go
gofmt -w .
go vet ./...
go test ./... -count=1
cd ../desktop
npx tsc --noEmit
npx vitest run
```

4. PR title format: `<type>: <short description>`

| Type | Scenario |
|------|----------|
| `feat` | New feature |
| `fix` | Bug fix |
| `docs` | Documentation |
| `refactor` | Refactoring |
| `perf` | Performance |
| `test` | Testing |
| `security` | Security |

## Code Standards

- Go version follows `go/go.mod`
- Use `gofmt` and `go vet`
- Write a failing test before new behavior
- Tools live in `go/internal/tools/`; runtime lives in `go/internal/app/`
- One function does one thing

## Security Requirements

- No code that escapes the sandbox
- Paths must pass through `ResolvePath`
- Secrets must not appear in logs or traces
- Update `go/internal/pii` tests when masking rules change
- Run `go test ./internal/tools ./security` when changing shell backends

## Testing Requirements

- New features include Go unit tests
- Cross-module features include integration tests
- Use `t.TempDir()` to isolate data directories
- Mock LLMs and external services with `httptest`
