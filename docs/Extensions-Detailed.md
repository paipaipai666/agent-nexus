> 中文版（暂无英文版）

# 🧩 Extensions 扩展模块（详细版）

## 现状

当前运行时**没有** `ExtensionManager` 类，也没有可执行插件代码的加载器。历史文档中描述的 `discover()` / `load_enabled()` / `unload()` 流程属于早期设计，已不在代码中。

桌面端 Plugins 页面调用的配置接口（`agentnexus/services/configuration.py:get_extensions`）返回的是如实状态：

```python
{
    "enabled": True,
    "discovered": [],
    "load_report": {"loaded": [], "disabled": [], "failed": []},
}
```

`extensions_enabled`、`extensions_dirs`、`plugins_auto_discover`、`plugins_allow_code` 仍保留在 `Settings` 中，但只有 `extensions_dirs` 有实际消费方（见下文）；其余标志目前不驱动任何加载逻辑。

## `builtin_extensions/`

`agentnexus/builtin_extensions/` 是早期插件发现根目录，当前**没有任何代码引用**，目录中只有一份 README，保持为空是预期状态。

## `extensions_dirs` 的实际用途

`SkillRegistry.from_settings()` 会把 `settings.extensions_dirs` 追加到技能搜索根目录：

```python
roots = [home / "skills", Path.home() / ".agents" / "skills"]
roots.extend(settings.extensions_dirs)
roots.append(Path(__file__).parent / "builtin")
```

因此该配置现在用于**扩展技能发现范围**，而不是加载插件代码。

## 能力热重载：CapabilityRuntime

真正的运行时能力管理在 `agentnexus/capabilities/runtime.py`。它协调三类能力：

| 能力 | 操作 |
| --- | --- |
| `tools` | 注销并重新注册内置工具提供者 |
| `skills` | 重新扫描技能、应用启用映射、必要时重置当前技能 |
| `mcp` | 启用/禁用 MCP server，注销并重新注册 `mcp:` 前缀工具 |

核心接口：

```python
class CapabilityRuntime:
    def snapshot(self) -> CapabilitySnapshot
    def refresh_if_stale(self) -> dict[str, str]
    def reload(self, kind: str | None = None) -> dict[str, str]
    def enable(self, kind: str, name: str | None = None) -> dict[str, str]
    def disable(self, kind: str, name: str | None = None) -> dict[str, str]
```

状态（`enabled`、`generation`、`loaded_generation`、`last_error`）持久化在 `config.yaml` 的 `capabilities.states` 中；`refresh_if_stale()` 在 generation 变化时按需重载，避免每次请求重复扫描。

## 相关文件

| 文件 | 职责 |
| --- | --- |
| `agentnexus/capabilities/runtime.py` | tools / skills / MCP 热重载 |
| `agentnexus/services/configuration.py` | 配置读写、插件状态如实上报 |
| `agentnexus/skills/registry.py` | 技能发现根目录（含 `extensions_dirs`） |
| `agentnexus/builtin_extensions/` | 历史发现根目录，当前为空 |
