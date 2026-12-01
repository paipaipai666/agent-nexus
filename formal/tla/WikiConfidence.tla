---- MODULE WikiConfidence ----
EXTENDS Naturals, TLC

CONSTANTS NPages

Levels == {"high", "medium", "low", "untrusted"}
Decisions == {"use_wiki", "use_wiki_with_sources", "use_wiki_with_disclaimer", "fallback_to_rag"}
ReviewStates == {"pending", "resolved", "auto_degraded"}

VARIABLES confidence, review

vars == <<confidence, review>>

Rank(c) == CASE c = "high" -> 3 [] c = "medium" -> 2 [] c = "low" -> 1 [] OTHER -> 0
MinLevel(a, b) == IF Rank(a) <= Rank(b) THEN a ELSE b
RouteFor(c) ==
  CASE c = "untrusted" -> "fallback_to_rag"
    [] c = "high" -> "use_wiki"
    [] c = "medium" -> "use_wiki_with_sources"
    [] OTHER -> "use_wiki_with_disclaimer"

Init ==
  /\ confidence = [p \in 1..NPages |-> "high"]
  /\ review = [p \in 1..NPages |-> "pending"]

Degrade(p, l) ==
  /\ p \in 1..NPages
  /\ l \in Levels
  /\ Rank(l) < Rank(confidence[p])
  /\ confidence' = IF p = 1
                   THEN [confidence EXCEPT ![1] = l, ![2] = MinLevel(confidence[2], l)]
                   ELSE [confidence EXCEPT ![p] = l]
  /\ UNCHANGED review

Recover(p, l) ==
  /\ p \in 1..NPages
  /\ l \in Levels
  /\ (p = 1 \/ Rank(l) <= Rank(confidence[1]))
  /\ confidence' = IF p = 1
                   THEN [confidence EXCEPT ![1] = l, ![2] = MinLevel(confidence[2], l)]
                   ELSE [confidence EXCEPT ![p] = l]
  /\ UNCHANGED review

Resolve(p) ==
  /\ p \in 1..NPages
  /\ review[p] = "pending"
  /\ review' = [review EXCEPT ![p] = "resolved"]
  /\ UNCHANGED confidence

AutoDegrade(p) ==
  /\ p \in 1..NPages
  /\ review[p] = "pending"
  /\ review' = [review EXCEPT ![p] = "auto_degraded"]
  /\ confidence' = IF Rank(confidence[p]) > 1
                   THEN (IF p = 1
                         THEN [confidence EXCEPT ![1] = "low", ![2] = MinLevel(confidence[2], "low")]
                         ELSE [confidence EXCEPT ![p] = "low"])
                   ELSE confidence
  /\ UNCHANGED <<confidence>>

Stutter ==
  /\ \A p \in 1..NPages : review[p] \in {"resolved", "auto_degraded"}
  /\ UNCHANGED vars

Next ==
  \/ \E p \in 1..NPages, l \in Levels : Degrade(p, l)
  \/ \E p \in 1..NPages, l \in Levels : Recover(p, l)
  \/ \E p \in 1..NPages : Resolve(p)
  \/ \E p \in 1..NPages : AutoDegrade(p)
  \/ Stutter

Progress == \E p \in 1..NPages : Resolve(p) \/ AutoDegrade(p)

Spec == Init /\ [][Next]_vars /\ WF_vars(Progress)

TypeOK ==
  /\ confidence \in [1..NPages -> Levels]
  /\ review \in [1..NPages -> ReviewStates]

RouteTotal == \A c \in Levels : RouteFor(c) \in Decisions
UntrustedFallback == \A p \in 1..NPages : confidence[p] = "untrusted" => RouteFor(confidence[p]) = "fallback_to_rag"
MinPropagation == Rank(confidence[2]) <= Rank(confidence[1])
ReviewTerminal == [][\A p \in 1..NPages : review[p] # "pending" => review'[p] = review[p]]_review
EventuallyReviewed == \A p \in 1..NPages : <>(review[p] # "pending")

====