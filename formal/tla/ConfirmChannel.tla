---- MODULE ConfirmChannel ----
EXTENDS Naturals, TLC

CONSTANTS Runs

VARIABLES pending, request_run, confirmation_run, decision, closed, executed, forged

vars == <<pending, request_run, confirmation_run, decision, closed, executed, forged>>

Decisions == {"none", "allow", "deny", "timeout", "disconnect"}

Init ==
  /\ pending = 0
  /\ request_run = 1
  /\ confirmation_run = 1
  /\ decision = "none"
  /\ closed = FALSE
  /\ executed = FALSE
  /\ forged = FALSE

Request ==
  /\ pending = 0
  /\ \E r \in Runs :
       /\ pending' = 1
       /\ request_run' = r
       /\ confirmation_run' = r
       /\ decision' = "none"
       /\ executed' = FALSE
       /\ UNCHANGED <<closed, forged>>

Forge ==
  /\ pending = 1
  /\ forged' = TRUE
  /\ UNCHANGED <<pending, request_run, confirmation_run, decision, closed, executed>>

Approve ==
  /\ pending = 1
  /\ decision = "none"
  /\ ~closed
  /\ decision' = "allow"
  /\ UNCHANGED <<pending, request_run, confirmation_run, closed, executed, forged>>

Deny ==
  /\ pending = 1
  /\ decision = "none"
  /\ ~closed
  /\ decision' = "deny"
  /\ UNCHANGED <<pending, request_run, confirmation_run, closed, executed, forged>>

Timeout ==
  /\ pending = 1
  /\ decision = "none"
  /\ decision' = "timeout"
  /\ UNCHANGED <<pending, request_run, confirmation_run, closed, executed, forged>>

Disconnect ==
  /\ ~closed
  /\ closed' = TRUE
  /\ decision' = IF pending = 1 /\ decision = "none" THEN "disconnect" ELSE decision
  /\ UNCHANGED <<pending, request_run, confirmation_run, executed, forged>>

Execute ==
  /\ pending = 1
  /\ decision = "allow"
  /\ ~closed
  /\ executed' = TRUE
  /\ pending' = 0
  /\ UNCHANGED <<request_run, confirmation_run, decision, closed, forged>>

Reset ==
  /\ pending = 1
  /\ decision # "none"
  /\ pending' = 0
  /\ UNCHANGED <<request_run, confirmation_run, decision, closed, executed, forged>>

Decide == Approve \/ Deny \/ Timeout \/ Disconnect
Next == Request \/ Forge \/ Decide \/ Execute \/ Reset
Spec == Init /\ [][Next]_vars /\ WF_vars(Next) /\ WF_vars(Decide)

TypeOK ==
  /\ pending \in {0, 1}
  /\ request_run \in Runs
  /\ confirmation_run \in Runs
  /\ decision \in Decisions
  /\ closed \in BOOLEAN
  /\ executed \in BOOLEAN
  /\ forged \in BOOLEAN

RunBinding == confirmation_run = request_run
ExecutedImpliesAllowed == executed => decision = "allow"
ExecutedImpliesOpen == executed => ~closed
ExpiredNoExecute == decision \in {"timeout", "disconnect", "deny"} => ~executed
DecisionStable == [][decision # "none" => (decision' = decision \/ decision' = "none")]_decision
EventualDecision == <>(decision # "none")
EventualExecuteOrBlock == <>(executed \/ decision \in {"deny", "timeout", "disconnect"})

====