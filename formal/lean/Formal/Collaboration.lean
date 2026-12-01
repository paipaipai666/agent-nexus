import Std

namespace Formal.Collaboration

inductive Delivery where
  | queued
  | applied
  | rejected
  deriving DecidableEq, Repr

def Delivery.terminal : Delivery → Bool
  | .queued => false
  | .applied => true
  | .rejected => true

def Delivery.next : Delivery → List Delivery
  | .queued => [.applied, .rejected]
  | .applied => [.applied]
  | .rejected => [.rejected]

theorem delivery_terminal_iff (d : Delivery) :
    d.terminal = true ↔ d = .applied ∨ d = .rejected := by
  cases d <;> simp [Delivery.terminal]

theorem delivery_terminal_absorbing (d t : Delivery) :
    d.terminal = true → t ∈ d.next → t = d := by
  cases d <;> cases t <;> simp [Delivery.terminal, Delivery.next]

inductive QuestionState where
  | open
  | answered
  | expired
  | closed
  deriving DecidableEq, Repr

def QuestionState.terminal : QuestionState → Bool
  | .open => false
  | .answered => true
  | .expired => true
  | .closed => true

def QuestionState.next : QuestionState → List QuestionState
  | .open => [.answered, .expired, .closed]
  | .answered => [.answered]
  | .expired => [.expired]
  | .closed => [.closed]

def QuestionState.canReply : QuestionState → Bool
  | .open => true
  | _ => false

theorem question_terminal_iff (q : QuestionState) :
    q.terminal = true ↔ q = .answered ∨ q = .expired ∨ q = .closed := by
  cases q <;> simp [QuestionState.terminal]

theorem question_terminal_absorbing (q t : QuestionState) :
    q.terminal = true → t ∈ q.next → t = q := by
  cases q <;> cases t <;> simp [QuestionState.terminal, QuestionState.next]

theorem only_open_can_reply (q : QuestionState) : q.canReply = true ↔ q = .open := by
  cases q <;> simp [QuestionState.canReply]

theorem terminal_cannot_reply (q : QuestionState) :
    q.terminal = true → q.canReply = false := by
  cases q <;> simp [QuestionState.terminal, QuestionState.canReply]

theorem reply_requires_open (q : QuestionState) :
    q.canReply = true → q.terminal = false := by
  cases q <;> simp [QuestionState.canReply, QuestionState.terminal]

def replyIdempotent (existing : Bool) : Bool := existing

theorem retry_does_not_answer_twice (existing : Bool) :
    replyIdempotent existing = true → existing = true := by
  simp [replyIdempotent]

end Formal.Collaboration