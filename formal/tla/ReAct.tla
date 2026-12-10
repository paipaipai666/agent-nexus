---- MODULE ReAct ----
EXTENDS Naturals, Sequences, TLC, ReActTable

CONSTANT MaxQueue

VARIABLES pc, queue, last_answer, aborted, halted

vars == <<pc, queue, last_answer, aborted, halted>>

States == {row[1] : row \in TransitionRows} \cup {row[3] : row \in TransitionRows}
Events == {row[2] : row \in TransitionRows} \ {"NONE"}

Transition(s, e) ==
  LET matches == {row \in TransitionRows : row[1] = s /\ row[2] = e}
  IN IF matches = {} THEN "UNDEFINED" ELSE (CHOOSE row \in matches : TRUE)[3]

Domain(s) == {e \in Events : Transition(s, e) # "UNDEFINED"}
HasUnconditional(s) == Transition(s, "NONE") # "UNDEFINED"

Init ==
  /\ pc = "INIT"
  /\ queue = <<"START">>
  /\ last_answer = FALSE
  /\ aborted = FALSE
  /\ halted = FALSE

Outputs(s, e) ==
  LET nxt == Transition(s, e)
  IN IF nxt = "UNDEFINED"
     THEN {}
     ELSE LET dom == Domain(nxt)
          IN IF s = "INIT" \/ nxt = "DONE" \/ HasUnconditional(nxt)
             THEN {<<>>} \cup { <<x>> : x \in dom }
             ELSE { <<x>> : x \in dom }

QueueAfter(q, o) == Tail(q) \o o

AnswerIn(o) == \E i \in DOMAIN o : o[i] = "ANSWER_READY"
VetoIn(o) == \E i \in DOMAIN o : o[i] = "ANSWER_VETOED"
AbortIn(o) == \E i \in DOMAIN o : o[i] = "ABORT"

Fire ==
  /\ pc # "DONE"
  /\ ~halted
  /\ Len(queue) > 0
  /\ LET e == Head(queue)
         nxt == Transition(pc, e)
         out == Outputs(pc, e)
     IN /\ nxt # "UNDEFINED"
        /\ \E o \in out :
             /\ pc' = nxt
             /\ queue' = IF nxt = "DONE" THEN <<>> ELSE QueueAfter(queue, o)
             /\ Len(queue') <= MaxQueue
             /\ last_answer' = IF AnswerIn(o) THEN TRUE
                               ELSE IF e = "ANSWER_VETOED" THEN FALSE
                               ELSE last_answer
             /\ aborted' = (aborted \/ AbortIn(o))
             /\ halted' = FALSE

Auto ==
  /\ pc # "DONE"
  /\ ~halted
  /\ Len(queue) = 0
  /\ HasUnconditional(pc)
  /\ LET e == "NONE"
         nxt == Transition(pc, e)
         out == Outputs(pc, e)
     IN /\ nxt # "UNDEFINED"
        /\ \E o \in out :
             /\ pc' = nxt
             /\ queue' = IF nxt = "DONE" THEN <<>> ELSE o
             /\ Len(queue') <= MaxQueue
             /\ last_answer' = IF AnswerIn(o) THEN TRUE
                               ELSE IF e = "ANSWER_VETOED" THEN FALSE
                               ELSE last_answer
             /\ aborted' = (aborted \/ AbortIn(o))
             /\ halted' = FALSE

Halt ==
  /\ pc # "DONE"
  /\ ~halted
  /\ Len(queue) = 0
  /\ ~HasUnconditional(pc)
  /\ halted' = TRUE
  /\ UNCHANGED <<pc, queue, last_answer, aborted>>

Stutter ==
  /\ pc = "DONE"
  /\ UNCHANGED vars

Next == Fire \/ Auto \/ Halt \/ Stutter
Spec == Init /\ [][Next]_vars

TypeOK ==
  /\ pc \in States
  /\ queue \in Seq(Events)
  /\ last_answer \in BOOLEAN
  /\ aborted \in BOOLEAN
  /\ halted \in BOOLEAN

QueueBound == Len(queue) <= MaxQueue
HeadValid == Len(queue) = 0 \/ Transition(pc, Head(queue)) # "UNDEFINED"
NoHalt == halted = FALSE
DoneQueueEmpty == pc = "DONE" => queue = <<>>
AnswerStateHasAnswer == pc = "ANSWER" => last_answer
DoneHasAnswerOrAbort == pc = "DONE" => last_answer \/ aborted
DoneHasAnswer == pc = "DONE" => last_answer

====
