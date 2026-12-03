---- MODULE ToolGovernance ----
EXTENDS Naturals, TLC

CONSTANTS Limit, MaxCalls

VARIABLES phase, rate_count, required, decision, executed, audited

vars == <<phase, rate_count, required, decision, executed, audited>>

Gates == {"idle", "rbac", "enabled", "policy", "schema", "rate", "hitl", "exec", "done", "blocked"}
Decisions == {"none", "allow", "deny", "timeout", "no_channel"}

Init ==
  /\ phase = "idle"
  /\ rate_count = 0
  /\ required = FALSE
  /\ decision = "none"
  /\ executed = FALSE
  /\ audited = FALSE

Start ==
  /\ phase = "idle"
  /\ \E r \in BOOLEAN, d \in Decisions :
       /\ required' = r
       /\ decision' = d
       /\ (r = FALSE => d = "none")
       /\ (r = TRUE => d \in {"allow", "deny", "timeout", "no_channel"})
       /\ phase' = "rbac"
       /\ UNCHANGED <<rate_count, executed, audited>>

RbacPass ==
  /\ phase = "rbac"
  /\ phase' = "enabled"
  /\ UNCHANGED <<rate_count, required, decision, executed, audited>>

RbacFail ==
  /\ phase = "rbac"
  /\ phase' = "blocked"
  /\ UNCHANGED <<rate_count, required, decision, executed, audited>>

EnabledPass ==
  /\ phase = "enabled"
  /\ phase' = "policy"
  /\ UNCHANGED <<rate_count, required, decision, executed, audited>>

EnabledFail ==
  /\ phase = "enabled"
  /\ phase' = "blocked"
  /\ UNCHANGED <<rate_count, required, decision, executed, audited>>

PolicyPass ==
  /\ phase = "policy"
  /\ phase' = "schema"
  /\ UNCHANGED <<rate_count, required, decision, executed, audited>>

PolicyFail ==
  /\ phase = "policy"
  /\ phase' = "blocked"
  /\ UNCHANGED <<rate_count, required, decision, executed, audited>>

SchemaPass ==
  /\ phase = "schema"
  /\ phase' = "rate"
  /\ UNCHANGED <<rate_count, required, decision, executed, audited>>

SchemaFail ==
  /\ phase = "schema"
  /\ phase' = "blocked"
  /\ UNCHANGED <<rate_count, required, decision, executed, audited>>

RatePass ==
  /\ phase = "rate"
  /\ rate_count < Limit
  /\ phase' = "hitl"
  /\ rate_count' = rate_count + 1
  /\ UNCHANGED <<required, decision, executed, audited>>

RateFail ==
  /\ phase = "rate"
  /\ rate_count >= Limit
  /\ phase' = "blocked"
  /\ UNCHANGED <<rate_count, required, decision, executed, audited>>

HitlSkip ==
  /\ phase = "hitl"
  /\ ~required
  /\ phase' = "exec"
  /\ UNCHANGED <<rate_count, required, decision, executed, audited>>

HitlAllow ==
  /\ phase = "hitl"
  /\ required
  /\ decision = "allow"
  /\ phase' = "exec"
  /\ UNCHANGED <<rate_count, required, decision, executed, audited>>

HitlDeny ==
  /\ phase = "hitl"
  /\ required
  /\ decision = "deny"
  /\ phase' = "blocked"
  /\ UNCHANGED <<rate_count, required, decision, executed, audited>>

HitlTimeout ==
  /\ phase = "hitl"
  /\ required
  /\ decision = "timeout"
  /\ phase' = "blocked"
  /\ UNCHANGED <<rate_count, required, decision, executed, audited>>

HitlNoChannel ==
  /\ phase = "hitl"
  /\ required
  /\ decision = "no_channel"
  /\ phase' = "blocked"
  /\ UNCHANGED <<rate_count, required, decision, executed, audited>>

Execute ==
  /\ phase = "exec"
  /\ phase' = "done"
  /\ executed' = TRUE
  /\ UNCHANGED <<rate_count, required, decision, audited>>

AuditDone ==
  /\ phase = "done"
  /\ audited' = TRUE
  /\ UNCHANGED <<phase, rate_count, required, decision, executed>>

AuditBlocked ==
  /\ phase = "blocked"
  /\ audited' = TRUE
  /\ UNCHANGED <<phase, rate_count, required, decision, executed>>

Next ==
  \/ Start
  \/ RbacPass \/ RbacFail
  \/ EnabledPass \/ EnabledFail
  \/ PolicyPass \/ PolicyFail
  \/ SchemaPass \/ SchemaFail
  \/ RatePass \/ RateFail
  \/ HitlSkip \/ HitlAllow \/ HitlDeny \/ HitlTimeout \/ HitlNoChannel
  \/ Execute
  \/ AuditDone \/ AuditBlocked

Spec == Init /\ [][Next]_vars /\ WF_vars(Next)

TypeOK ==
  /\ phase \in Gates
  /\ rate_count \in Nat
  /\ required \in BOOLEAN
  /\ decision \in Decisions
  /\ executed \in BOOLEAN
  /\ audited \in BOOLEAN

RateBound == rate_count <= Limit
HitlDecisionSet == required => decision # "none"
ExecutedImpliesAllowed == executed => (~required \/ decision = "allow")
BlockedNoExecute == phase = "blocked" => ~executed
AuditOnlyAfterOutcome == audited => phase \in {"done", "blocked"}
EventuallyAudited == <>(audited = TRUE)
EventuallyOutcome == <>(phase = "done" \/ phase = "blocked")
NoDoubleExecute == [][executed' = TRUE => ~executed]_executed

====