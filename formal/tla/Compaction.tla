---- MODULE Compaction ----
EXTENDS Naturals, TLC

CONSTANTS Threshold, MaxFailures

VARIABLES stage, circuit, failures, tokens, archived, drained, compacting, tokens_before

vars == <<stage, circuit, failures, tokens, archived, drained, compacting, tokens_before>>

Stages == {"idle", "circuit", "snip", "micro", "archive", "summary", "done"}

Init ==
  /\ stage = "idle"
  /\ circuit = "closed"
  /\ failures = 0
  /\ tokens = Threshold
  /\ archived = FALSE
  /\ drained = FALSE
  /\ compacting = FALSE
  /\ tokens_before = Threshold

Start ==
  /\ stage = "idle"
  /\ tokens >= Threshold
  /\ stage' = "circuit"
  /\ tokens_before' = tokens
  /\ UNCHANGED <<circuit, failures, tokens, archived, drained, compacting>>

BelowThreshold ==
  /\ stage = "idle"
  /\ tokens < Threshold
  /\ stage' = "done"
  /\ UNCHANGED <<circuit, failures, tokens, archived, drained, compacting, tokens_before>>

CircuitBlocked ==
  /\ stage = "circuit"
  /\ circuit = "open"
  /\ stage' = "done"
  /\ UNCHANGED <<circuit, failures, tokens, archived, drained, compacting, tokens_before>>

CircuitProceed ==
  /\ stage = "circuit"
  /\ circuit # "open"
  /\ stage' = "snip"
  /\ UNCHANGED <<circuit, failures, tokens, archived, drained, compacting, tokens_before>>

Snip ==
  /\ stage = "snip"
  /\ stage' = "micro"
  /\ UNCHANGED <<circuit, failures, tokens, archived, drained, compacting, tokens_before>>

Micro ==
  /\ stage = "micro"
  /\ stage' = "archive"
  /\ UNCHANGED <<circuit, failures, tokens, archived, drained, compacting, tokens_before>>

Archive ==
  /\ stage = "archive"
  /\ stage' = "summary"
  /\ archived' = TRUE
  /\ drained' = TRUE
  /\ UNCHANGED <<circuit, failures, tokens, compacting, tokens_before>>

BeginSummary ==
  /\ stage = "summary"
  /\ archived
  /\ drained
  /\ ~compacting
  /\ compacting' = TRUE
  /\ UNCHANGED <<stage, circuit, failures, tokens, archived, drained, tokens_before>>

SummarySuccess ==
  /\ stage = "summary"
  /\ compacting
  /\ compacting' = FALSE
  /\ circuit' = "closed"
  /\ failures' = 0
  /\ tokens' \in 0..tokens
  /\ stage' = "done"
  /\ UNCHANGED <<archived, drained, tokens_before>>

SummaryFailure ==
  /\ stage = "summary"
  /\ compacting
  /\ compacting' = FALSE
  /\ failures' = failures + 1
  /\ circuit' = IF failures + 1 >= MaxFailures THEN "open" ELSE circuit
  /\ tokens' = tokens
  /\ stage' = "done"
  /\ UNCHANGED <<archived, drained, tokens_before>>

Stutter ==
  /\ stage = "done"
  /\ UNCHANGED vars

Next ==
  \/ Start \/ BelowThreshold
  \/ CircuitBlocked \/ CircuitProceed
  \/ Snip \/ Micro \/ Archive
  \/ BeginSummary \/ SummarySuccess \/ SummaryFailure
  \/ Stutter

Spec == Init /\ [][Next]_vars /\ WF_vars(Next)

TypeOK ==
  /\ stage \in Stages
  /\ circuit \in {"closed", "open", "half_open"}
  /\ failures \in Nat
  /\ tokens \in Nat
  /\ archived \in BOOLEAN
  /\ drained \in BOOLEAN
  /\ compacting \in BOOLEAN
  /\ tokens_before \in Nat

SummaryRequiresArchive == stage = "summary" => archived /\ drained
SummaryRequiresCircuit == stage = "summary" => circuit # "open"
FailurePreservesTokens == stage = "done" /\ circuit # "closed" => tokens = tokens_before
OpenAfterFailures == circuit = "open" => failures >= MaxFailures
DoneNoCompacting == stage = "done" => ~compacting
EventuallyDone == <>(stage = "done")

====