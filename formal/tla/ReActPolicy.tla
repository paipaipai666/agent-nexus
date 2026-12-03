---- MODULE ReActPolicy ----
EXTENDS Naturals, TLC

CONSTANTS MaxSteps, MaxRetries, MaxVetoes, MaxDegrades

VARIABLES pc, steps, retries, vetoes, degrades, strategy, last_answer, aborted

vars == <<pc, steps, retries, vetoes, degrades, strategy, last_answer, aborted>>

Strategies == {"NATIVE", "JSON", "PROMPT"}

Init ==
  /\ pc = "AWAIT_MODEL"
  /\ steps = 0
  /\ retries = 0
  /\ vetoes = 0
  /\ degrades = 0
  /\ strategy = "NATIVE"
  /\ last_answer = FALSE
  /\ aborted = FALSE

Rank(s) == CASE s = "NATIVE" -> 2 [] s = "JSON" -> 1 [] OTHER -> 0
NextStrategy(s) == CASE s = "NATIVE" -> "JSON" [] s = "JSON" -> "PROMPT" [] OTHER -> "PROMPT"

RoundTools ==
  /\ pc = "AWAIT_MODEL"
  /\ steps < MaxSteps
  /\ pc' = "EXECUTE_TOOL"
  /\ steps' = steps + 1
  /\ UNCHANGED <<retries, vetoes, degrades, strategy, last_answer, aborted>>

RoundAnswer ==
  /\ pc = "AWAIT_MODEL"
  /\ steps < MaxSteps
  /\ pc' = "ANSWER"
  /\ steps' = steps + 1
  /\ last_answer' = TRUE
  /\ UNCHANGED <<retries, vetoes, degrades, strategy, aborted>>

RoundFault ==
  /\ pc = "AWAIT_MODEL"
  /\ steps < MaxSteps
  /\ pc' = "RECOVER"
  /\ steps' = steps + 1
  /\ UNCHANGED <<retries, vetoes, degrades, strategy, last_answer, aborted>>

RoundAtLimit ==
  /\ pc = "AWAIT_MODEL"
  /\ steps >= MaxSteps
  /\ pc' = "ANSWER"
  /\ last_answer' = TRUE
  /\ UNCHANGED <<steps, retries, vetoes, degrades, strategy, aborted>>

ToolDone ==
  /\ pc = "EXECUTE_TOOL"
  /\ pc' = "AWAIT_MODEL"
  /\ retries' = 0
  /\ UNCHANGED <<steps, vetoes, degrades, strategy, last_answer, aborted>>

ToolAnswer ==
  /\ pc = "EXECUTE_TOOL"
  /\ pc' = "ANSWER"
  /\ last_answer' = TRUE
  /\ UNCHANGED <<steps, retries, vetoes, degrades, strategy, aborted>>

ToolFault ==
  /\ pc = "EXECUTE_TOOL"
  /\ pc' = "RECOVER"
  /\ UNCHANGED <<steps, retries, vetoes, degrades, strategy, last_answer, aborted>>

RetryFault ==
  /\ pc = "RECOVER"
  /\ retries < MaxRetries
  /\ pc' = "AWAIT_MODEL"
  /\ retries' = retries + 1
  /\ UNCHANGED <<steps, vetoes, degrades, strategy, last_answer, aborted>>

DegradeFault ==
  /\ pc = "RECOVER"
  /\ degrades < MaxDegrades
  /\ pc' = "AWAIT_MODEL"
  /\ degrades' = degrades + 1
  /\ strategy' = NextStrategy(strategy)
  /\ UNCHANGED <<steps, retries, vetoes, last_answer, aborted>>

Salvage ==
  /\ pc = "RECOVER"
  /\ pc' = "ANSWER"
  /\ last_answer' = TRUE
  /\ UNCHANGED <<steps, retries, vetoes, degrades, strategy, aborted>>

Abort ==
  /\ pc = "RECOVER"
  /\ pc' = "DONE"
  /\ aborted' = TRUE
  /\ UNCHANGED <<steps, retries, vetoes, degrades, strategy, last_answer>>

Veto ==
  /\ pc = "ANSWER"
  /\ vetoes < MaxVetoes
  /\ pc' = "AWAIT_MODEL"
  /\ vetoes' = vetoes + 1
  /\ last_answer' = FALSE
  /\ UNCHANGED <<steps, retries, degrades, strategy, aborted>>

Emit ==
  /\ pc = "ANSWER"
  /\ pc' = "DONE"
  /\ UNCHANGED <<steps, retries, vetoes, degrades, strategy, last_answer, aborted>>

Stutter ==
  /\ pc = "DONE"
  /\ UNCHANGED vars

Next ==
  \/ Stutter
  \/ RoundTools \/ RoundAnswer \/ RoundFault \/ RoundAtLimit
  \/ ToolDone \/ ToolAnswer \/ ToolFault
  \/ RetryFault \/ DegradeFault \/ Salvage \/ Abort
  \/ Veto \/ Emit

Spec == Init /\ [][Next]_vars /\ WF_vars(Next)

TypeOK ==
  /\ pc \in {"AWAIT_MODEL", "EXECUTE_TOOL", "RECOVER", "ANSWER", "DONE"}
  /\ steps \in Nat
  /\ retries \in Nat
  /\ vetoes \in Nat
  /\ degrades \in Nat
  /\ strategy \in Strategies
  /\ last_answer \in BOOLEAN
  /\ aborted \in BOOLEAN

Bounds ==
  /\ steps <= MaxSteps
  /\ retries <= MaxRetries
  /\ vetoes <= MaxVetoes
  /\ degrades <= MaxDegrades

StrategyMonotone == [][Rank(strategy') <= Rank(strategy)]_strategy
EventuallyDone == <>(pc = "DONE")
DoneAbsorbing == [](pc = "DONE" => [](pc = "DONE"))
DoneHasAnswerOrAbort == [](pc = "DONE" => last_answer \/ aborted)

====