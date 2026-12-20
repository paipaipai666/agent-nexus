> **[中文](Development.md) | [English](Development.en.md)**

# 🛠 开发指南

## 环境搭建

桌面端使用 MyGo、React 和本地 Go 后端。桌面构建需要 Go 1.27.3+ 和 Node.js 22，系统依赖见 [MyGo 构建指南](../mygo-desktop/README.md)。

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
npm run mygo:dev
npx tsc --noEmit
npx vitest run
npm run build
```

## 测试目录

| 目录 | 风格 | 内容 |
|------|------|------|
| `go/internal/*/*_test.go` | Go testing | 各模块单元测试 |
| `go/integration/` | Go testing | 跨组件集成 |
| `go/regression/` | Go testing | 回归 |
| `go/security/` | Go testing | 安全与沙箱 |
| `go/property/` | Go testing | 不变量与性质测试 |
| `parity/fixtures/` | JSON | 已冻结的 parity fixtures |

## Fixtures

Go 测试使用 `t.TempDir()` 隔离数据目录，使用 `httptest` 模拟 LLM 和外部服务。

## 发布构建

`mygo-desktop/build.mjs` 构建当前平台的宿主、页面与后端。`mygo-desktop/package.mjs` 将安装包写到 `mygo-desktop/build/packages/`。Windows 仅用 electron-builder 的 NSIS 打包工具封装预构建的 MyGo 文件。

CI 流程：

```
push/PR → Go fmt/vet/test/race → desktop typecheck/unit/e2e → eval validate
tag v* → 各平台构建 MyGo、运行安装包验证 → 校验五个文件 → GitHub Release
```

## 同步清单

| 变更 | 同步更新 |
|------|----------|
| 新 CLI 命令 | `docs/Commands.md` |
| 新配置项 | `docs/Configuration.md` |
| 新 shell 后端 | `go/internal/tools/shell_native_*.go` 和对应测试 |
| 新桌面资源 | `mygo-desktop/package.mjs` 与 `mygo-desktop/build.mjs` |
| 新工具 | `docs/Architecture.md` 工具表 |

## 已知问题

- **Windows 沙箱**：Low Integrity 不保证读取隔离；需要严格隔离时使用 Docker
- **macOS 沙箱**：`sandbox-exec` 已 deprecated；读取隔离不保证
- **TUI parity**：Bubble Tea 功能等价，但没有逐像素快照
