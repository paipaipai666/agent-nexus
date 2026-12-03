---- MODULE Approvals ----
EXTENDS Naturals, TLC

VARIABLES plan_active, exit_requested, decision, rejection_pending,
          pm_status

vars == <<plan_active, exit_requested, decision, rejection_pending, pm_status>>

Decisions == {"none", "allow", "deny", "error"}
PendingStatuses == {"pending", "approved", "rejected"}

Init ==
  /\ plan_active = FALSE
  /\ exit_requested = FALSE
  /\ decision = "none"
  /\ rejection_pending = FALSE
  /\ pm_status = "pending"

EnablePlan ==
  /\ ~plan_active
  /\ plan_active' = TRUE
  /\ exit_requested' = FALSE
  /\ decision' = "none"
  /\ rejection_pending' = FALSE
  /\ UNCHANGED pm_status

RequestExit ==
  /\ plan_active
  /\ exit_requested' = TRUE
  /\ UNCHANGED <<plan_active, decision, rejection_pending, pm_status>>

ApproveExit ==
  /\ exit_requested
  /\ decision = "none"
  /\ decision' = "allow"
  /\ plan_active' = FALSE
  /\ UNCHANGED <<exit_requested, rejection_pending, pm_status>>

DenyExit ==
  /\ exit_requested
  /\ decision = "none"
  /\ decision' = "deny"
  /\ rejection_pending' = TRUE
  /\ UNCHANGED <<plan_active, exit_requested, pm_status>>

ErrorExit ==
  /\ exit_requested
  /\ decision = "none"
  /\ decision' = "error"
  /\ rejection_pending' = TRUE
  /\ UNCHANGED <<plan_active, exit_requested, pm_status>>

ConsumeRejection ==
  /\ rejection_pending
  /\ rejection_pending' = FALSE
  /\ UNCHANGED <<plan_active, exit_requested, decision, pm_status>>

DisablePlan ==
  /\ plan_active
  /\ plan_active' = FALSE
  /\ UNCHANGED <<exit_requested, decision, rejection_pending, pm_status>>

ApprovePending ==
  /\ pm_status = "pending"
  /\ pm_status' = "approved"
  /\ UNCHANGED <<plan_active, exit_requested, decision, rejection_pending>>

RejectPending ==
  /\ pm_status = "pending"
  /\ pm_status' = "rejected"
  /\ UNCHANGED <<plan_active, exit_requested, decision, rejection_pending>>

Stutter ==
  /\ (decision # "none" \/ ~plan_active)
  /\ pm_status # "pending"
  /\ UNCHANGED vars

Next ==
  \/ EnablePlan \/ RequestExit \/ ApproveExit \/ DenyExit \/ ErrorExit
  \/ ConsumeRejection \/ DisablePlan
  \/ ApprovePending \/ RejectPending
  \/ Stutter

Spec == Init /\ [][Next]_vars /\ WF_vars(ApproveExit \/ DenyExit \/ ErrorExit) /\ WF_vars(ApprovePending \/ RejectPending)

TypeOK ==
  /\ plan_active \in BOOLEAN
  /\ exit_requested \in BOOLEAN
  /\ decision \in Decisions
  /\ rejection_pending \in BOOLEAN
  /\ pm_status \in PendingStatuses

RejectionKeepsActive == [][decision' \in {"deny", "error"} => plan_active' = plan_active]_decision
ApprovalDisables == decision = "allow" => ~plan_active
ExitRequiresRequest == decision # "none" => exit_requested
PendingTerminal == [][pm_status # "pending" => pm_status' = pm_status]_pm_status
ExitDecidedWhenRequested == (exit_requested = TRUE) ~> (decision # "none")
PendingDecided == <>(pm_status # "pending")

====