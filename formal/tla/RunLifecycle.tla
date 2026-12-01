---- MODULE RunLifecycle ----
EXTENDS Naturals, TLC

CONSTANTS MaxRetries, StorageWorks

VARIABLES status, persisted, save_failures, last_event, terminal_emitted

vars == <<status, persisted, save_failures, last_event, terminal_emitted>>

Statuses == {"running", "finished", "failed", "interrupted", "empty_answer"}
Events == {"none", "run_finished", "run_failed", "run_interrupted", "run_persisted", "run_save_failed"}

Init ==
  /\ status = "running"
  /\ persisted = FALSE
  /\ save_failures = 0
  /\ last_event = "none"
  /\ terminal_emitted = FALSE

Finish ==
  /\ status = "running"
  /\ status' \in {"finished", "empty_answer"}
  /\ last_event' = "run_finished"
  /\ terminal_emitted' = TRUE
  /\ UNCHANGED <<persisted, save_failures>>

Fail ==
  /\ status = "running"
  /\ status' = "failed"
  /\ last_event' = "run_failed"
  /\ terminal_emitted' = TRUE
  /\ UNCHANGED <<persisted, save_failures>>

Cancel ==
  /\ status = "running"
  /\ status' = "interrupted"
  /\ last_event' = "run_interrupted"
  /\ terminal_emitted' = TRUE
  /\ UNCHANGED <<persisted, save_failures>>

Restart ==
  /\ status = "running"
  /\ status' = "interrupted"
  /\ last_event' = "run_interrupted"
  /\ terminal_emitted' = TRUE
  /\ UNCHANGED <<persisted, save_failures>>

PersistOk ==
  /\ status # "running"
  /\ ~persisted
  /\ StorageWorks
  /\ persisted' = TRUE
  /\ last_event' = "run_persisted"
  /\ UNCHANGED <<status, save_failures, terminal_emitted>>

PersistFail ==
  /\ status # "running"
  /\ ~persisted
  /\ ~StorageWorks
  /\ save_failures < MaxRetries
  /\ save_failures' = save_failures + 1
  /\ last_event' = "run_save_failed"
  /\ UNCHANGED <<status, persisted, terminal_emitted>>

RetryPersist ==
  /\ status # "running"
  /\ ~persisted
  /\ save_failures > 0
  /\ StorageWorks
  /\ persisted' = TRUE
  /\ last_event' = "run_persisted"
  /\ UNCHANGED <<status, save_failures, terminal_emitted>>

Stutter ==
  /\ status # "running"
  /\ (persisted \/ save_failures = MaxRetries)
  /\ UNCHANGED vars

Next ==
  \/ Finish \/ Fail \/ Cancel \/ Restart
  \/ PersistOk \/ PersistFail \/ RetryPersist
  \/ Stutter

Spec == Init /\ [][Next]_vars /\ WF_vars(Next)

TypeOK ==
  /\ status \in Statuses
  /\ persisted \in BOOLEAN
  /\ save_failures \in Nat
  /\ last_event \in Events
  /\ terminal_emitted \in BOOLEAN

TerminalImmutable == [][status # "running" => status' = status]_status
PersistedImpliesTerminal == persisted => status # "running"
TerminalEmitted == terminal_emitted => status # "running"
SaveBound == save_failures <= MaxRetries
PersistedEvent == persisted => last_event = "run_persisted"
EventuallyTerminal == <>(status # "running")
EventuallySettled == <>(persisted \/ save_failures = MaxRetries)

====