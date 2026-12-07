> **[中文](Contributing.md) | [English](Contributing.en.md)**

# 🤝 贡献指南

## Issue 规范

### Bug 报告
- AgentNexus 版本、Go 版本、操作系统
- 最小复现步骤
- 预期行为与实际行为
- `~/.agentnexus/traces/` 中对应 Trace ID

### 功能请求
- 使用场景
- 期望 API
- 影响范围

## PR 流程

1. Fork 仓库 → `git checkout -b feat/my-feature`
2. 阅读 [Architecture](Architecture.md) 和 [Development](Development.md) 理解系统
3. 代码通过格式化、静态检查和测试

```bash
cd go
gofmt -w .
go vet ./...
go test ./... -count=1
cd ../desktop
npx tsc --noEmit
npx vitest run
```

4. PR 标题格式：`<type>: <简短描述>`

| 类型 | 场景 |
|------|------|
| `feat` | 新功能 |
| `fix` | 修复 |
| `docs` | 文档 |
| `refactor` | 重构 |
| `perf` | 性能 |
| `test` | 测试 |
| `security` | 安全 |

## 代码规范

- Go 版本以 `go/go.mod` 为准
- 使用 `gofmt` 和 `go vet`
- 新行为先写失败测试
- 工具实现在 `go/internal/tools/`，运行时在 `go/internal/app/`
- 一个函数只做一件事

## 安全要求

- 不添加逃逸沙箱的代码
- 路径必须经过 `ResolvePath`
- 密钥不得写入日志或 trace
- 修改 PII 规则时同步更新 `go/internal/pii` 测试
- 修改 shell 后端时运行 `go test ./internal/tools ./security`

## 测试要求

- 新功能附 Go 单元测试
- 跨模块功能附集成测试
- 使用 `t.TempDir()` 隔离数据目录
- LLM 和外部服务使用 `httptest` mock
