---- MODULE Collaboration ----
EXTENDS Naturals, TLC

CONSTANTS NChildren, MaxMsgs, MaxReq

Children == 1..NChildren
Endpoint == 0..NChildren
Kinds == {"progress", "question", "reply", "instruction", "result"}
Deliveries == {"queued", "applied", "rejected"}
QStates == {"", "open", "answered", "expired", "closed"}

Msg == [present : BOOLEAN,
        req : 0..MaxReq,
        sender : Endpoint,
        recipient : Endpoint,
        kind : Kinds,
        delivery : Deliveries,
        qstate : QStates,
        question : 0..MaxMsgs,
        applied_by : Endpoint]

VARIABLES msg, next_id, active, closed, error, dterm, qterm

vars == <<msg, next_id, active, closed, error, dterm, qterm>>

Empty == [present |-> FALSE, req |-> 0, sender |-> 0, recipient |-> 0,
          kind |-> "progress", delivery |-> "queued", qstate |-> "",
          question |-> 0, applied_by |-> 0]

Init ==
  /\ msg = [i \in 1..MaxMsgs |-> Empty]
  /\ next_id = 1
  /\ active = [c \in Children |-> TRUE]
  /\ closed = FALSE
  /\ error = FALSE
  /\ dterm = {}
  /\ qterm = {}

Existing(sender, r) ==
  \E i \in 1..MaxMsgs : msg[i].present /\ msg[i].sender = sender /\ msg[i].req = r

Send(sender, recipient, kind, qstate, question) ==
  /\ ~closed
  /\ next_id <= MaxMsgs
  /\ \E r \in 0..MaxReq :
       IF Existing(sender, r)
       THEN /\ msg' = msg
            /\ next_id' = next_id
            /\ error' = error
       ELSE /\ msg' = [msg EXCEPT ![next_id] =
                         [present |-> TRUE, req |-> r, sender |-> sender,
                          recipient |-> recipient, kind |-> kind,
                          delivery |-> "queued", qstate |-> qstate,
                          question |-> question, applied_by |-> 0]]
            /\ next_id' = next_id + 1
            /\ error' = error
  /\ UNCHANGED <<active, closed, dterm, qterm>>

SendProgress(c) ==
  /\ c \in Children
  /\ active[c]
  /\ Send(c, 0, "progress", "", 0)

SendQuestion(c) ==
  /\ c \in Children
  /\ active[c]
  /\ Send(c, 0, "question", "open", 0)

SendInstruction(c) ==
  /\ c \in Children
  /\ active[c]
  /\ Send(0, c, "instruction", "", 0)

SendResult(c) ==
  /\ c \in Children
  /\ active[c]
  /\ Send(c, 0, "result", "", 0)

SendReply(q) ==
  /\ ~closed
  /\ q \in 1..MaxMsgs
  /\ msg[q].present
  /\ msg[q].kind = "question"
  /\ next_id <= MaxMsgs
  /\ \E r \in 0..MaxReq :
       IF Existing(0, r)
       THEN /\ msg' = msg
            /\ next_id' = next_id
            /\ error' = error
            /\ qterm' = qterm
       ELSE /\ msg[q].qstate = "open"
            /\ msg' = [msg EXCEPT
                         ![next_id] = [present |-> TRUE, req |-> r, sender |-> 0,
                                       recipient |-> msg[q].sender, kind |-> "reply",
                                       delivery |-> "queued", qstate |-> "",
                                       question |-> q, applied_by |-> 0],
                         ![q].qstate = "answered"]
            /\ next_id' = next_id + 1
            /\ error' = error
            /\ qterm' = qterm \cup {q}
  /\ UNCHANGED <<active, closed, dterm>>

ApplyParent(i) ==
  /\ i \in 1..MaxMsgs
  /\ msg[i].present
  /\ msg[i].recipient = 0
  /\ msg[i].delivery = "queued"
  /\ msg' = [msg EXCEPT ![i] = [msg[i] EXCEPT !.delivery = "applied", !.applied_by = 0]]
  /\ dterm' = dterm \cup {i}
  /\ UNCHANGED <<next_id, active, closed, error, qterm>>

ApplyChild(c, i) ==
  /\ c \in Children
  /\ i \in 1..MaxMsgs
  /\ msg[i].present
  /\ msg[i].recipient = c
  /\ msg[i].delivery = "queued"
  /\ msg' = [msg EXCEPT ![i] = [msg[i] EXCEPT !.delivery = "applied", !.applied_by = c]]
  /\ dterm' = dterm \cup {i}
  /\ UNCHANGED <<next_id, active, closed, error, qterm>>

Expire(q) ==
  /\ q \in 1..MaxMsgs
  /\ msg[q].present
  /\ msg[q].kind = "question"
  /\ msg[q].qstate = "open"
  /\ msg' = [msg EXCEPT ![q] = [msg[q] EXCEPT !.qstate = "expired"]]
  /\ qterm' = qterm \cup {q}
  /\ UNCHANGED <<next_id, active, closed, error, dterm>>

