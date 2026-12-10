---- MODULE StreamResume ----
EXTENDS Naturals, Sequences, TLC

CONSTANTS MaxEvents, MaxRuns

VARIABLES produced, cursor, delivered, connected, resume_from,
          tok_produced, tok_cursor, tok_delivered, resume_token,
          next_seq, tok_next, current_run, other_events

vars == <<produced, cursor, delivered, connected, resume_from,
         tok_produced, tok_cursor, tok_delivered, resume_token,
         next_seq, tok_next, current_run, other_events>>

Init ==
  /\ produced = <<>>
  /\ cursor = 0
  /\ delivered = {}
  /\ connected = TRUE
  /\ resume_from = 0
  /\ tok_produced = <<>>
  /\ tok_cursor = 0
  /\ tok_delivered = {}
  /\ resume_token = 0
  /\ next_seq = 1
  /\ tok_next = 1
  /\ current_run = 1
  /\ other_events = 0

Produce ==
  /\ Len(produced) < MaxEvents
  /\ produced' = Append(produced, next_seq)
  /\ next_seq' = next_seq + 1
  /\ UNCHANGED <<cursor, delivered, connected, resume_from,
                 tok_produced, tok_cursor, tok_delivered, resume_token,
                 tok_next, current_run, other_events>>

ProduceOther ==
  /\ other_events < MaxEvents
  /\ other_events' = other_events + 1
  /\ UNCHANGED <<produced, cursor, delivered, connected, resume_from,
                 tok_produced, tok_cursor, tok_delivered, resume_token,
                 next_seq, tok_next, current_run>>

Deliver ==
  /\ connected
  /\ cursor < Len(produced)
  /\ cursor' = cursor + 1
  /\ delivered' = delivered \cup {cursor + 1}
  /\ UNCHANGED <<produced, resume_from, tok_produced, tok_cursor, tok_delivered,
                 resume_token, next_seq, tok_next, current_run, other_events, connected>>

Disconnect ==
  /\ connected
  /\ connected' = FALSE
  /\ UNCHANGED <<produced, cursor, delivered, resume_from,
                 tok_produced, tok_cursor, tok_delivered, resume_token,
                 next_seq, tok_next, current_run, other_events>>

Reconnect ==
  /\ ~connected
  /\ connected' = TRUE
  /\ resume_from' = cursor
  /\ resume_token' = tok_cursor
  /\ UNCHANGED <<produced, cursor, delivered,
                 tok_produced, tok_cursor, tok_delivered,
                 next_seq, tok_next, current_run, other_events>>

NewRun ==
  /\ current_run < MaxRuns
  /\ current_run' = current_run + 1
  /\ produced' = <<>>
  /\ cursor' = 0
  /\ delivered' = {}
  /\ resume_from' = 0
  /\ tok_produced' = <<>>
  /\ tok_cursor' = 0
  /\ tok_delivered' = {}
  /\ resume_token' = 0
  /\ next_seq' = 1
  /\ tok_next' = 1
  /\ UNCHANGED <<connected, other_events>>

ProduceToken ==
  /\ Len(tok_produced) < MaxEvents
  /\ tok_produced' = Append(tok_produced, tok_next)
  /\ tok_next' = tok_next + 1
  /\ UNCHANGED <<produced, cursor, delivered, connected, resume_from,
                 tok_cursor, tok_delivered, resume_token,
                 next_seq, current_run, other_events>>

DeliverToken ==
  /\ connected
  /\ tok_cursor < Len(tok_produced)
  /\ tok_cursor' = tok_cursor + 1
  /\ tok_delivered' = tok_delivered \cup {tok_cursor + 1}
  /\ UNCHANGED <<produced, cursor, delivered, resume_from,
                 tok_produced, resume_token, next_seq, tok_next,
                 current_run, other_events, connected>>

Next ==
  \/ Produce \/ ProduceOther \/ Deliver
  \/ Disconnect \/ Reconnect \/ NewRun
  \/ ProduceToken \/ DeliverToken

Spec == Init /\ [][Next]_vars /\ WF_vars(Deliver) /\ WF_vars(DeliverToken)

TypeOK ==
  /\ produced \in Seq(Nat)
  /\ cursor \in Nat
  /\ delivered \subseteq Nat
  /\ connected \in BOOLEAN
  /\ resume_from \in Nat
  /\ tok_produced \in Seq(Nat)
  /\ tok_cursor \in Nat
  /\ tok_delivered \subseteq Nat
  /\ resume_token \in Nat
  /\ next_seq \in Nat
  /\ tok_next \in Nat
  /\ current_run \in 1..MaxRuns
  /\ other_events \in 0..MaxEvents

SeqBound == Len(produced) <= MaxEvents
TokSeqBound == Len(tok_produced) <= MaxEvents
CursorBound == cursor <= Len(produced)
TokCursorBound == tok_cursor <= Len(tok_produced)
DeliveredPrefix == delivered = 1..cursor
TokenDeliveredPrefix == tok_delivered = 1..tok_cursor
SeqMonotone == next_seq = Len(produced) + 1
TokSeqMonotone == tok_next = Len(tok_produced) + 1
ResumeNoDuplicate == resume_from <= cursor
ResumeTokenNoDuplicate == resume_token <= tok_cursor
OtherIsolated ==
  [][other_events' # other_events =>
      UNCHANGED <<produced, cursor, delivered, connected, resume_from,
                   tok_produced, tok_cursor, tok_delivered, resume_token,
                   next_seq, tok_next, current_run>>]_vars
EventuallyDelivered ==
  (connected /\ cursor < Len(produced)) ~> (~connected \/ cursor = Len(produced))
EventuallyTokens ==
  (connected /\ tok_cursor < Len(tok_produced)) ~> (~connected \/ tok_cursor = Len(tok_produced))

====
