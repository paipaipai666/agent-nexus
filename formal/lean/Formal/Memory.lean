import Std

namespace Formal.Memory

inductive Breaker where
  | closed
  | open
  | halfOpen
  deriving DecidableEq, Repr

def Breaker.onFailure : Breaker → Breaker
  | .closed => .open
  | .open => .open
  | .halfOpen => .open

def Breaker.onSuccess : Breaker → Breaker
  | _ => .closed

theorem half_open_failure_reopens : Breaker.halfOpen.onFailure = .open := rfl

theorem open_failure_stays_open : Breaker.open.onFailure = .open := rfl

theorem success_closes (b : Breaker) : b.onSuccess = .closed := by
  cases b <;> rfl

inductive Evidence where
  | unknown
  | unsupported
  | supported
  deriving DecidableEq, Repr

def Evidence.available : Evidence → Bool
  | .unsupported => false
  | .unknown => true
  | .supported => true

theorem unknown_available : Evidence.unknown.available = true := rfl

theorem unsupported_unavailable : Evidence.unsupported.available = false := rfl

theorem available_iff (e : Evidence) : e.available = true ↔ e ≠ .unsupported := by
  cases e <;> simp [Evidence.available]

inductive Strategy where
  | native
  | json
  | prompt
  deriving DecidableEq, Repr

def Strategy.rank : Strategy → Nat
  | .native => 2
  | .json => 1
  | .prompt => 0

def Strategy.degrade : Strategy → Strategy
  | .native => .json
  | .json => .prompt
  | .prompt => .prompt

theorem degrade_monotone (s : Strategy) : s.degrade.rank ≤ s.rank := by
  cases s <;> decide

theorem prompt_stays_prompt : Strategy.prompt.degrade = .prompt := rfl

inductive Stage where
  | idle
  | circuit
  | snip
  | micro
  | archive
  | summary
  | done
  deriving DecidableEq, Repr

def Stage.summaryAllowed : Stage → Bool
  | .summary => true
  | _ => false

def Stage.settled : Stage → Bool
  | .done => true
  | _ => false

theorem summary_requires_summary_stage : Stage.summary.summaryAllowed = true := rfl

theorem done_never_summarizes : Stage.done.summaryAllowed = false := rfl

theorem summary_not_settled : Stage.summary.settled = false := rfl

end Formal.Memory