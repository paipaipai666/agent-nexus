# 贡献指南

## 提交 Issue

### Bug 报告

使用模板 `Bug Report`，需包含：
- **环境信息**：AgentNexus 版本、Go 版本、操作系统
- **复现步骤**：最小可复现示例
- **预期行为与实际行为**：对比说明
- **相关日志**：`~/.agentnexus/traces/` 中对应时间段的 JSONL 文件、Trace ID

LLM 输入的 prompt 和响应已记录在 trace 的 `input`/`output` 字段。

### 功能请求

使用模板 `Feature Request`，需包含：
- **使用场景**：什么情况下需要此功能
- **期望 API**：CLI 命令签名或配置项格式
- **影响范围**：是否涉及新工具、新评估器、新安全机制等

## 开发环境

Go 后端是发布目标，桌面端使用 MyGo/React。

```bash
cd go
go test ./... -count=1
cd ../desktop
npm ci
npm run build:backend
```

首次参与：
1. Fork 仓库
2. 创建分支：`git checkout -b feat/my-feature`
3. 阅读 [docs/Architecture.md](docs/Architecture.md) 理解系统结构
4. 阅读 [docs/Development.md](docs/Development.md) 了解测试和 CI 约定

## PR 提交规范

### 前置检查

提交 PR 前必过：

```bash
cd go
gofmt -w .
go vet ./...
go test ./... -count=1
go test -race ./... -count=1
cd ../desktop
npx tsc --noEmit
npx vitest run
```

涉及评估系统时另外运行：
```bash
cd go
go run ./cmd/nexus eval validate
go run ./cmd/nexus eval ci -d 7
```

CI 运行 Go 测试、桌面端单元测试与 MyGo 联调。

### PR 描述

PR 标题格式：`<type>: <简短描述>`

| 类型 | 适用场景 |
|------|----------|
| `feat` | 新功能（工具/命令/评估器/配置项） |
| `fix` | Bug 修复 |
| `docs` | 文档变更 |
| `refactor` | 重构（行为不变） |
| `perf` | 性能优化 |
| `test` | 新增/修改测试 |
| `security` | 安全修复 |

描述中说明：
- 变更内容（是什么）
- 设计理由（为什么）
- 风险评估（影响哪些模块）

## 代码规范

- **CLI 帮助文本**：统一使用中文（CLI-018 已完成）；专有名词（JSON、Trace ID 等）保留英文
- **Go 版本**：以 `go/go.mod` 为准
- **格式化**：`gofmt`；静态检查：`go vet`
- **抽象层级**：工具实现在 `go/internal/tools/`，运行时在 `go/internal/app/`，协议在 `go/internal/server/`
- **测试**：新行为先写失败测试，再实现

### 不需做的事

- 不要在工具层直接操作运行时密钥
- 不要在工具内部绕过 `ResolvePath` 或 shell sandbox
- 不要在 trace 中明文记录密钥

## 同步检查清单

| 变更类型 | 需要同步更新 |
|----------|-------------|
| 新增 CLI 命令 | `docs/Commands.md` |
| 新增配置项 | `docs/Configuration.md`（配置表 + 目录路径表） |
| 新增 Go 依赖 | `go/go.mod` / `go/go.sum` |
| 新增工具 | `docs/Architecture.md` 的工具参数表 |
| 新增评估器 | `docs/Evaluation.md` |
| 新增提示词模板 | `go/internal/prompts/assets/` + `docs/Prompt-System.md` |
| 新增 MCP 配置项 | `docs/Configuration.md` MCP 服务器配置表 |

## 测试要求

- 新功能必须有对应的 Go 单元测试
- 跨模块功能需有集成测试（`go/integration/`）
- 涉及 SQLite 的测试使用 `t.TempDir()` 隔离
- 涉及 LLM 的测试使用 `httptest` mock provider
- 需要外部服务的测试必须 mock
- 安全相关变更附安全测试（`go/security/`）
- shell sandbox 变更必须运行 `go test ./internal/tools ./security`

## 安全注意事项

### 代码执行

`shell_exec` 是最高风险的入口。

- 永远不要添加逃逸代码沙箱的方法
- 修改沙箱逻辑时确保 `go test ./internal/tools ./security` 通过
- 新增后端必须在 `docs/Architecture.md` 的降级链图中体现，并在 `go/internal/tools/shell_native_*_test.go` 添加测试

### 密钥处理

- 配置中密钥字段不得写入日志
- 审计日志中的参数使用 `serializeParams` 调用 `redactSensitive` 脱敏并截断
- 不要在 trace 的 `input`/`output` 中明文记录密钥

### PII 脱敏

抽取后写入 LTM 的记忆文本经过 Go PII masker；如果增强了脱敏规则，同步更新 `go/internal/pii` 的测试。

## 版本发布流程

项目经理执行：

```bash
# 1. 同步 go/internal/cli/root.go、desktop/package.json 和 desktop/package-lock.json
# 2. 更新 CHANGELOG
# 3. git tag v0.x.x && git push origin v0.x.x
# 4. CI 在各平台打包和启动 MyGo，验证全部安装包后发布 GitHub Release
```

`release.yml` 校验 tag 与 `go/internal/cli/root.go` 的 `Version` 一致。
