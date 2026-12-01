---- MODULE CircuitBreaker ----
EXTENDS Naturals, TLC

CONSTANTS Threshold, Recovery, MaxTime

VARIABLES state, failures, opened_at, now, in_flight

vars == <<state, failures, opened_at, now, in_flight>>

Init ==
  /\ state = "closed"
  /\ failures = 0
  /\ opened_at = 0
  /\ now = 0
  /\ in_flight = FALSE

Tick ==
  /\ now < MaxTime
  /\ now' = now + 1
  /\ UNCHANGED <<state, failures, opened_at, in_flight>>

CallExpired ==
  /\ state = "open"
  /\ now - opened_at >= Recovery
  /\ ~in_flight
  /\ state' = "half_open"
  /\ in_flight' = TRUE
  /\ UNCHANGED <<failures, opened_at, now>>

RejectHalfOpen ==
  /\ state = "half_open"
  /\ in_flight
  /\ UNCHANGED vars

Success ==
  /\ state # "open"
  /\ state' = "closed"
  /\ failures' = 0
  /\ in_flight' = FALSE
  /\ UNCHANGED <<opened_at, now>>

FailureClosed ==
  /\ state = "closed"
  /\ now + Recovery <= MaxTime
  /\ failures < Threshold
  /\ failures' = failures + 1
  /\ state' = IF failures + 1 >= Threshold THEN "open" ELSE "closed"
  /\ opened_at' = IF failures + 1 >= Threshold THEN now ELSE opened_at
  /\ UNCHANGED <<now, in_flight>>

FailureHalfOpen ==
  /\ state = "half_open"
  /\ now + Recovery <= MaxTime
  /\ state' = "open"
  /\ opened_at' = now
  /\ in_flight' = FALSE
  /\ UNCHANGED <<failures, now>>

Reset ==
  /\ state' = "closed"
  /\ failures' = 0
  /\ opened_at' = 0
  /\ in_flight' = FALSE
  /\ UNCHANGED <<now>>

Next ==
  \/ Tick \/ CallExpired \/ RejectHalfOpen
  \/ Success \/ FailureClosed \/ FailureHalfOpen \/ Reset

Spec == Init /\ [][Next]_vars /\ WF_vars(Tick) /\ WF_vars(CallExpired)

TypeOK ==
  /\ state \in {"closed", "open", "half_open"}
  /\ failures \in Nat
  /\ opened_at \in Nat
  /\ now \in Nat
  /\ in_flight \in BOOLEAN

FailureBound == failures <= Threshold
OpenHasReason == state = "open" => failures >= Threshold \/ opened_at > 0
HalfOpenAfterBackoff == state = "half_open" => now - opened_at >= Recovery
AtMostOneProbe == in_flight => state = "half_open"
HalfOpenHasProbe == state = "half_open" => in_flight
EventuallyLeavesOpen == <>(state # "open")

====