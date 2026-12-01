---- MODULE ModelAssets ----
EXTENDS Naturals, TLC

CONSTANTS Kinds

VARIABLES state, locked

vars == <<state, locked>>

States == {"missing", "cached", "downloading", "loading", "ready", "failed"}
Active == {"downloading", "loading"}
Settled == {"ready", "failed"}

Init ==
  /\ state = [k \in Kinds |-> "missing"]
  /\ locked = [k \in Kinds |-> FALSE]

Prepare(k) ==
  /\ k \in Kinds
  /\ state[k] \in {"missing", "cached", "failed"}
  /\ ~locked[k]
  /\ state' = [state EXCEPT ![k] = "downloading"]
  /\ locked' = [locked EXCEPT ![k] = TRUE]

DownloadOk(k) ==
  /\ k \in Kinds
  /\ state[k] = "downloading"
  /\ locked[k]
  /\ state' = [state EXCEPT ![k] = "loading"]
  /\ UNCHANGED locked

DownloadFail(k) ==
  /\ k \in Kinds
  /\ state[k] = "downloading"
  /\ locked[k]
  /\ state' = [state EXCEPT ![k] = "failed"]
  /\ locked' = [locked EXCEPT ![k] = FALSE]

LoadOk(k) ==
  /\ k \in Kinds
  /\ state[k] = "loading"
  /\ locked[k]
  /\ state' = [state EXCEPT ![k] = "ready"]
  /\ locked' = [locked EXCEPT ![k] = FALSE]

LoadFail(k) ==
  /\ k \in Kinds
  /\ state[k] = "loading"
  /\ locked[k]
  /\ state' = [state EXCEPT ![k] = "failed"]
  /\ locked' = [locked EXCEPT ![k] = FALSE]

Blocked(k) ==
  /\ k \in Kinds
  /\ locked[k]
  /\ UNCHANGED vars

Stutter ==
  /\ \A k \in Kinds : state[k] \in Settled
  /\ UNCHANGED vars

Next ==
  \/ \E k \in Kinds : Prepare(k)
  \/ \E k \in Kinds : DownloadOk(k)
  \/ \E k \in Kinds : DownloadFail(k)
  \/ \E k \in Kinds : LoadOk(k)
  \/ \E k \in Kinds : LoadFail(k)
  \/ \E k \in Kinds : Blocked(k)
  \/ Stutter

Spec == Init /\ [][Next]_vars

TypeOK ==
  /\ state \in [Kinds -> States]
  /\ locked \in [Kinds -> BOOLEAN]

LockImpliesActive == \A k \in Kinds : locked[k] => state[k] \in Active
SettledNoLock == \A k \in Kinds : state[k] \in Settled => ~locked[k]
SingleFlight == \A k \in Kinds : locked[k] \/ ~locked[k]
NoConcurrentLoad == \A k \in Kinds : state[k] = "loading" => locked[k]

====