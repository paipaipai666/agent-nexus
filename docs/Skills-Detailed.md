# 🎯 Skills 技能模块（详细版）

## 概述

`go/internal/skills` 实现技能的发现、解析、选择与推荐。技能是带元数据的 Markdown 正文，或旧式 YAML 工作流；模块不执行工作流步骤，只把正文注入 agent 的 `SkillContext`。

## 架构

```text
Runtime 启动
    │
    ▼
skills.FromConfig(home, extensionsDirs, workspace, defaultNamespace)
    │
    ├─ Registry.NewRegistry → Discover()
    │     ├─ 扫描根目录
    │     ├─ 解析 SKILL.md / workflow.yaml
    │     ├─ 去重、命名空间、冲突记录
    │     └─ 补充内置 review/code_review
    │
    ▼
skills.NewService(registry, defaultSkill)
    │
    ├─ session.Agent.SkillContext = Context(id)
    └─ session.SkillRouter = 自动路由闭包
```

注册表在运行时内共享；每个会话保存自己的 `SkillContext` 与 `SelectedSkill`。

## 核心类型

### Entry

```go
type Entry struct {
    Namespace   string
    WorkflowID  string
    DisplayName string
    Description string
    Path        string
    SourceKind  string   // skill | workflow | builtin
    Aliases     []string
    Body        string
    Enabled     bool
}
```

`QualifiedID()` 返回 `namespace/workflow_id`。`Get()` 同时接受 qualified ID、workflow ID 和显示名。

### Registry

```go
type Registry struct {
    Entries          []Entry
    DefaultNamespace string
    Errors           []string
    // workspace, roots 为私有字段
}
```

| 方法 | 职责 |
| --- | --- |
| `NewRegistry(roots, workspace, defaultNamespace)` | 去重根目录，追加 `<workspace>/.agents/skills`，立即发现 |
| `FromConfig(home, extensions, workspace, ns)` | 组装默认根目录后调用 `NewRegistry` |
| `Discover()` | 清空并重新扫描；保留内置工作流回退 |
| `List()` | 返回条目副本 |
| `Get(id)` | 按 qualified ID / workflow ID / 显示名查找 |
| `Validate(id)` | 检查存在、`id` 非空、正文非空 |

### Service

```go
type Service struct {
    Registry *Registry
    Current  string
    Enabled  map[string]bool
}
```

| 方法 | 职责 |
| --- | --- |
| `NewService(registry, current)` | 从 `default_skill` 初始化当前选择与启用映射 |
| `Use(id)` | 选择技能；禁用或不存在时返回 nil |
| `Reset()` | 清除当前选择 |
| `Context(id)` | 返回 `"== 技能: <名称> ==\n" + Body`；`id` 为空时使用 `Current` |
| `Recommend(text, limit)` | 按词匹配打分并排序 |
| `SetEnabled(id, enabled)` | 更新启用映射；禁用当前技能时清除选择 |

## 发现与命名空间

默认根目录顺序：

```text
${HOME}/skills
${HOME}/../.agents/skills
extensions_dirs...
<workspace>/.agents/skills
```

`Discover()` 使用 `filepath.Walk` 递归扫描，跳过目录和无法读取的文件。每个绝对路径只处理一次；每个 qualified ID 只保留首次出现，重复时写入 `Errors`：

```text
duplicate skill id: <namespace>/<id> at <path>
```

命名空间规则：

- 文件相对根目录的目录部分为 `.` → 默认命名空间
- 目录只有一级且等于 workflow ID → 默认命名空间
- 否则取目录的第一级作为命名空间

内置工作流来自 `assets/review.workflow.yaml`，仅在 `review/code_review` 未被发现时加入，`SourceKind` 为 `builtin`。

发现不会创建缺失目录。文件变化需要 `Discover()`（HTTP 刷新或 CLI 重新加载）。

## SKILL.md 解析

```markdown
---
id: deploy
name: Deploy
description: 发布流程
aliases: [release, 上线]
---

# Deploy

正文……
```

