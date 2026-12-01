---- MODULE McpLifecycle ----
EXTENDS Naturals, TLC

CONSTANTS MaxAttempts, InitialDelay, MaxDelay, MaxTime

VARIABLES state, attempts, next_reconnect, now, runtime

vars == <<state, attempts, next_reconnect, now, runtime>>

States == {"disconnected", "connecting", "healthy", "degraded", "reconnecting", "closed"}

Delay(a) ==
  LET d == InitialDelay * (2 ^ a)
  IN IF d > MaxDelay THEN MaxDelay ELSE d

Init ==
  /\ state = "disconnected"
  /\ attempts = 0
  /\ next_reconnect = 0
  /\ now = 0
  /\ runtime = FALSE

Tick ==
  /\ now < MaxTime
  /\ now' = now + 1
  /\ UNCHANGED <<state, attempts, next_reconnect, runtime>>

Connect ==
  /\ state = "disconnected"
  /\ state' = "connecting"
  /\ UNCHANGED <<attempts, next_reconnect, now, runtime>>

ConnectOk ==
  /\ state = "connecting"
  /\ state' = "healthy"
  /\ runtime' = TRUE
  /\ attempts' = 0
  /\ next_reconnect' = 0
  /\ UNCHANGED now

ConnectFail ==
  /\ state = "connecting"
  /\ state' = "disconnected"
  /\ runtime' = FALSE
  /\ IF attempts < MaxAttempts
     THEN /\ attempts' = attempts + 1
          /\ next_reconnect' = now + Delay(attempts)
     ELSE /\ attempts' = attempts
          /\ next_reconnect' = now + MaxDelay + 1
  /\ UNCHANGED <<now>>

FailHealthy ==
  /\ state = "healthy"
  /\ state' = "degraded"
  /\ runtime' = FALSE
  /\ IF attempts < MaxAttempts
     THEN /\ attempts' = attempts + 1
          /\ next_reconnect' = now + Delay(attempts)
     ELSE /\ attempts' = attempts
          /\ next_reconnect' = now + MaxDelay + 1
  /\ UNCHANGED <<now>>

Probe ==
  /\ state = "degraded"
  /\ attempts < MaxAttempts
  /\ now >= next_reconnect
  /\ state' = "reconnecting"
  /\ UNCHANGED <<attempts, next_reconnect, now, runtime>>

ProbeOk ==
  /\ state = "reconnecting"
  /\ state' = "healthy"
  /\ runtime' = TRUE
  /\ attempts' = 0
  /\ next_reconnect' = 0
  /\ UNCHANGED now

ProbeFail ==
  /\ state = "reconnecting"
  /\ state' = "degraded"
  /\ runtime' = FALSE
  /\ IF attempts < MaxAttempts
     THEN /\ attempts' = attempts + 1
          /\ next_reconnect' = now + Delay(attempts)
     ELSE /\ attempts' = attempts
          /\ next_reconnect' = now + MaxDelay + 1
  /\ UNCHANGED <<now>>

Close ==
  /\ state # "closed"
  /\ state' = "closed"
  /\ runtime' = FALSE
  /\ UNCHANGED <<attempts, next_reconnect, now>>

Stutter ==
  /\ state = "closed"
  /\ UNCHANGED vars

Next ==
  \/ Tick \/ Connect \/ ConnectOk \/ ConnectFail \/ FailHealthy
  \/ Probe \/ ProbeOk \/ ProbeFail \/ Close \/ Stutter

Spec == Init /\ [][Next]_vars /\ WF_vars(Tick) /\ WF_vars(Probe)

TypeOK ==
  /\ state \in States
  /\ attempts \in Nat
  /\ next_reconnect \in Nat
  /\ now \in Nat
  /\ runtime \in BOOLEAN

HealthyRuntime == state = "healthy" => runtime
ClosedNoRuntime == state = "closed" => ~runtime
AttemptsBound == attempts <= MaxAttempts
DegradedScheduled == state = "degraded" => next_reconnect > 0
BackoffBound == next_reconnect <= now + MaxDelay + 1
ReconnectAvailable == state = "healthy" => attempts < MaxAttempts
ClosedTerminal == [][state = "closed" => state' = "closed"]_state

====