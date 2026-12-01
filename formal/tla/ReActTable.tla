---- MODULE ReActTable ----
EXTENDS Naturals
States == {"INIT", "AWAIT_MODEL", "EXECUTE_TOOL", "RECOVER", "ANSWER", "DONE"}
Events == {"START", "TOOLS_REQUESTED", "ANSWER_READY", "FAULT", "TOOLS_DONE", "ROUND_READY", "ABORT", "ANSWER_VETOED", "TOOL_DONE", "TOOL_START", "STREAM_TOKEN", "STREAM_REASONING", "ANSWER_THOUGHT", "LOOP_WARNING", "BUDGET_REMINDER", "LLM_CALL", "DRIFT_SIGNAL", "COMPACTION", "MEMORY_REFRESH", "ANSWER_FINALIZED", "NONE"}
Transition(s, e) ==
  CASE s = "INIT" /\ e = "START" -> "AWAIT_MODEL"
  [] s = "AWAIT_MODEL" /\ e = "NONE" -> "AWAIT_MODEL"
  [] s = "AWAIT_MODEL" /\ e = "ROUND_READY" -> "AWAIT_MODEL"
  [] s = "AWAIT_MODEL" /\ e = "TOOLS_REQUESTED" -> "EXECUTE_TOOL"
  [] s = "AWAIT_MODEL" /\ e = "ANSWER_READY" -> "ANSWER"
  [] s = "AWAIT_MODEL" /\ e = "FAULT" -> "RECOVER"
  [] s = "EXECUTE_TOOL" /\ e = "TOOLS_DONE" -> "AWAIT_MODEL"
  [] s = "EXECUTE_TOOL" /\ e = "ANSWER_READY" -> "ANSWER"
  [] s = "EXECUTE_TOOL" /\ e = "FAULT" -> "RECOVER"
  [] s = "RECOVER" /\ e = "ROUND_READY" -> "AWAIT_MODEL"
  [] s = "RECOVER" /\ e = "ANSWER_READY" -> "ANSWER"
  [] s = "RECOVER" /\ e = "ABORT" -> "DONE"
  [] s = "ANSWER" /\ e = "ANSWER_VETOED" -> "AWAIT_MODEL"
  [] s = "ANSWER" /\ e = "NONE" -> "DONE"
  [] OTHER -> "UNDEFINED"
Domain(s) == { e \in Events : Transition(s, e) # "UNDEFINED" }
HasUnconditional(s) == Transition(s, "NONE") # "UNDEFINED"
====
