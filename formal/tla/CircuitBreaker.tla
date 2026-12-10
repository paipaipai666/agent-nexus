---- MODULE CircuitBreaker ----
EXTENDS Naturals, TLC

CONSTANTS Threshold, Recovery, MaxTime, SingleFlight

VARIABLES state, failures, opened_at, now, in_flight, probes

vars == <<state, failures, opened_at, now, in_flight, probes>>

Init ==
  /\ state = "closed"
  /\ failures = 0
  /\ opened_at = 0
  /\ now = 0
  /\ in_flight = FALSE
  /\ probes = 0

Tick ==
  /\ now < MaxTime
  /\ now' = now + 1
  /\ UNCHANGED <<state, failures, opened_at, in_flight, probes>>

CallExpired ==
  /\ state = "open"
  /\ now - opened_at >= Recovery
  /\ ~in_flight
  /\ state' = "half_open"
  /\ in_flight' = TRUE
  /\ probes' = 1
  /\ UNCHANGED <<failures, opened_at, now>>

CallHalfOpen ==
  /\ state = "half_open"
  /\ probes < 2
  /\ (SingleFlight => ~in_flight)
  /\ probes' = probes + 1
  /\ in_flight' = TRUE
  /\ UNCHANGED <<state, failures, opened_at, now>>

RejectHalfOpen ==
  /\ state = "half_open"
  /\ in_flight
  /\ UNCHANGED vars

Success ==
  /\ state # "open"
  /\ state' = "closed"
  /\ failures' = 0
  /\ in_flight' = FALSE
  /\ probes' = 0
  /\ UNCHANGED <<opened_at, now>>

FailureClosed ==
  /\ state = "closed"
  /\ now + Recovery <= MaxTime
  /\ failures < Threshold
  /\ failures' = failures + 1
  /\ state' = IF failures + 1 >= Threshold THEN "open" ELSE "closed"
  /\ opened_at' = IF failures + 1 >= Threshold THEN now ELSE opened_at
  /\ UNCHANGED <<now, in_flight, probes>>

FailureHalfOpen ==
  /\ state = "half_open"
  /\ now + Recovery <= MaxTime
  /\ state' = "open"
  /\ opened_at' = now
  /\ in_flight' = FALSE
  /\ probes' = 0
  /\ UNCHANGED <<failures, now>>

Reset ==
  /\ state' = "closed"
  /\ failures' = 0
  /\ opened_at' = 0
  /\ in_flight' = FALSE
  /\ probes' = 0
  /\ UNCHANGED <<now>>

Next ==
  \/ Tick \/ CallExpired \/ CallHalfOpen \/ RejectHalfOpen
  \/ Success \/ FailureClosed \/ FailureHalfOpen \/ Reset

Spec == Init /\ [][Next]_vars /\ WF_vars(Tick) /\ WF_vars(CallExpired)

TypeOK ==
  /\ state \in {"closed", "open", "half_open"}
  /\ failures \in Nat
  /\ opened_at \in Nat
  /\ now \in Nat
  /\ in_flight \in BOOLEAN
  /\ probes \in 0..2

FailureBound == failures <= Threshold
OpenHasReason == state = "open" => failures >= Threshold \/ opened_at > 0
HalfOpenAfterBackoff == state = "half_open" => now - opened_at >= Recovery
AtMostOneProbe == probes <= 1
HalfOpenHasProbe == state = "half_open" => probes >= 1
EventuallyLeavesOpen == (state = "open") ~> (state # "open")

====
