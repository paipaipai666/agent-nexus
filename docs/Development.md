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

Python 仍作为 parity oracle 保留：

```bash
pip install -e ".[dev,eval]"
```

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

Python oracle：

```bash
ruff check agentnexus/ tests/
python -m pytest tests/ -v
```

## 测试目录

| 目录 | 风格 | 内容 |
|------|------|------|
| `tests/unit/` | class-based | 各模块单元测试 |
| `tests/integration/` | function-based | 跨组件集成 |
| `tests/regression/` | function-based | 全功能回归 |
| `tests/perf/` | function-based + benchmark | 性能基准（26 个）|
| `tests/security/` | function-based | 安全渗透（8 类）|
| `tests/evals/` | JSONL | 9 个评估数据集 |

## Fixtures

```python
temp_agentnexus_home  # 临时隔离数据目录
mock_llm              # Mock AgentLLM.think()
```

## 发布构建

`desktop/scripts/build-backend.mjs` 用交叉编译生成 Go 后端。`electron-builder` 只复制 Go 二进制，不再打包 `_internal` 或 PyInstaller 目录。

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

- **ChromaDB 双客户端**：RAG 和 LTM 各自创建独立 `PersistentClient` 指向同一目录
- **BM25 不持久化**：仅内存，每会话重建
- **Trace 崩溃安全**：仅 `end_trace()` 时 flush，异常崩溃丢数据
- **PII 脱敏**：12 个单元测试覆盖
- **ChromaDB 1.5.8 numpy 兼容**：`get("embeddings")` 需显式 `is not None`
