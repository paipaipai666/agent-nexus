> **[中文](Security.md) | [English](Security.en.md)**

# 🔒 安全模型

## 工具安全 (7 道关卡)

所有工具必经 [ToolRegistry](Tool-Governance.md) 的 RBAC → Schema → 限流 → 超时 → 风险 → HITL → 审计。

## 代码执行安全（shell_exec）

- `shell_exec` 沙箱降级链：bubblewrap (Linux) / Seatbelt (macOS) / Low-IL 受限令牌+Job Object (Windows) → Docker（含 daemon 探测，daemon 不可用会继续降级） → 本地警告兜底
- Shell 三层黑名单（通用 + 平台 + 用户自定义）
- NFKC 归一化防 Unicode 绕过
- 原生沙箱环境变量过滤 `KEY`、`TOKEN`、`SECRET`、`PASSWORD`、`AUTH`、`COOKIE`、`SESSION` 等敏感名称，避免 LLM key 和云凭据进入子进程

### 原生沙箱

| 平台 | 隔离方式 | 网络 | 文件 |
|------|----------|------|------|
| Linux | `bwrap --unshare-all --die-with-parent --new-session` | 独立 network namespace，默认断网 | 系统目录只读；workspace 可写；`/tmp` 为 tmpfs |
| macOS | Seatbelt `sandbox-exec`，允许默认读取，拒绝写和网络 | 拒绝 network | workspace 和临时目录可写，其他路径不可写 |
| Windows | 受限令牌移除全部特权，令牌降为 Low Integrity；Job Object 限制进程树 | Job 网络限速 1 byte/s | workspace 递归标记 Low IL；低完整性进程无法写入 Medium/High IL 对象 |

Windows 细节：

- 工作区会被持久标记为 Low Integrity，沙箱创建的文件会保留该标签。需要恢复时执行 `icacls "C:\path\to\workspace" /setintegritylevel Medium /T`。
- Low Integrity 限制写入和提权，不限制读取。需要读取隔离时使用 Docker 后端。
- Job Object 设置 `KILL_ON_JOB_CLOSE`、64 进程上限、桌面/剪贴板 UI 限制；超时会终止整棵进程树。
- `sandbox-exec` 已被 Apple 标记为 deprecated，但目前仍是任意命令行进程可用的 Seatbelt 入口。macOS 26+ 对窄读取规则的 `deny default` profile 会静默 SIGABRT，因此这里采用 allow-default 加写/网络拒绝，读取隔离与 Windows 一样不保证。

Docker 后端使用 `--network none`、`--cap-drop ALL`、`no-new-privileges`、进程数限制和内存限制。所有原生后端都不可用时，`auto` 才会带警告退回本地执行；显式 `native` 或 `docker` 不会静默降级。

## 路径沙箱（file 工具）

`file_read` / `file_write` / `file_list` 的路径经 `_resolve_safe` 两层校验（normpath 挡 `..` 穿越、resolve 挡符号链接逃逸），允许根 = 会话 workspace + `~/.agentnexus` + 包目录 + 本轮附件 + **用户批准集** + config `allowed_paths`。

越界时的放行通道（两道，均为显式同意）：

1. **会话级提示放行**：tool_runner 调用前预检越界，经 HITL 确认通道问用户一次——批准则该路径加入按 workspace 作用域的会话级批准集（进程存活期有效，并发会话不串），并顺带覆盖 file_write 的 HITL 门；拒绝则工具不执行（`HITL_BLOCKED`）。无确认通道（非交互）保持硬错误。
2. **永久列表**：config.yaml `allowed_paths`（目录或文件路径列表）。刻意**不进** config API 白名单——放宽沙箱与 `shell_blacklist` 同级信任类，只能本地编辑。

`shell_exec` 的 `cwd` 同样过 `_resolve_safe`，但越界无提示通道（保持硬错误）。

## PII 脱敏

`MemoryManager._mask_pii()` 实现部分脱敏，所有写入 LTM 的文本经过此函数：

| 类型 | 原始 | 脱敏后 |
|------|------|--------|
| 邮箱 | `user@example.com` | `u***@***.com` |
| 手机 | `13812345678` | `138****5678` |
| API Key | `sk-xxx...` | 保留 `sk-` 前缀 |
| 信用卡 | `1234567890123456` | `1234****3456` |

## 密钥处理

- 配置中密钥字段类型为 `SecretStr`
- 审计日志 `_truncate_params()` 自动脱敏
- Trace 输入输出截断 5000 字符

## MCP 安全

- 健康检查 + 指数退避重连
- `allowed_agents` 控制暴露范围
- 导入工具自动享受全量 7 道治理关卡

## 子代理隔离

| 角色 | 可用工具 |
|------|----------|
| explorer | 只读 + 搜索 + 代码执行 |
| executor | 代码 + 文件操作 |

## 相关测试

`tests/security/` 包含：沙箱逃逸、路径穿越、数据注入、间接注入、MCP 安全、密钥泄露、权限提升、工具隔离。
