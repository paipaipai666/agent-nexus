> **[中文](Skill-System.md) | [English](Skill-System.en.md)**

# 🎯 Skill System

Skills are reusable workflow templates defined through `SKILL.md` or `workflow.yaml`. `go/internal/skills` and `go/internal/app/skills.go` build the agent's `SkillContext` at the beginning of each turn.

## Discovery

`skills.FromConfig(home, extensionsDirs, workspace, defaultNamespace)` builds the registry and scans immediately:

1. `${AGENTNEXUS_HOME}/skills/` (root defaults to `~/.agentnexus`)
2. `${AGENTNEXUS_HOME}/../.agents/skills/`, normally `~/.agents/skills/`
3. Every directory in `extensions_dirs`
4. `<workspace>/.agents/skills/`

A built-in `review/code_review` workflow is added unless the same skill ID already exists.

Rules:

- Missing directories are skipped, never created
- Recognizes `SKILL.md`, `workflow.yaml`, `workflow.yml`, `*.workflow.yaml`, `*.workflow.yml`
- Each physical file loads once
- A duplicate `namespace/id` keeps the first discovery and records the later one in `Errors`
- The namespace is the first subdirectory relative to the root; when that directory equals the workflow ID, the default namespace is used
- There is no file watcher; `POST /api/skills/refresh` or a `nexus skill` command rescans

The CLI uses the current working directory as its workspace; `nexus serve` uses the startup directory. The skill service is shared within the runtime, not isolated per session.

## Routing

`Service.Recommend(text, limit)` matches enabled IDs, names, descriptions and aliases using adjacent Han characters and whole words. It filters common conversational terms, weights explicit IDs, distinctive terms and search intent, and preserves registry order for ties.

Auto-routing runs when a session has no skill bound yet:

1. Take the top two candidates
2. Highest score < `skill_auto_route_min_score` → no route
3. Gap between first and second < `skill_auto_route_margin` → no route
4. Prefer the full instructions of the top match if it clears both thresholds. Recompute on every turn, giving priority to manual selections.

With `skill_auto_route_llm_fallback` enabled, the current model sees a catalog and can use `skill_list` for enabled entries and `skill_load` to fetch instructions by ID. The automatic prompt budget uses the smaller of `skill_context_max_tokens` and the known model capacity times `skill_context_token_ratio`. Descriptions shrink before entries are omitted. If the matched instructions still do not fit, the prompt recommends loading them on demand. Manual selections retain their full instructions.

## SKILL.md Format

```markdown
---
id: my-skill
name: My Skill
description: Description text
aliases: [ms, my-skill]
---

# My Skill

The body is the guidance injected into the model context.
```

Parsed fields: `id`, `name` / `display_name`, `description`, `aliases`. At most 500 body lines are read. A missing `id` falls back to the parent directory name; a missing title is derived from the first `#` heading or first non-empty line.

## workflow.yaml Format

```yaml
id: my-workflow
display_name: My Workflow
description: Description text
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

The loader joins `system`, `fragments`, each step's `prompt`, and `success_criteria` into the injected body; steps are not executed as a runtime pipeline. `tool_policy`, `retrieval_policy`, `memory_policy`, and similar fields are not consumed by the Go skill loader.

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

`use` writes `default_skill`; `init` creates `SKILL.md` or a legacy `workflow.yaml` under `${HOME}/skills/<namespace>/`, plus `scripts/`, `references/`, and `assets/` directories for regular skills.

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

The endpoints accept no `session_id`; they operate on the runtime's shared skill service.