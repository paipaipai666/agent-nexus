package agents

var TransferTable = []Transition{
	{State: StateInit, Event: EventStart, Next: StateAwaitModel, Handler: "_on_init", HasEvent: true},
	{State: StateAwaitModel, Event: EventNone, Next: StateAwaitModel, Handler: "_on_round", HasEvent: false},
	{State: StateAwaitModel, Event: EventRoundReady, Next: StateAwaitModel, Handler: "_on_round_advance", HasEvent: true},
	{State: StateAwaitModel, Event: EventToolsRequested, Next: StateExecuteTool, Handler: "_on_tools_requested", HasEvent: true},
	{State: StateAwaitModel, Event: EventAnswerReady, Next: StateAnswer, Handler: "_on_answer_ready", HasEvent: true},
	{State: StateAwaitModel, Event: EventFault, Next: StateRecover, Handler: "_on_recover", HasEvent: true},
	{State: StateExecuteTool, Event: EventToolsDone, Next: StateAwaitModel, Handler: "_on_round_advance", HasEvent: true},
	{State: StateExecuteTool, Event: EventAnswerReady, Next: StateAnswer, Handler: "_on_answer_ready", HasEvent: true},
	{State: StateExecuteTool, Event: EventFault, Next: StateRecover, Handler: "_on_recover", HasEvent: true},
	{State: StateRecover, Event: EventRoundReady, Next: StateAwaitModel, Handler: "_on_round_advance", HasEvent: true},
	{State: StateRecover, Event: EventAnswerReady, Next: StateAnswer, Handler: "_on_answer_ready", HasEvent: true},
	{State: StateRecover, Event: EventAbort, Next: StateDone, Handler: "_on_error_abort", HasEvent: true},
	{State: StateAnswer, Event: EventAnswerVetoed, Next: StateAwaitModel, Handler: "_on_vetoed", HasEvent: true},
	{State: StateAnswer, Event: EventNone, Next: StateDone, Handler: "_on_emit_answer", HasEvent: false},
}
