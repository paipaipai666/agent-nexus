---- MODULE WorkflowRuntime ----
EXTENDS Naturals, TLC

CONSTANTS NSteps

VARIABLES run_status, step_status, current

vars == <<run_status, step_status, current>>

Statuses == {"idle", "running", "completed"}
StepStatuses == {"pending", "running", "ok", "error", "skipped"}
Terminal == {"ok", "error", "skipped"}

Init ==
  /\ run_status = "idle"
  /\ step_status = [i \in 1..NSteps |-> "pending"]
  /\ current = 0

Start ==
  /\ run_status = "idle"
  /\ run_status' = "running"
  /\ step_status' = [i \in 1..NSteps |-> "pending"]
  /\ current' = 0

Run(i) ==
  /\ run_status = "running"
  /\ i \in 1..NSteps
  /\ step_status[i] = "pending"
  /\ \A j \in 1..NSteps : step_status[j] # "running"
  /\ step_status' = [step_status EXCEPT ![i] = "running"]
  /\ current' = i
  /\ UNCHANGED run_status

Ok(i) ==
  /\ run_status = "running"
  /\ i \in 1..NSteps
  /\ step_status[i] = "running"
  /\ step_status' = [step_status EXCEPT ![i] = "ok"]
  /\ UNCHANGED <<run_status, current>>

Error(i) ==
  /\ run_status = "running"
  /\ i \in 1..NSteps
  /\ step_status[i] = "running"
  /\ step_status' = [step_status EXCEPT ![i] = "error"]
  /\ UNCHANGED <<run_status, current>>

Skip(i) ==
  /\ run_status = "running"
  /\ i \in 1..NSteps
  /\ step_status[i] = "pending"
  /\ step_status' = [step_status EXCEPT ![i] = "skipped"]
  /\ UNCHANGED <<run_status, current>>

Finish ==
  /\ run_status = "running"
  /\ \A i \in 1..NSteps : step_status[i] \in Terminal
  /\ run_status' = "completed"
  /\ UNCHANGED <<step_status, current>>

Stutter ==
  /\ run_status = "completed"
  /\ UNCHANGED vars

Progress == \E i \in 1..NSteps : Run(i) \/ Ok(i) \/ Error(i) \/ Skip(i)

Next == Start \/ Progress \/ Finish \/ Stutter
Spec == Init /\ [][Next]_vars /\ WF_vars(Progress) /\ WF_vars(Start) /\ WF_vars(Finish)

TypeOK ==
  /\ run_status \in Statuses
  /\ step_status \in [1..NSteps -> StepStatuses]
  /\ current \in 0..NSteps

OneRunning ==
  \A i, j \in 1..NSteps : step_status[i] = "running" /\ step_status[j] = "running" => i = j
CompletedAllTerminal == run_status = "completed" => \A i \in 1..NSteps : step_status[i] \in Terminal
TerminalStable == [][\A i \in 1..NSteps : step_status[i] \in Terminal => step_status'[i] = step_status[i]]_step_status
EventuallyCompleted == <>(run_status = "completed")

====