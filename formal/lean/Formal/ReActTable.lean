import Std

namespace Formal.ReActTable

inductive State where
  | INIT
  | AWAIT_MODEL
  | EXECUTE_TOOL
  | RECOVER
  | ANSWER
  | DONE
  deriving DecidableEq, Repr

inductive Event where
  | START
  | TOOLS_REQUESTED
  | ANSWER_READY
  | FAULT
  | TOOLS_DONE
  | ROUND_READY
  | ABORT
  | ANSWER_VETOED
  | TOOL_DONE
  | TOOL_START
  | STREAM_TOKEN
  | STREAM_REASONING
  | ANSWER_THOUGHT
  | LOOP_WARNING
  | BUDGET_REMINDER
  | LLM_CALL
  | DRIFT_SIGNAL
  | COMPACTION
  | MEMORY_REFRESH
  | ANSWER_FINALIZED
  | NONE
  deriving DecidableEq, Repr

structure Transition where
  state : State
  event : Option Event
  next : State
  handler : String
  deriving DecidableEq, Repr

def table : List Transition := [
  { state := .INIT, event := some .START, next := .AWAIT_MODEL, handler := "_on_init" },
  { state := .AWAIT_MODEL, event := none, next := .AWAIT_MODEL, handler := "_on_round" },
  { state := .AWAIT_MODEL, event := some .ROUND_READY, next := .AWAIT_MODEL, handler := "_on_round_advance" },
  { state := .AWAIT_MODEL, event := some .TOOLS_REQUESTED, next := .EXECUTE_TOOL, handler := "_on_tools_requested" },
  { state := .AWAIT_MODEL, event := some .ANSWER_READY, next := .ANSWER, handler := "_on_answer_ready" },
  { state := .AWAIT_MODEL, event := some .FAULT, next := .RECOVER, handler := "_on_recover" },
  { state := .EXECUTE_TOOL, event := some .TOOLS_DONE, next := .AWAIT_MODEL, handler := "_on_round_advance" },
  { state := .EXECUTE_TOOL, event := some .ANSWER_READY, next := .ANSWER, handler := "_on_answer_ready" },
  { state := .EXECUTE_TOOL, event := some .FAULT, next := .RECOVER, handler := "_on_recover" },
  { state := .RECOVER, event := some .ROUND_READY, next := .AWAIT_MODEL, handler := "_on_round_advance" },
  { state := .RECOVER, event := some .ANSWER_READY, next := .ANSWER, handler := "_on_answer_ready" },
  { state := .RECOVER, event := some .ABORT, next := .DONE, handler := "_on_error_abort" },
  { state := .ANSWER, event := some .ANSWER_VETOED, next := .AWAIT_MODEL, handler := "_on_vetoed" },
  { state := .ANSWER, event := none, next := .DONE, handler := "_on_emit_answer" },
]

def next : State -> Option Event -> Option State
  | .INIT, some .START => some .AWAIT_MODEL
  | .AWAIT_MODEL, none => some .AWAIT_MODEL
  | .AWAIT_MODEL, some .ROUND_READY => some .AWAIT_MODEL
  | .AWAIT_MODEL, some .TOOLS_REQUESTED => some .EXECUTE_TOOL
  | .AWAIT_MODEL, some .ANSWER_READY => some .ANSWER
  | .AWAIT_MODEL, some .FAULT => some .RECOVER
  | .EXECUTE_TOOL, some .TOOLS_DONE => some .AWAIT_MODEL
  | .EXECUTE_TOOL, some .ANSWER_READY => some .ANSWER
  | .EXECUTE_TOOL, some .FAULT => some .RECOVER
  | .RECOVER, some .ROUND_READY => some .AWAIT_MODEL
  | .RECOVER, some .ANSWER_READY => some .ANSWER
  | .RECOVER, some .ABORT => some .DONE
  | .ANSWER, some .ANSWER_VETOED => some .AWAIT_MODEL
  | .ANSWER, none => some .DONE
  | _, _ => none

def states : List State := [.INIT, .AWAIT_MODEL, .EXECUTE_TOOL, .RECOVER, .ANSWER, .DONE]
def events : List Event := [.START, .TOOLS_REQUESTED, .ANSWER_READY, .FAULT, .TOOLS_DONE, .ROUND_READY, .ABORT, .ANSWER_VETOED, .TOOL_DONE, .TOOL_START, .STREAM_TOKEN, .STREAM_REASONING, .ANSWER_THOUGHT, .LOOP_WARNING, .BUDGET_REMINDER, .LLM_CALL, .DRIFT_SIGNAL, .COMPACTION, .MEMORY_REFRESH, .ANSWER_FINALIZED, .NONE]

end Formal.ReActTable
