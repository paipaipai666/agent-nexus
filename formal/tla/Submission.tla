---- MODULE Submission ----
EXTENDS Naturals, TLC

CONSTANTS MaxRuns

VARIABLES phase, run_id, receipt, cancelled_before_start, processing, active_run

vars == <<phase, run_id, receipt, cancelled_before_start, processing, active_run>>

Phases == {"none", "claimed", "running", "finished", "rejected", "cancelled"}
Receipts == {"none", "ack", "rejected", "conflict"}

Init ==
  /\ phase = "none"
  /\ run_id = 0
  /\ receipt = "none"
  /\ cancelled_before_start = FALSE
  /\ processing = FALSE
  /\ active_run = 0

Submit ==
  /\ phase = "none"
  /\ ~processing
  /\ \E r \in 1..MaxRuns :
       /\ phase' = "claimed"
       /\ run_id' = r
       /\ receipt' = "ack"
       /\ processing' = TRUE
       /\ UNCHANGED <<cancelled_before_start, active_run>>

SubmitBusy ==
  /\ phase = "none"
  /\ processing
  /\ phase' = "rejected"
  /\ receipt' = "rejected"
  /\ UNCHANGED <<run_id, cancelled_before_start, processing, active_run>>

Start ==
  /\ phase = "claimed"
  /\ phase' = "running"
  /\ active_run' = run_id
  /\ UNCHANGED <<run_id, receipt, cancelled_before_start, processing>>

CancelBeforeStart ==
  /\ phase = "claimed"
  /\ phase' = "cancelled"
  /\ cancelled_before_start' = TRUE
  /\ processing' = FALSE
  /\ UNCHANGED <<run_id, receipt, active_run>>

CancelRunning ==
  /\ phase = "running"
  /\ phase' = "cancelled"
  /\ active_run' = 0
  /\ processing' = FALSE
  /\ UNCHANGED <<run_id, receipt, cancelled_before_start>>

Finish ==
  /\ phase = "running"
  /\ phase' = "finished"
  /\ active_run' = 0
  /\ processing' = FALSE
  /\ receipt' = "ack"
  /\ UNCHANGED <<run_id, cancelled_before_start>>

DuplicateOk ==
  /\ phase # "none"
  /\ run_id # 0
  /\ receipt' = "ack"
  /\ UNCHANGED <<phase, run_id, cancelled_before_start, processing, active_run>>

DuplicateConflict ==
  /\ phase # "none"
  /\ run_id # 0
  /\ receipt' = "conflict"
  /\ UNCHANGED <<phase, run_id, cancelled_before_start, processing, active_run>>

Reject ==
  /\ phase = "none"
  /\ phase' = "rejected"
  /\ receipt' = "rejected"
  /\ UNCHANGED <<run_id, cancelled_before_start, processing, active_run>>

Stutter ==
  /\ phase \in {"finished", "rejected", "cancelled"}
  /\ UNCHANGED vars

Next ==
  \/ Submit \/ SubmitBusy \/ Start
  \/ CancelBeforeStart \/ CancelRunning \/ Finish
  \/ DuplicateOk \/ DuplicateConflict \/ Reject
  \/ Stutter

Progress == Start \/ CancelBeforeStart \/ CancelRunning \/ Finish \/ Reject
Spec == Init /\ [][Next]_vars /\ WF_vars(Next) /\ WF_vars(Progress)

TypeOK ==
  /\ phase \in Phases
  /\ run_id \in 0..MaxRuns
  /\ receipt \in Receipts
  /\ cancelled_before_start \in BOOLEAN
  /\ processing \in BOOLEAN
  /\ active_run \in 0..MaxRuns

RunIdStable == [][run_id # 0 => run_id' = run_id]_run_id
ProcessingImpliesPhase == processing => phase \in {"claimed", "running"}
ActiveRunBelongs == active_run # 0 => active_run = run_id
CancelBeforeStartNoRun == cancelled_before_start => phase # "running"
ReceiptAckHasRun == receipt = "ack" => run_id # 0
RejectedNoActive == receipt = "rejected" => active_run = 0
EventuallySettled == <>(phase \in {"finished", "rejected", "cancelled"})
NoDuplicateRun == [][phase # "none" /\ phase' # "none" => run_id' = run_id]_run_id

====