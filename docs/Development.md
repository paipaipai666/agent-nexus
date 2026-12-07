> **[中文](Development.md) | [English](Development.en.md)**

# 🛠 开发指南

## 环境搭建

Go 后端是发布目标，桌面端仍使用 Electron/React。

```bash
cd go
go test ./... -count=1
cd ../desktop
npm ci
npm run build:backend
npm run build
```

可选运行时：`bubblewrap`（Linux 原生沙箱）、Docker、`sandbox-exec`（macOS 自带）、Windows 10/11 的 Low Integrity 沙箱。

## 开发命令

```bash
cd go
gofmt -w .
go vet ./...
go test ./... -count=1
go test -race ./... -count=1
go build ./cmd/nexus ./cmd/agentnexus
```

桌面端：

```bash
cd desktop
npm run build:backend   # 当前平台 Go 后端 → desktop/backend
npm run electron:dev    # 构建后端并启动 Electron 开发模式
npx tsc --noEmit
npx vitest run
npm run test:electron:real # 真实 Electron + Go 后端联调
npm run build           # Go 后端 + Vite + electron-builder
```

## 测试目录

| 目录 | 风格 | 内容 |
|------|------|------|
| `go/internal/*/*_test.go` | Go testing | 各模块单元测试 |
| `go/integration/` | Go testing | 跨组件集成 |
| `go/regression/` | Go testing | 回归 |
| `go/security/` | Go testing | 安全与沙箱 |
| `go/property/` | Go testing | 不变量与性质测试 |
| `parity/fixtures/` | JSON | 已冻结的 Python oracle 输出 |

## Fixtures

Go 测试使用 `t.TempDir()` 隔离数据目录，使用 `httptest` 模拟 LLM 和外部服务。

## 发布构建

`desktop/scripts/build-backend.mjs` 用交叉编译生成 Go 后端。`electron-builder` 只复制 Go 二进制。

CI 流程：

```
push/PR → Go fmt/vet/test/race → desktop typecheck/unit/e2e → eval validate
tag v* → 交叉编译 Windows/Linux/macOS Go 后端 → electron-builder → smoke test
```

## 同步清单

| 变更 | 同步更新 |
|------|----------|
| 新 CLI 命令 | `docs/commands.md` |
| 新配置项 | `docs/configuration.md` |
| 新 shell 后端 | `go/internal/tools/shell_native_*.go` 和对应测试 |
| 新桌面资源 | `desktop/electron-builder.yml` 与 `desktop/scripts/build-backend.mjs` |
| 新工具 | `docs/architecture.md` 工具表 |

## 已知问题

- **真实模型验证**：reranker 真实权重和 BEIR/RGB/MultiHop 数据仍需网络环境验证
- **Windows 沙箱**：Low Integrity 不保证读取隔离；需要严格隔离时使用 Docker
- **macOS 沙箱**：`sandbox-exec` 已 deprecated；读取隔离不保证
- **TUI parity**：Bubble Tea 功能等价，但没有 Textual 像素级快照
