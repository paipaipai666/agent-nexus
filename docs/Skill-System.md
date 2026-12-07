> **[中文](Skill-System.md) | [English](Skill-System.en.md)**

# 🎯 Skill 系统

Skill 是通过 `SKILL.md` 或 `workflow.yaml` 定义的可复用工作流模板。实现位于 `go/internal/skills`，技能在会话初始化时把正文注入到 agent 的 `SkillContext`。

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

`Service.Recommend(text, limit)` 对输入做小写化并按空白分词，忽略少于 2 个字符的词，统计有多少词出现在技能的 `display_name + description + aliases` 中：

```
score = 匹配词数量
```

自动路由在会话尚未绑定技能时触发：

1. 取前两名候选
2. 最高分 < `skill_auto_route_min_score` → 不路由
3. 最高分与第二名分差 < `skill_auto_route_margin` → 不路由
4. 否则选中第一名，把正文写入 `SkillContext`

当前路由是纯词匹配，没有语义模型或 LLM 回退；`skill_auto_route_llm_fallback` 只被解析和校验。`skill_context_token_ratio` 与 `skill_context_max_tokens` 同样是声明字段，正文当前整段注入。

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