---- MODULE CapabilityProtocol ----
EXTENDS Naturals, TLC

CONSTANTS Backoff, MaxTime

Features == {"tool_calling", "json_mode"}
Values == {"unknown", "false", "true"}
Strategies == {"NATIVE", "JSON", "PROMPT"}

VARIABLES status, owner, evidence, disabled, retry_after, now, strategy

vars == <<status, owner, evidence, disabled, retry_after, now, strategy>>

Init ==
  /\ status = "unknown"
  /\ owner = 0
  /\ evidence = [f \in Features |-> "unknown"]
  /\ disabled = {}
  /\ retry_after = 0
  /\ now = 0
  /\ strategy = "NATIVE"

Tick ==
  /\ now < MaxTime
  /\ now' = now + 1
  /\ UNCHANGED <<status, owner, evidence, disabled, retry_after, strategy>>

Start ==
  /\ status \in {"unknown", "failed"}
  /\ owner = 0
  /\ now >= retry_after
  /\ status' = "probing"
  /\ owner' = 1
  /\ UNCHANGED <<evidence, disabled, retry_after, now, strategy>>

ForceStart ==
  /\ status = "ready"
  /\ owner = 0
  /\ status' = "probing"
  /\ owner' = 1
  /\ UNCHANGED <<evidence, disabled, retry_after, now, strategy>>

FinishReady(f, v) ==
  /\ status = "probing"
  /\ owner = 1
  /\ f \in Features
  /\ v \in {"false", "true"}
  /\ status' = "ready"
  /\ owner' = 0
  /\ evidence' = [evidence EXCEPT ![f] = v]
  /\ UNCHANGED <<disabled, retry_after, now, strategy>>

FinishFailed ==
  /\ status = "probing"
  /\ owner = 1
  /\ status' = "failed"
  /\ owner' = 0
  /\ retry_after' = now + Backoff
  /\ UNCHANGED <<evidence, disabled, now, strategy>>

Available(f) == evidence[f] # "false" /\ f \notin disabled

SelectNative ==
  /\ status \in {"unknown", "ready"}
  /\ Available("tool_calling")
  /\ strategy' = "NATIVE"
  /\ UNCHANGED <<status, owner, evidence, disabled, retry_after, now>>

SelectJson ==
  /\ status \in {"unknown", "ready"}
  /\ ~Available("tool_calling")
  /\ Available("json_mode")
  /\ strategy' = "JSON"
  /\ UNCHANGED <<status, owner, evidence, disabled, retry_after, now>>

SelectPrompt ==
  /\ status \in {"unknown", "ready"}
  /\ ~Available("tool_calling")
  /\ ~Available("json_mode")
  /\ strategy' = "PROMPT"
  /\ UNCHANGED <<status, owner, evidence, disabled, retry_after, now>>

Reject(f) ==
  /\ f \in Features
  /\ disabled' = disabled \cup {f}
  /\ UNCHANGED <<status, owner, evidence, retry_after, now, strategy>>

Stutter ==
  /\ status = "failed"
  /\ now = MaxTime
  /\ UNCHANGED vars

Next ==
  \/ Tick \/ Start \/ ForceStart
  \/ \E f \in Features, v \in Values : FinishReady(f, v)
  \/ FinishFailed
  \/ SelectNative \/ SelectJson \/ SelectPrompt
  \/ \E f \in Features : Reject(f)
  \/ Stutter

Spec == Init /\ [][Next]_vars /\ WF_vars(Tick)

TypeOK ==
  /\ status \in {"unknown", "probing", "ready", "failed"}
  /\ owner \in {0, 1}
  /\ evidence \in [Features -> Values]
  /\ disabled \subseteq Features
  /\ retry_after \in Nat
  /\ now \in Nat
  /\ strategy \in Strategies

SingleFlight == owner <= 1
ProbeHasOwner == status = "probing" <=> owner = 1
EvidenceDomain == \A f \in Features : evidence[f] \in Values
NoDisabledSelection ==
  /\ strategy = "NATIVE" => Available("tool_calling")
  /\ strategy = "JSON" => ~Available("tool_calling") /\ Available("json_mode")
  /\ strategy = "PROMPT" => ~Available("tool_calling") /\ ~Available("json_mode")
EvidenceMonotone ==
  [][\A f \in Features : evidence[f] # "unknown" => evidence'[f] = evidence[f]]_evidence

====