- frontmatter 使用 `^---` 块，YAML 解析失败时忽略元数据
- `id` 缺失时取父目录名
- 显示名依次取 `display_name`、`name`、正文首个 `#` 标题
- 描述依次取 `description`、正文首个非标题非空行
- `aliases` 接受字符串或字符串列表
- 正文截取前 500 行；为空时使用 `Follow the <name> skill instructions.`

除上述字段外，frontmatter 中的 `system`、`max_risk`、`allow_tools`、`fragments` 等键不会参与加载或治理。

## workflow.yaml 解析

```go
type workflowDocument struct {
    ID            string
    Version       string
    DisplayName   string
    Description   string
    EntryMode     string
    Aliases       []string
    PromptSystem  string   // system
    Fragments     []string
    PromptProfile struct {
        System    string
        Fragments []string
    }
    Steps []struct {
        Type, ID, Prompt, Tool string
    }
    SuccessCriteria []string
}
```

正文拼装顺序：

1. `prompt_profile.system`，回退到顶层 `system`
2. `prompt_profile.fragments`，回退到顶层 `fragments`
3. 每个有 `prompt` 的步骤：`[<id 或 type>] <prompt>`
4. `success_criteria` 列表

`id` 缺失时从文件名推导，去掉 `.workflow.yaml` / `.workflow.yml`。`tool_policy`、`retrieval_policy`、`memory_policy` 等字段不在结构体中，解析时被忽略。

## 路由

`Recommend` 的评分是确定性的词匹配：

```text
terms = lowercase(text) 按空白切分，忽略 rune 长度 < 2 的词
score = terms 中出现在 display_name + description + aliases 里的数量
```

只返回 `score > 0` 的条目，按分数降序；同分顺序不保证（`sort.Slice` 不稳定）。

自动路由由 `app.Runtime` 组装：

```go
recommendations := Skills.Recommend(question, 2)
if topScore < SkillAutoRouteMinScore { return "" }
if topScore-secondScore < SkillAutoRouteMargin { return "" }
selected := recommendations[0].id
```

仅在 `skill_auto_route: true`、技能服务存在且会话尚未绑定技能时执行。选中后写入该会话的 `Agent.SkillContext` 和 `SelectedSkill`。

评分是纯词匹配，没有向量检索或 LLM 回退。`skill_context_token_ratio` / `skill_context_max_tokens` 当前不参与截断。

## 启停与刷新

- `SetEnabled` 只修改内存中的 `Service.Enabled` 与 `Entry.Enabled`，不写配置文件
- `POST /api/skills/{skillID}/enable|disable` 与 `bulk-toggle` 调用该逻辑
- `POST /api/skills/refresh` 调用 `Registry.Discover()`；`Service.Current` 保留，若目标已不存在，`Context` 返回空串
- 刷新只重建 `Registry`，不会重建 `Service.Enabled` 映射：已禁用项保持禁用，新发现项默认启用，已删除项的映射残留在内存中，不跨进程持久化

## CLI

| 命令 | 行为 |
| --- | --- |
| `nexus skill list [-n NS]` | 打印 ID、名称、描述；可按命名空间过滤 |
| `nexus skill get ID` | 打印元数据、路径与正文 |
| `nexus skill validate [ID]` | 校验单个或全部技能；失败退出码 1 |
| `nexus skill use ID` | 选择技能并写入 `default_skill` |
| `nexus skill reset` | 删除 `default_skill` |
| `nexus skill status` | 当前技能、发现数量、发现错误 |
| `nexus skill init ID` | 在 `${HOME}/skills/<namespace>/` 生成 `SKILL.md` |
| `nexus skill init ID --workflow` | 生成旧式 `workflow.yaml` |

`init` 支持 `namespace/id` 形式；`--force` 覆盖已有文件。普通技能会同时创建 `scripts/`、`references/`、`assets/`。

## 相关代码

| 文件 | 职责 |
| --- | --- |
| `go/internal/skills/skills.go` | 发现、解析、Service、路由 |
| `go/internal/skills/assets/review.workflow.yaml` | 内置代码审查工作流 |
| `go/internal/app/runtime.go` | 会话装配与自动路由 |
| `go/internal/server/skill_routes.go` | HTTP API |
| `go/internal/cli/skill.go` | CLI 命令与模板生成 |