CloseMsg(m) ==
  [m EXCEPT !.delivery = IF m.delivery = "queued" THEN "rejected" ELSE m.delivery,
             !.qstate = IF m.qstate = "open" THEN "closed" ELSE m.qstate]

Close ==
  /\ ~closed
  /\ closed' = TRUE
  /\ msg' = [i \in 1..MaxMsgs |-> CloseMsg(msg[i])]
  /\ dterm' = dterm \cup {i \in 1..MaxMsgs : msg[i].present /\ msg[i].delivery = "queued"}
  /\ qterm' = qterm \cup {i \in 1..MaxMsgs : msg[i].present /\ msg[i].qstate = "open"}
  /\ UNCHANGED <<next_id, active, error>>

FinishChild(c) ==
  /\ c \in Children
  /\ active[c]
  /\ active' = [active EXCEPT ![c] = FALSE]
  /\ UNCHANGED <<msg, next_id, closed, error, dterm, qterm>>

Conflict(i) ==
  /\ i \in 1..MaxMsgs
  /\ msg[i].present
  /\ error' = TRUE
  /\ UNCHANGED <<msg, next_id, active, closed, dterm, qterm>>

Stutter ==
  /\ closed
  /\ \A c \in Children : ~active[c]
  /\ UNCHANGED vars

Next ==
  \/ SendProgress(1) \/ SendProgress(2)
  \/ SendQuestion(1) \/ SendQuestion(2)
  \/ SendInstruction(1) \/ SendInstruction(2)
  \/ SendResult(1) \/ SendResult(2)
  \/ \E q \in 1..MaxMsgs : SendReply(q)
  \/ \E i \in 1..MaxMsgs : ApplyParent(i)
  \/ \E c \in Children, i \in 1..MaxMsgs : ApplyChild(c, i)
  \/ \E q \in 1..MaxMsgs : Expire(q)
  \/ Close
  \/ FinishChild(1) \/ FinishChild(2)
  \/ \E i \in 1..MaxMsgs : Conflict(i)
  \/ Stutter

Spec == Init /\ [][Next]_vars

TypeOK ==
  /\ \A i \in 1..MaxMsgs : msg[i].present \in BOOLEAN
  /\ \A i \in 1..MaxMsgs : msg[i].req \in 0..MaxReq
  /\ \A i \in 1..MaxMsgs : msg[i].sender \in Endpoint
  /\ \A i \in 1..MaxMsgs : msg[i].recipient \in Endpoint
  /\ \A i \in 1..MaxMsgs : msg[i].kind \in Kinds
  /\ \A i \in 1..MaxMsgs : msg[i].delivery \in Deliveries
  /\ \A i \in 1..MaxMsgs : msg[i].qstate \in QStates
  /\ \A i \in 1..MaxMsgs : msg[i].question \in 0..MaxMsgs
  /\ \A i \in 1..MaxMsgs : msg[i].applied_by \in Endpoint
  /\ next_id \in 1..MaxMsgs + 1
  /\ active \in [Children -> BOOLEAN]
  /\ closed \in BOOLEAN
  /\ error \in BOOLEAN
  /\ dterm \subseteq 1..MaxMsgs
  /\ qterm \subseteq 1..MaxMsgs

ReplyTargetsAnswered ==
  \A i \in 1..MaxMsgs :
    msg[i].present /\ msg[i].kind = "reply" =>
      /\ msg[msg[i].question].present
      /\ msg[msg[i].question].kind = "question"
      /\ msg[msg[i].question].qstate = "answered"

OneReplyPerQuestion ==
  \A q \in 1..MaxMsgs :
    \A i, j \in 1..MaxMsgs :
      msg[i].present /\ msg[j].present /\ msg[i].kind = "reply" /\ msg[j].kind = "reply" /\
      msg[i].question = q /\ msg[j].question = q => i = j

UniqueRequest ==
  \A i, j \in 1..MaxMsgs :
    msg[i].present /\ msg[j].present /\ msg[i].sender = msg[j].sender /\
    msg[i].req = msg[j].req => i = j

AppliedRecipient ==
  \A i \in 1..MaxMsgs :
    msg[i].present /\ msg[i].delivery = "applied" => msg[i].applied_by = msg[i].recipient

ClosedNoQueued ==
  closed => \A i \in 1..MaxMsgs : ~(msg[i].present /\ msg[i].delivery = "queued")

TerminalStable ==
  /\ \A i \in dterm : msg[i].present /\ msg[i].delivery \in {"applied", "rejected"}
  /\ \A q \in qterm : msg[q].present /\ msg[q].qstate \in {"answered", "expired", "closed"}

NoResurrection ==
  /\ \A i \in 1..MaxMsgs : msg[i].delivery = "queued" => i \notin dterm
  /\ \A q \in 1..MaxMsgs : msg[q].qstate = "open" => q \notin qterm

====