# Built-in Extensions

Legacy discovery root for built-in plugins. No runtime code references this
directory today: the former `ExtensionManager` was removed and capability
reloading now lives in `agentnexus.capabilities.runtime`.

The directory is intentionally empty. Skill discovery roots come from
`SkillRegistry.from_settings()`, which reads `~/.agentnexus/skills`,
`~/.agents/skills`, `settings.extensions_dirs`, and `agentnexus/skills/builtin`.
