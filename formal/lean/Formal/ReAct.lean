import Formal.ReActTable
import Formal.Machine

namespace Formal.ReAct

open Formal.ReActTable

def listed (s : State) (e : Event) : Bool :=
  table.any (fun t => t.state == s && t.event == some e)

def isSome (o : Option State) : Bool := o.isSome

theorem table_length : table.length = 14 := by decide

theorem state_count : states.length = 6 := by decide

theorem event_count : events.length = 21 := by decide

theorem states_complete : ∀ s : State, s ∈ states := by
  intro s
  cases s <;> simp [states]

theorem events_complete : ∀ e : Event, e ∈ events := by
  intro e
  cases e <;> simp [events]

theorem rows_sound :
    next .INIT (some .START) = some .AWAIT_MODEL ∧
    next .AWAIT_MODEL none = some .AWAIT_MODEL ∧
    next .AWAIT_MODEL (some .ROUND_READY) = some .AWAIT_MODEL ∧
    next .AWAIT_MODEL (some .TOOLS_REQUESTED) = some .EXECUTE_TOOL ∧
    next .AWAIT_MODEL (some .ANSWER_READY) = some .ANSWER ∧
    next .AWAIT_MODEL (some .FAULT) = some .RECOVER ∧
    next .EXECUTE_TOOL (some .TOOLS_DONE) = some .AWAIT_MODEL ∧
    next .EXECUTE_TOOL (some .ANSWER_READY) = some .ANSWER ∧
    next .EXECUTE_TOOL (some .FAULT) = some .RECOVER ∧
    next .RECOVER (some .ROUND_READY) = some .AWAIT_MODEL ∧
    next .RECOVER (some .ANSWER_READY) = some .ANSWER ∧
    next .RECOVER (some .ABORT) = some .DONE ∧
    next .ANSWER (some .ANSWER_VETOED) = some .AWAIT_MODEL ∧
    next .ANSWER none = some .DONE := by
  decide

theorem no_duplicate_keys :
    (table.map (fun t => (t.state, t.event))).Nodup := by
  decide

theorem done_absorbing (e : Option Event) : next .DONE e = none := by
  cases e <;> rfl

theorem only_await_and_answer_unconditional :
    (next .INIT none).isSome = false ∧
    (next .AWAIT_MODEL none).isSome = true ∧
    (next .EXECUTE_TOOL none).isSome = false ∧
    (next .RECOVER none).isSome = false ∧
    (next .ANSWER none).isSome = true ∧
    (next .DONE none).isSome = false := by
  decide

theorem every_state_has_exit :
    (next .INIT (some .START)).isSome = true ∧
    (next .AWAIT_MODEL none).isSome = true ∧
    (next .EXECUTE_TOOL (some .TOOLS_DONE)).isSome = true ∧
    (next .RECOVER (some .ABORT)).isSome = true ∧
    (next .ANSWER none).isSome = true := by
  decide

theorem next_none_iff_not_listed (s : State) (e : Event) :
    (next s (some e)).isSome = listed s e := by
  cases s <;> cases e <;> decide

theorem listed_has_next (s : State) (e : Event) (h : listed s e = true) :
    (next s (some e)).isSome = true := by
  rw [next_none_iff_not_listed]
  exact h

theorem unlisted_has_no_next (s : State) (e : Event) (h : listed s e = false) :
    next s (some e) = none := by
  have hsome : (next s (some e)).isSome = false := by
    rw [next_none_iff_not_listed]
    exact h
  cases hnext : next s (some e) with
  | none => rfl
  | some t =>
      simp [hnext] at hsome

theorem react_step_deterministic :
    ∀ (s : State) (e : Option Event) (a b : State),
      next s e = some a → next s e = some b → a = b :=
  option_step_deterministic next

end Formal.ReAct