> **[中文](Security.md) | [English](Security.en.md)**

# 🔒 安全模型

## 工具安全治理

所有工具调用经过 `tools.Registry.Invoke`（`go/internal/tools/registry.go`），按以下顺序检查：

1. **RBAC**：`AllowedAgents` 限制可调用者，`nil` 表示不限制；
2. **启用状态**：`Enabled=false` 直接拒绝；
3. **Schema 校验**：`ParamSchema` 不合法则拒绝；
4. **限流**：`RateLimitPerMin` 按工具每分钟计数；
5. **HITL**：`RequireHITL` 时向确认通道请求批准；无通道返回 `[blocked]`，拒绝返回取消结果；
6. **执行与超时**：`TimeoutSec` 到期取消调用；
7. **审计**：`AuditEnabled` 时写入 `AuditEntry`。

`RiskLevel`（low / medium / high）是治理元数据，用于 HITL、UI 展示和 trace，不在 Registry 中单独作为阻断条件。

## 代码执行安全（shell_exec）

- 后端由 `shell_execution_backend` 选择：`native`、`docker`、`auto`（默认）、`local_unsafe`、`disabled`。
- `auto` 的降级链：原生沙箱 → Docker（先探测 daemon，失败继续降级）→ 带警告的本地执行。显式 `native` 或 `docker` 失败时返回错误，不会静默回退。
- Shell 三层黑名单：通用、平台（Windows/Unix 各一组）、用户 `shell_blacklist`；匹配前做 NFKC 归一化，降低 Unicode 绕过风险。
- 原生沙箱环境变量过滤：名称包含 `KEY`、`TOKEN`、`SECRET`、`PASSWORD`、`PASSWD`、`CREDENTIAL`、`AUTH`、`COOKIE`、`SESSION`、`PRIVATE` 的变量不传入子进程。

### 原生沙箱

| 平台 | 隔离方式 | 网络 | 文件 |
| --- | --- | --- | --- |
| Linux | `bwrap --unshare-all --die-with-parent --new-session` | 独立 network namespace，默认断网 | 系统目录只读；workspace 绑定为 `/workspace` 可写；`/tmp` 为 tmpfs |
| macOS | Seatbelt `sandbox-exec`，`(deny default)` + `bsd.sb` 基线 | `(deny network*)` | `(deny file-read*)` 后仅放行 workspace、系统目录与 `/dev`；`(deny file-write*)` 后仅 workspace、`/tmp`、`/private/tmp` 与标准输出设备可写 |
| Windows | 受限令牌移除全部特权并禁用当前用户 SID，完整性级别降为 Low；Job Object 约束进程树 | Job 网络限速 1 byte/s（不是断网） | workspace 递归标记 Low IL 并授予 `BUILTIN\Users` 读写；用户配置目录因用户 SID 被禁用而不可读 |

### 平台限制

Windows：

- 受限令牌禁用当前用户 SID 与 `BUILTIN\Administrators`，并保留 `BUILTIN\Users`；workspace 递归授予 Users 读写。仅授予用户 SID 的文件会被拒绝读取；若目录或文件额外授予 Users，沙箱仍可读取。这不是完整的读隔离，敏感数据应使用 Docker 后端。
- `HOME`、`USERPROFILE`、`APPDATA`、`LOCALAPPDATA` 重定向到 workspace 内的沙箱目录，避免工具因用户配置不可读而失败。依赖当前用户身份或用户配置的命令可能失败，需要严格身份语义时应改用 Docker。
- workspace 会被持久标记为 Low Integrity，沙箱创建的文件保留该标签。恢复执行：`icacls "C:\path\to\workspace" /setintegritylevel Medium /T`。
- Job Object 设置 `KILL_ON_JOB_CLOSE`、64 进程上限、桌面/剪贴板等 UI 限制；超时终止整个 Job。
- 网络为限速而非阻断，1 byte/s 只能显著拖慢而非完全禁止网络访问；需要严格断网时使用 Docker。

macOS：

- `sandbox-exec` 已被 Apple 标记为 deprecated，但仍可作为命令行进程的 Seatbelt 入口。
- profile 使用 `(deny default)` 加 `bsd.sb` 基线，再拒绝读/写/网络，并放行 workspace、系统目录、`/dev`、`/tmp` 与 `/private/tmp`。workspace 之外的用户文件读取被拒绝，元数据读取仍全局放行。
- `file-map-executable` 全局放行以加载系统动态库；这不等于放行文件内容读取。

