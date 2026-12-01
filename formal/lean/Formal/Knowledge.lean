import Std

namespace Formal.Knowledge

inductive Confidence where
  | high
  | medium
  | low
  | untrusted
  deriving DecidableEq, Repr

def Confidence.rank : Confidence → Nat
  | .high => 3
  | .medium => 2
  | .low => 1
  | .untrusted => 0

def Confidence.min (a b : Confidence) : Confidence :=
  if a.rank ≤ b.rank then a else b

theorem min_left (a b : Confidence) : (Confidence.min a b).rank ≤ a.rank := by
  cases a <;> cases b <;> simp [Confidence.min, Confidence.rank]

theorem min_right (a b : Confidence) : (Confidence.min a b).rank ≤ b.rank := by
  cases a <;> cases b <;> simp [Confidence.min, Confidence.rank]

inductive Decision where
  | useWiki
  | useWikiWithSources
  | useWikiWithDisclaimer
  | fallbackToRag
  deriving DecidableEq, Repr

def Confidence.route : Confidence → Decision
  | .high => .useWiki
  | .medium => .useWikiWithSources
  | .low => .useWikiWithDisclaimer
  | .untrusted => .fallbackToRag

theorem untrusted_falls_back : Confidence.untrusted.route = .fallbackToRag := rfl

theorem high_uses_wiki : Confidence.high.route = .useWiki := rfl

def Confidence.degrade : Confidence → Confidence
  | .high => .medium
  | .medium => .low
  | .low => .untrusted
  | .untrusted => .untrusted

theorem degrade_nonincreasing (c : Confidence) : c.degrade.rank ≤ c.rank := by
  cases c <;> decide

theorem degrade_lowers_when_not_untrusted (c : Confidence) (h : c ≠ .untrusted) :
    c.degrade.rank < c.rank := by
  cases c
  · decide
  · decide
  · decide
  · exact absurd rfl h

theorem min_is_degradation (a b : Confidence) :
    (Confidence.min a b).rank ≤ a.rank ∧ (Confidence.min a b).rank ≤ b.rank :=
  ⟨min_left a b, min_right a b⟩

end Formal.Knowledge