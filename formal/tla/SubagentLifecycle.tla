---- MODULE SubagentLifecycle ----
EXTENDS Naturals, TLC

VARIABLES status, cancel_requested, finished_at_set

vars == <<status, cancel_requested, finished_at_set>>

Statuses == {"thinking", "tool_calling", "waiting", "cancelling", "interrupted", "completed", "failed"}
Active == {"thinking", "tool_calling", "waiting", "cancelling"}
Terminal == {"interrupted", "completed", "failed"}

Init ==
  /\ status = "thinking"
  /\ cancel_requested = FALSE
  /\ finished_at_set = FALSE

ToolStart ==
  /\ status = "thinking"
  /\ status' = "tool_calling"
  /\ UNCHANGED <<cancel_requested, finished_at_set>>

ToolDone ==
  /\ status = "tool_calling"
  /\ status' = "thinking"
  /\ UNCHANGED <<cancel_requested, finished_at_set>>

Wait ==
  /\ status \in {"thinking", "tool_calling"}
  /\ status' = "waiting"
  /\ UNCHANGED <<cancel_requested, finished_at_set>>

Resume ==
  /\ status = "waiting"
  /\ status' = "thinking"
  /\ UNCHANGED <<cancel_requested, finished_at_set>>

Cancel ==
  /\ status \in {"thinking", "tool_calling", "waiting"}
  /\ status' = "cancelling"
  /\ cancel_requested' = TRUE
  /\ UNCHANGED finished_at_set

Finish ==
  /\ status \in {"thinking", "tool_calling", "waiting", "cancelling"}
  /\ status' \in {"completed", "failed", "interrupted"}
  /\ finished_at_set' = TRUE
  /\ UNCHANGED cancel_requested

Stutter ==
  /\ status \in Terminal
  /\ UNCHANGED vars

Next == ToolStart \/ ToolDone \/ Wait \/ Resume \/ Cancel \/ Finish \/ Stutter
Spec == Init /\ [][Next]_vars /\ WF_vars(Cancel \/ Finish)

TypeOK ==
  /\ status \in Statuses
  /\ cancel_requested \in BOOLEAN
  /\ finished_at_set \in BOOLEAN

TerminalAbsorbing == [][(status \in Terminal) => (status' = status)]_status
FinishedAtSet == status \in Terminal => finished_at_set
CancellingRequested == status = "cancelling" => cancel_requested
CancelEventuallyTerminal == (cancel_requested = TRUE) ~> (status \in Terminal)

====