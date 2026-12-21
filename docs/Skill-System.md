> **[中文](Skill-System.md) | [English](Skill-System.en.md)**

# 🎯 Skill 系统

Skill 是通过 `SKILL.md` 或 `workflow.yaml` 定义的可复用工作流模板。实现位于 `go/internal/skills` 和 `go/internal/app/skills.go`。每轮开始时，运行时为 agent 构建 `SkillContext`。

## 发现

`skills.FromConfig(home, extensionsDirs, workspace, defaultNamespace)` 构建注册表并立即扫描：

1. `${AGENTNEXUS_HOME}/skills/`（数据根目录默认 `~/.agentnexus`）
2. `${AGENTNEXUS_HOME}/../.agents/skills/`，通常即 `~/.agents/skills/`
3. `extensions_dirs` 中的每个目录
4. `<workspace>/.agents/skills/`

此外内置一份 `review/code_review` 工作流；若同名技能已存在则不添加。

规则：

- 目录不存在时跳过，不创建目录
- 识别 `SKILL.md`、`workflow.yaml`、`workflow.yml`、`*.workflow.yaml`、`*.workflow.yml`
- 同一物理文件只加载一次
- 同一 `namespace/id` 重复时先发现者保留，后出现者写入 `Errors`
- 命名空间取相对根目录的第一级子目录；若该子目录名等于工作流 ID，则归入默认命名空间
- 没有文件监听；`POST /api/skills/refresh` 或 `nexus skill` 命令重新扫描

CLI 使用当前工作目录作为 workspace；`nexus serve` 使用启动时的工作目录。技能服务在运行时内共享，不按会话隔离。

## 路由

`Service.Recommend(text, limit)` 在启用的技能中匹配 ID、名称、描述和别名。它按相邻汉字对和完整英文词匹配，忽略常用提问词，优先考虑明确的技能 ID、区分度较高的词和搜索意图。同分时保留注册表顺序。

自动路由在会话尚未绑定技能时触发：

1. 取前两名候选
2. 最高分 < `skill_auto_route_min_score` → 不路由
3. 最高分与第二名分差 < `skill_auto_route_margin` → 不路由
4. 第一名达到门槛且分差足够时，优先注入其完整说明。每轮重新选择，手动绑定优先。

默认开启 `skill_auto_route_llm_fallback`。当前模型可根据系统提示中的目录调用 `skill_list` 查看启用的技能，使用 `skill_load` 按 ID 读取说明。这个过程复用当前模型请求。自动注入预算取 `skill_context_max_tokens` 和已知上下文容量乘 `skill_context_token_ratio` 的较小值。目录较长时先缩短描述，再省略部分条目。若匹配技能的正文仍放不下，系统提示会建议按需加载。手动指定的技能保留完整正文。

## SKILL.md 格式

```markdown
---
id: my-skill
name: My Skill
description: 描述
aliases: [ms, 我的技能]
---

# My Skill

正文即注入模型上下文的指导内容。
```

解析字段：`id`、`name` / `display_name`、`description`、`aliases`。正文最多读取 500 行；缺少 `id` 时使用父目录名，缺少标题时从正文首个 `#` 标题或首行生成显示名。

## workflow.yaml 格式

```yaml
id: my-workflow
display_name: My Workflow
description: 描述
aliases: [mw]
prompt_profile:
  system: react
  fragments: [security]
steps:
  - type: prompt
    id: scope
    prompt: Clarify the goal and constraints.
success_criteria:
  - The answer addresses the request.
```

加载器会把 `system`、`fragments`、每个步骤的 `prompt` 和 `success_criteria` 拼成注入正文；步骤不会作为运行时流程逐步执行。`tool_policy`、`retrieval_policy`、`memory_policy` 等字段不会被 Go 技能加载器消费。

## CLI

```text
nexus skill list [--namespace NAME]
nexus skill get ID
nexus skill validate [ID]
nexus skill use ID
nexus skill reset
nexus skill status
nexus skill init ID [--name NAME] [--description TEXT] [--force] [--workflow]
```

`use` 写入 `default_skill`；`init` 在 `${HOME}/skills/<namespace>/` 下生成 `SKILL.md` 或旧式 `workflow.yaml`，普通技能还会创建 `scripts/`、`references/`、`assets/` 目录。

## HTTP API

```text
GET  /api/skills
GET  /api/skills/status
GET  /api/skills/{skillID}
GET  /api/skills/recommend?query=...
GET  /api/skills/context?query=...
POST /api/skills/refresh
POST /api/skills/use
POST /api/skills/recommend
POST /api/skills/validate
POST /api/skills/bulk-toggle
POST /api/skills/{skillID}/use
POST /api/skills/{skillID}/validate
POST /api/skills/{skillID}/enable
POST /api/skills/{skillID}/disable
POST /api/skills/reset
```

接口不接受 `session_id`；操作作用于运行时共享的技能服务。