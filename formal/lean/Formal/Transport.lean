import Std

namespace Formal.Transport

def appendSeq (events : List Nat) (seq : Nat) : List Nat := events ++ [seq]

theorem append_length (events : List Nat) (seq : Nat) :
    (appendSeq events seq).length = events.length + 1 := by
  simp [appendSeq]

theorem next_seq_is_length (events : List Nat) (seq : Nat) (h : seq = events.length + 1) :
    (appendSeq events seq).length = seq := by
  rw [append_length, h]

def dropDelivered (events : List Nat) (cursor : Nat) : List Nat := events.drop cursor

theorem drop_length (events : List Nat) (cursor : Nat) :
    (dropDelivered events cursor).length = events.length - cursor := by
  simp [dropDelivered, List.length_drop]

theorem drop_nil_at_end (events : List Nat) : dropDelivered events events.length = [] := by
  simp [dropDelivered]

inductive SubmitPhase where
  | none
  | claimed
  | running
  | finished
  | rejected
  | cancelled
  deriving DecidableEq, Repr

def SubmitPhase.terminal : SubmitPhase → Bool
  | .finished => true
  | .rejected => true
  | .cancelled => true
  | _ => false

theorem submit_terminal_iff (s : SubmitPhase) :
    s.terminal = true ↔ s = .finished ∨ s = .rejected ∨ s = .cancelled := by
  cases s <;> simp [SubmitPhase.terminal]

def SubmitPhase.canStart : SubmitPhase → Bool
  | .claimed => true
  | _ => false

theorem cancelled_cannot_start : SubmitPhase.cancelled.canStart = false := rfl

theorem started_only_from_claimed (s : SubmitPhase) :
    s.canStart = true → s = .claimed := by
  cases s <;> simp [SubmitPhase.canStart]

def runIdStable (before after : Nat) (started : Bool) : Bool :=
  !started || before == after

theorem duplicate_keeps_run_id (run : Nat) : runIdStable run run false = true := by
  simp [runIdStable]

end Formal.Transport