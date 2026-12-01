import Std

namespace Formal.Governance

inductive Gate where
  | rbac
  | enabled
  | policy
  | schema
  | rate
  | hitl
  | exec
  | done
  | blocked
  deriving DecidableEq, Repr

def Gate.canExecute : Gate → Bool
  | .exec => true
  | _ => false

theorem only_exec_executes (g : Gate) : g.canExecute = true ↔ g = .exec := by
  cases g <;> simp [Gate.canExecute]

inductive HitlDecision where
  | none
  | allow
  | deny
  | timeout
  | noChannel
  deriving DecidableEq, Repr

def HitlDecision.executes : HitlDecision → Bool
  | .allow => true
  | _ => false

theorem only_allow_executes (d : HitlDecision) : d.executes = true ↔ d = .allow := by
  cases d <;> simp [HitlDecision.executes]

theorem timeout_does_not_execute : HitlDecision.timeout.executes = false := rfl

theorem no_channel_does_not_execute : HitlDecision.noChannel.executes = false := rfl

inductive PlanDecision where
  | none
  | allow
  | deny
  | error
  deriving DecidableEq, Repr

def applyPlanDecision (active : Bool) : PlanDecision → Bool
  | .allow => false
  | .deny => active
  | .error => active
  | .none => active

theorem rejection_keeps_active (active : Bool) : applyPlanDecision active .deny = active := rfl

theorem channel_error_keeps_active (active : Bool) : applyPlanDecision active .error = active := rfl

theorem approval_disables (active : Bool) : applyPlanDecision active .allow = false := rfl

inductive PendingStatus where
  | pending
  | approved
  | rejected
  deriving DecidableEq, Repr

def PendingStatus.terminal : PendingStatus → Bool
  | .pending => false
  | .approved => true
  | .rejected => true

theorem pending_terminal_iff (s : PendingStatus) : s.terminal = true ↔ s ≠ .pending := by
  cases s <;> simp [PendingStatus.terminal]

def PendingStatus.next : PendingStatus → List PendingStatus
  | .pending => [.approved, .rejected]
  | .approved => [.approved]
  | .rejected => [.rejected]

theorem pending_terminal_absorbing (s t : PendingStatus) :
    s.terminal = true → t ∈ s.next → t = s := by
  cases s <;> cases t <;> simp [PendingStatus.terminal, PendingStatus.next]

end Formal.Governance