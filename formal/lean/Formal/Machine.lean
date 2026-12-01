import Std

namespace Formal

universe u v

inductive Reachable {σ : Type u} {ε : Type v} (step : σ → ε → Option σ) (start : σ) : σ → Prop where
  | init : Reachable step start start
  | next {s t : σ} (e : ε) : Reachable step start s → step s e = some t → Reachable step start t

theorem reachable_step {σ : Type u} {ε : Type v} {step : σ → ε → Option σ} {start s t : σ} {e : ε}
    (hs : Reachable step start s) (hstep : step s e = some t) : Reachable step start t :=
  Reachable.next e hs hstep

theorem option_step_deterministic {σ : Type u} {ε : Type v} (step : σ → ε → Option σ) :
    ∀ (s : σ) (e : ε) (a b : σ), step s e = some a → step s e = some b → a = b := by
  intro s e a b ha hb
  rw [ha] at hb
  exact Option.some.inj hb

theorem reachable_invariant {σ : Type u} {ε : Type v} {step : σ → ε → Option σ} {start : σ}
    (inv : σ → Prop) (hstart : inv start)
    (hstep : ∀ s e t, inv s → step s e = some t → inv t) :
    ∀ s, Reachable step start s → inv s := by
  intro s hs
  induction hs with
  | init => exact hstart
  | next e _ hstep' ih => exact hstep _ _ _ ih hstep'

end Formal