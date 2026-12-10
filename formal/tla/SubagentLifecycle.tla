---- MODULE SubagentLifecycle ----
EXTENDS Naturals, TLC

VARIABLES status, finished_at_set

vars == <<status, finished_at_set>>

Terminal == {"cancelled", "completed", "failed"}
Statuses == {"running"} \cup Terminal

Init ==
  /\ status = "running"
  /\ finished_at_set = FALSE

Cancel ==
  /\ status = "running"
  /\ status' = "cancelled"
  /\ finished_at_set' = TRUE

Finish ==
  /\ status = "running"
  /\ status' \in {"completed", "failed"}
  /\ finished_at_set' = TRUE

Stutter ==
  /\ status \in Terminal
  /\ UNCHANGED vars

Next == Cancel \/ Finish \/ Stutter
Spec == Init /\ [][Next]_vars /\ WF_vars(Cancel \/ Finish)

TypeOK ==
  /\ status \in Statuses
  /\ finished_at_set \in BOOLEAN

TerminalAbsorbing ==
  [][(status \in Terminal) => (status' = status /\ finished_at_set' = finished_at_set)]_vars
FinishedAtSet == (status \in Terminal) = finished_at_set
EventuallyTerminal == <>(status \in Terminal)

====
