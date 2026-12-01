import Std

namespace Formal.Lifecycles

inductive TurnStatus where
  | running
  | finished
  | failed
  | interrupted
  | emptyAnswer
  deriving DecidableEq, Repr

def TurnStatus.terminal : TurnStatus → Bool
  | .running => false
  | .finished => true
  | .failed => true
  | .interrupted => true
  | .emptyAnswer => true

theorem turn_terminal_iff (s : TurnStatus) : s.terminal = true ↔ s ≠ .running := by
  cases s <;> simp [TurnStatus.terminal]

theorem turn_running_not_terminal : TurnStatus.running.terminal = false := rfl

inductive SubagentStatus where
  | thinking
  | toolCalling
  | waiting
  | cancelling
  | interrupted
  | completed
  | failed
  deriving DecidableEq, Repr

def SubagentStatus.terminal : SubagentStatus → Bool
  | .interrupted => true
  | .completed => true
  | .failed => true
  | _ => false

def SubagentStatus.active (s : SubagentStatus) : Bool := !s.terminal

theorem subagent_terminal_iff (s : SubagentStatus) :
    s.terminal = true ↔ s = .interrupted ∨ s = .completed ∨ s = .failed := by
  cases s <;> simp [SubagentStatus.terminal]

theorem subagent_terminal_count :
    ([SubagentStatus.thinking, .toolCalling, .waiting, .cancelling,
      .interrupted, .completed, .failed].filter SubagentStatus.terminal).length = 3 := by
  decide

inductive McpState where
  | disconnected
  | connecting
  | healthy
  | degraded
  | reconnecting
  | closed
  deriving DecidableEq, Repr

def McpState.closedTerminal : McpState → Bool
  | .closed => true
  | _ => false

theorem mcp_closed_terminal : McpState.closed.closedTerminal = true := rfl

theorem mcp_only_closed_terminal (s : McpState) : s.closedTerminal = true ↔ s = .closed := by
  cases s <;> simp [McpState.closedTerminal]

inductive StepStatus where
  | pending
  | running
  | ok
  | error
  | skipped
  deriving DecidableEq, Repr

def StepStatus.terminal : StepStatus → Bool
  | .ok => true
  | .error => true
  | .skipped => true
  | _ => false

theorem step_terminal_iff (s : StepStatus) :
    s.terminal = true ↔ s = .ok ∨ s = .error ∨ s = .skipped := by
  cases s <;> simp [StepStatus.terminal]

inductive RunStatus where
  | idle
  | running
  | completed
  deriving DecidableEq, Repr

def RunStatus.completedTerminal : RunStatus → Bool
  | .completed => true
  | _ => false

theorem run_completed_terminal : RunStatus.completed.completedTerminal = true := rfl

inductive AssetState where
  | missing
  | cached
  | downloading
  | loading
  | ready
  | failed
  deriving DecidableEq, Repr

def AssetState.settled : AssetState → Bool
  | .ready => true
  | .failed => true
  | _ => false

def AssetState.active : AssetState → Bool
  | .downloading => true
  | .loading => true
  | _ => false

theorem asset_settled_iff (s : AssetState) : s.settled = true ↔ s = .ready ∨ s = .failed := by
  cases s <;> simp [AssetState.settled]

theorem asset_not_settled_active (s : AssetState) : s.settled = false → s.active = false ∨ s.active = true := by
  intro _
  cases s <;> simp [AssetState.active]

end Formal.Lifecycles