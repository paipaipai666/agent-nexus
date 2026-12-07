> **[中文](Persona.md) | [English](Persona.en.md)**

# 🎭 Persona System

The Persona system defines the agent's **identity, behavioral principles, and task context** — transforming it from a "helpful assistant" into an operator with stance, boundaries, and context.

## Design Philosophy

Most agent system prompts only define workflows (how to use tools, how to reason) but not **behavioral principles** (when to agree, what needs confirmation, what to do when output is ignored).

The Persona system fills this gap with two layers:

### Layer 1: Platform Behavioral Principles (always loaded)

`CoreFragments()` in `go/internal/prompts/prompts.go` assembles the following on every agent run, regardless of Skill Profile:

| Fragment | File | Responsibility |
| --- | --- | --- |
| Priority preamble | Built into Go code | Safety > user boundary > core principles > accountability |
| **Stance** | `go/internal/prompts/assets/stance.txt` | Core stance: no blind agreement; objections must have evidence |
| **Autonomy** | `go/internal/prompts/assets/autonomy.txt` | Autonomy boundary: confirm based on risk level |
| **Accountability** | `go/internal/prompts/assets/accountability.txt` | Accountability loop: remind when user skips suggestions |

These are the agent's core behavioral principles, taking priority over any user-defined tone preferences.

### Layer 2: User Personalization

Defined in the `persona` section of `config.yaml`, compiled into a prompt fragment by `prompts.CompilePersona` at runtime:

```yaml
persona:
  agent_name: "Nexus"
  identity: "Dev partner"
  tone: "Direct, concise, no fluff"
  projects:
    - name: "AgentNexus"
      focus: "v0.2.0 release"
    - name: "SideProject"
      focus: "Prototype validation"
```

## Autonomy Boundary Details

`autonomy.txt` classifies operations into three risk levels:

### Low Risk (execute directly)

No confirmation needed, agent proceeds on its own:

- Read, query, search operations
- Generate content without writing to persistent storage
- Format conversion, text processing
- List, count, analyze existing data

### Medium Risk (notify after execution)

Agent executes and notifies in the **same reply**:

- Create new files (not overwriting existing)
- Run read-only commands (ls, cat, grep, git status)
- Modify in-memory state (todo, session variables)

### High Risk (confirm before execution)

Agent must explain intent, scope, and irreversibility, then wait for confirmation:

- Write, modify, delete files or database records
- Call external APIs with side effects
- Execute shell commands that change system state
- Single operation affects multiple systems or records
- Overwrite existing files

## Accountability Mechanism

`accountability.txt` implements a soft-trigger accountability loop:

**Trigger condition**: Agent gave a clear suggestion in the previous turn, and the user's next message completely ignores it.

**Silence conditions** (do not trigger):
- User just sent their first message
- The turn right after the output was given
- User explicitly said "skip" or "hold off"

**Trigger method**: One brief question, no lengthy explanation.

## Injection Order

In `agent.Agent.buildMessages`, Persona and `CoreFragments()` are appended to the end of the `conversation` section before `prompts.AssembleMessages` assembles the final list:

```text
System rules (react.txt / react_think.txt)
memory
conversation
  └── conversation history / recent turns
  └── persona_text
  └── priority preamble + stance + autonomy + accountability
Static group: skills / mcp / profile_fragments / profile_guidance /
              project_instructions / append_system_prompt
Tool list (JSON strategies only)
Volatile group: environment / todo
Current task
```

Behavioral principles sit at the end of the `conversation` section, immediately after Persona; static and volatile messages still follow.

## Configuration

### config.yaml

```yaml
persona:
  agent_name: "Nexus"          # Agent name
  identity: "Dev partner"      # Role definition
  tone: "Direct, concise"      # Communication style
  projects:                     # Current projects
    - name: "ProjectName"
      focus: "Current focus"
```

### Desktop GUI

Edit directly in the Settings page **Persona** section:

- Agent Name / Identity / Tone text inputs
- Projects dynamic list (add/edit/remove)
- Saves to `config.yaml`

The server exposes `PUT /api/config/persona`.

### What if I don't configure it?

- The three behavioral fragments still load (unconditional)
- Persona fragment is skipped (no content = no injection)
- Agent behaves as a standard ReAct workflow without personalization