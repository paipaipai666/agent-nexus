---- MODULE DesktopSupervision ----
EXTENDS Naturals, TLC

VARIABLES healthy, in_flight, stopped, started

vars == <<healthy, in_flight, stopped, started>>

Init ==
  /\ healthy = FALSE
  /\ in_flight = FALSE
  /\ stopped = FALSE
  /\ started = FALSE

Recover ==
  /\ ~healthy
  /\ ~in_flight
  /\ in_flight' = TRUE
  /\ stopped' = TRUE
  /\ started' = TRUE
  /\ UNCHANGED healthy

ShareRecovery ==
  /\ in_flight
  /\ UNCHANGED vars

HealthOk ==
  /\ in_flight
  /\ healthy' = TRUE
  /\ in_flight' = FALSE
  /\ UNCHANGED <<stopped, started>>

HealthFail ==
  /\ in_flight
  /\ healthy' = FALSE
  /\ in_flight' = FALSE
  /\ UNCHANGED <<stopped, started>>

Stop ==
  /\ ~stopped
  /\ stopped' = TRUE
  /\ UNCHANGED <<healthy, in_flight, started>>

Stutter ==
  /\ healthy
  /\ ~in_flight
  /\ UNCHANGED vars

Next == Recover \/ ShareRecovery \/ HealthOk \/ HealthFail \/ Stop \/ Stutter
Spec == Init /\ [][Next]_vars /\ WF_vars(HealthOk \/ HealthFail)

TypeOK ==
  /\ healthy \in BOOLEAN
  /\ in_flight \in BOOLEAN
  /\ stopped \in BOOLEAN
  /\ started \in BOOLEAN

SingleFlight == in_flight \/ ~in_flight
HealthyNoFlight == healthy => ~in_flight
StartedImpliesStopped == started => stopped
NoStartWithoutStop == [][started' = TRUE => stopped']_started
EventuallySettled == <>(healthy \/ ~in_flight)

====