Linux：

- 原生后端依赖系统安装 `bubblewrap`（`bwrap` 或 `bubblewrap`）。缺失时 `auto` 会继续尝试 Docker，再退回带警告的本地执行；`nexus health` 的 `shell_sandbox` 检查会报告 degraded。

Docker 后端使用 `--network none`、`--cap-drop ALL`、`no-new-privileges`、`--pids-limit 64`、CPU 与内存限制，并以当前用户身份运行（非 Windows）。

## 路径沙箱（file 工具）

`file_read` / `file_write` / `file_list` 的路径都经过 `Toolkit.ResolvePath`：

1. 相对路径拼接到会话 workspace；`filepath.Abs` + `filepath.Clean` 消除 `..`；
2. `resolveExistingPath` 解析已存在祖先的符号链接；
3. `withinAny` 检查是否位于任一允许根目录；
4. `filepath.EvalSymlinks` 再次解析并复查，防止符号链接逃逸。

允许根目录 = 会话 workspace + `~/.agentnexus` + 本轮附件路径（`ExtraPaths`，仅运行期间有效）+ 配置 `allowed_paths`。

越界时返回 `PathEscapeError`，工具直接失败；没有交互式“本次放行”通道。`shell_exec` 的 `cwd` 同样过 `ResolvePath`，越界为硬错误。

`allowed_paths` 是普通配置字段，可通过 `PUT /api/config` 修改；`shell_blacklist` 被服务端显式拒绝（403），只能本地编辑 `config.yaml`。

## PII 脱敏

`go/internal/pii` 提供部分脱敏，覆盖邮箱、手机号、`sk-` API Key 和银行卡号：

| 类型 | 原始 | 脱敏后 |
| --- | --- | --- |
| 邮箱 | `user@example.com` | `u***@*******.com` |
| 手机 | `13812345678` | `138****5678` |
| API Key | `sk-xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx` | `sk-********...`（最多 8 个星号，超长追加 `...`） |
| 银行卡 | `1234567890123456` | `1234****3456` |

当前只在 `memory.SaveExtractedMemories` 对抽取出的记忆内容及其 `context` 调用 `pii.Mask`；并非所有写入 LTM 的文本都自动脱敏。

## 密钥处理

- 配置中的密钥是普通字符串字段（`llm_api_key`、`judge_api_key`、`tavily_api_key`、`llm_providers[].api_key`），无专用密钥类型。
- `GET /api/config` 与 `GET /api/config/llm/providers` 将非空 `api_key` 返回为 `****`。
- 审计参数经 `redactSensitive` 处理：键名包含 `apikey`、`token`、`secret`、`password`、`authorization`、`credential`、`auth`、`private`、`accesskey`、`sessionkey`、`signingkey` 的值被替换，参数整体截断到 300 字符。
- Trace 根任务输入截断 5000 字符；`llm` 文本预览与 `tool` 结果摘要截断 500 字符。

## MCP 安全

- 每个服务器的连接状态、最近错误与重连次数可通过 `GET /api/mcp/status`、`GET /api/mcp/failures` 查看。
- `POST /api/mcp/retry` 与 `POST /api/mcp/reload` 支持手动重连/重载；没有指数退避的自动重连循环。
- `allowed_agents` 限制 MCP 工具可被哪些 agent 调用。
- 导入的 MCP 工具注册进 `tools.Registry`，同样经过 RBAC、Schema、限流、HITL、超时与审计；风险等级取配置，缺省为 medium。

## 子代理隔离

`subagent_run` 按角色提供默认工具集：

| 角色 | 默认可用工具 |
| --- | --- |
| explorer | `grep_search`、`web_search`、`web_fetch`、`kb_search`、`file_read`、`file_list`、`memory_search` |
| executor | `shell_exec`、`file_read`、`file_list`、`file_write`、`grep_search` |

调用方可通过 `allowed_tools` 覆盖默认列表；覆盖后不再按角色收窄，调用方需自行保证最小权限。子代理并发上限为 4。

## 相关测试

`go/security/` 覆盖：路径穿越、文件工具越界、Shell 黑名单与原生沙箱、钩子信任、MCP 工具、记忆、RAG、注册表治理、Server 辅助函数。