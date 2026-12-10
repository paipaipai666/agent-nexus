---- MODULE ToolGovernance ----
EXTENDS Naturals, TLC

CONSTANTS Limit, MaxCalls

VARIABLES phase, rate_count, required, decision, executions, audited

vars == <<phase, rate_count, required, decision, executions, audited>>

Gates == {"idle", "rbac", "enabled", "policy", "schema", "rate", "hitl", "exec", "done", "blocked"}
Decisions == {"none", "allow", "deny", "timeout", "no_channel"}

Init ==
  /\ phase = "idle"
  /\ rate_count = 0
  /\ required = FALSE
  /\ decision = "none"
  /\ executions = 0
  /\ audited = FALSE

Start ==
  /\ phase = "idle"
  /\ \E r \in BOOLEAN, d \in Decisions :
       /\ required' = r
       /\ decision' = d
       /\ (r = FALSE => d = "none")
       /\ (r = TRUE => d \in {"allow", "deny", "timeout", "no_channel"})
       /\ phase' = "rbac"
       /\ UNCHANGED <<rate_count, executions, audited>>

RbacPass ==
  /\ phase = "rbac"
  /\ phase' = "enabled"
  /\ UNCHANGED <<rate_count, required, decision, executions, audited>>

RbacFail ==
  /\ phase = "rbac"
  /\ phase' = "blocked"
  /\ UNCHANGED <<rate_count, required, decision, executions, audited>>

EnabledPass ==
  /\ phase = "enabled"
  /\ phase' = "policy"
  /\ UNCHANGED <<rate_count, required, decision, executions, audited>>

EnabledFail ==
  /\ phase = "enabled"
  /\ phase' = "blocked"
  /\ UNCHANGED <<rate_count, required, decision, executions, audited>>

PolicyPass ==
  /\ phase = "policy"
  /\ phase' = "schema"
  /\ UNCHANGED <<rate_count, required, decision, executions, audited>>

PolicyFail ==
  /\ phase = "policy"
  /\ phase' = "blocked"
  /\ UNCHANGED <<rate_count, required, decision, executions, audited>>

SchemaPass ==
  /\ phase = "schema"
  /\ phase' = "rate"
  /\ UNCHANGED <<rate_count, required, decision, executions, audited>>

SchemaFail ==
  /\ phase = "schema"
  /\ phase' = "blocked"
  /\ UNCHANGED <<rate_count, required, decision, executions, audited>>

RatePass ==
  /\ phase = "rate"
  /\ rate_count < Limit
  /\ phase' = "hitl"
  /\ rate_count' = rate_count + 1
  /\ UNCHANGED <<required, decision, executions, audited>>

RateFail ==
  /\ phase = "rate"
  /\ rate_count >= Limit
  /\ phase' = "blocked"
  /\ UNCHANGED <<rate_count, required, decision, executions, audited>>

HitlSkip ==
  /\ phase = "hitl"
  /\ ~required
  /\ phase' = "exec"
  /\ UNCHANGED <<rate_count, required, decision, executions, audited>>

HitlAllow ==
  /\ phase = "hitl"
  /\ required
  /\ decision = "allow"
  /\ phase' = "exec"
  /\ UNCHANGED <<rate_count, required, decision, executions, audited>>

HitlDeny ==
  /\ phase = "hitl"
  /\ required
  /\ decision = "deny"
  /\ phase' = "blocked"
  /\ UNCHANGED <<rate_count, required, decision, executions, audited>>

HitlTimeout ==
  /\ phase = "hitl"
  /\ required
  /\ decision = "timeout"
  /\ phase' = "blocked"
  /\ UNCHANGED <<rate_count, required, decision, executions, audited>>

HitlNoChannel ==
  /\ phase = "hitl"
  /\ required
  /\ decision = "no_channel"
  /\ phase' = "blocked"
  /\ UNCHANGED <<rate_count, required, decision, executions, audited>>

Execute ==
  /\ phase = "exec"
  /\ phase' = "done"
  /\ executions' = executions + 1
  /\ UNCHANGED <<rate_count, required, decision, audited>>

AuditDone ==
  /\ phase = "done"
  /\ audited' = TRUE
  /\ UNCHANGED <<phase, rate_count, required, decision, executions>>

AuditBlocked ==
  /\ phase = "blocked"
  /\ audited' = TRUE
  /\ UNCHANGED <<phase, rate_count, required, decision, executions>>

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

Replay ==
  /\ phase = "done"
  /\ executions = MaxCalls
  /\ executions' = executions + 1
  /\ UNCHANGED <<phase, rate_count, required, decision, audited>>

SpecWithReplay == Init /\ [][Next \/ Replay]_vars

TypeOK ==
  /\ phase \in Gates
  /\ rate_count \in Nat
  /\ required \in BOOLEAN
  /\ decision \in Decisions
  /\ executions \in 0..(MaxCalls + 1)
  /\ audited \in BOOLEAN

RateBound == rate_count <= Limit
HitlDecisionSet == required => decision # "none"
ExecutedImpliesAllowed == executions > 0 => (~required \/ decision = "allow")
BlockedNoExecute == phase = "blocked" => executions = 0
AuditOnlyAfterOutcome == audited => phase \in {"done", "blocked"}
EventuallyAudited == <>(audited = TRUE)
EventuallyOutcome == <>(phase = "done" \/ phase = "blocked")
NoDoubleExecute == executions <= MaxCalls

====