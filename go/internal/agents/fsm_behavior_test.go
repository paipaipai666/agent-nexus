package agents

import (
	"errors"
	"testing"
)

func TestStateMachineInitialStateAndEmptyTable(t *testing.T) {
	machine, err := NewStateMachine(nil)
	if err != nil {
		t.Fatalf("new empty machine: %v", err)
	}
	if machine.State() != StateInit {
		t.Fatalf("initial state = %v, want INIT", machine.State())
	}
}

func TestStateMachineHandlerReceivesContextAndEvent(t *testing.T) {
	machine, err := NewStateMachine([]Transition{
		{State: StateInit, Event: EventStart, Next: StateAwaitModel, Handler: "handler"},
	})
	if err != nil {
		t.Fatalf("new machine: %v", err)
	}
	ctx := NewContext()
	var gotCtx *Context
	var gotEvent *Event
	handlers := map[string]Handler{
		"handler": func(c *Context, e *Event) []Event {
			gotCtx = c
			gotEvent = e
			return nil
		},
	}
	if _, _, err := machine.RunLoop(Event{Type: EventStart}, ctx, handlers); err != nil {
		t.Fatalf("run loop: %v", err)
	}
	if gotCtx != ctx {
		t.Fatalf("handler context = %p, want %p", gotCtx, ctx)
	}
	if gotEvent == nil || gotEvent.Type != EventStart {
		t.Fatalf("handler event = %+v, want START", gotEvent)
	}
	if machine.State() != StateAwaitModel {
		t.Fatalf("state = %v, want AWAIT_MODEL", machine.State())
	}
}

func TestStateMachineUnknownEventIsAnError(t *testing.T) {
	called := false
	machine, err := NewStateMachine([]Transition{
		{State: StateInit, Event: EventStart, Next: StateDone, Handler: "handler"},
	})
	if err != nil {
		t.Fatalf("new machine: %v", err)
	}
	_, _, err = machine.RunLoop(Event{Type: EventToolsRequested}, NewContext(), map[string]Handler{
		"handler": func(*Context, *Event) []Event {
			called = true
			return nil
		},
	})
	if !errors.Is(err, ErrFSM) {
		t.Fatalf("expected FSM error, got %v", err)
	}
	if called {
		t.Fatalf("handler must not run for an unknown event")
	}
	if machine.State() != StateInit {
		t.Fatalf("state = %v, want INIT", machine.State())
	}
}

func TestStateMachineUnconditionalTransitionFiresForAnyEvent(t *testing.T) {
	called := false
	machine, err := NewStateMachine([]Transition{
		{State: StateInit, Event: EventNone, Next: StateAwaitModel, Handler: "catch_all"},
	})
	if err != nil {
		t.Fatalf("new machine: %v", err)
	}
	if _, _, err := machine.RunLoop(Event{Type: EventToolsRequested}, NewContext(), map[string]Handler{
		"catch_all": func(*Context, *Event) []Event {
			called = true
			return nil
		},
	}); err != nil {
		t.Fatalf("run loop: %v", err)
	}
	if !called {
		t.Fatalf("unconditional handler was not called")
	}
	if machine.State() != StateAwaitModel {
		t.Fatalf("state = %v, want AWAIT_MODEL", machine.State())
	}
}

func TestStateMachineHandlerReturnedEventsAreFIFO(t *testing.T) {
	calls := []string{}
	table := []Transition{
		{State: StateInit, Event: EventStart, Next: StateAwaitModel, Handler: "first"},
		{State: StateAwaitModel, Event: EventRoundReady, Next: StateAwaitModel, Handler: "second"},
		{State: StateAwaitModel, Event: EventAnswerReady, Next: StateAnswer, Handler: "final"},
		{State: StateAnswer, Event: EventNone, Next: StateDone, Handler: "nop"},
	}
	machine, err := NewStateMachine(table)
	if err != nil {
		t.Fatalf("new machine: %v", err)
	}
	handlers := map[string]Handler{
		"first": func(*Context, *Event) []Event {
			calls = append(calls, "first")
			return []Event{{Type: EventRoundReady}, {Type: EventRoundReady}}
		},
		"second": func(*Context, *Event) []Event {
			calls = append(calls, "second")
			return []Event{{Type: EventAnswerReady}}
		},
		"final": func(ctx *Context, _ *Event) []Event {
			calls = append(calls, "final")
			answer := "done"
			ctx.LastAnswer = &answer
			return nil
		},
		"nop": func(*Context, *Event) []Event {
			calls = append(calls, "nop")
			return nil
		},
	}
	answer, _, err := machine.RunLoop(Event{Type: EventStart}, NewContext(), handlers)
	if err != nil {
		t.Fatalf("run loop: %v", err)
	}
	want := []string{"first", "second", "second", "final"}
	if len(calls) < len(want) {
		t.Fatalf("calls = %v, want prefix %v", calls, want)
	}
	for index, name := range want {
		if calls[index] != name {
			t.Fatalf("calls = %v, want prefix %v", calls, want)
		}
	}
	if answer == nil || *answer != "done" {
		t.Fatalf("answer = %v, want done", answer)
	}
}

func TestStateMachineReturnsContextAnswerAndSteps(t *testing.T) {
	machine, err := NewStateMachine([]Transition{
		{State: StateInit, Event: EventStart, Next: StateAwaitModel, Handler: "handler"},
	})
	if err != nil {
		t.Fatalf("new machine: %v", err)
	}
	ctx := NewContext()
	answer := "final result"
	ctx.LastAnswer = &answer
	ctx.Steps = []AgentStep{{StepID: 1}, {StepID: 2}}
	gotAnswer, gotSteps, err := machine.RunLoop(Event{Type: EventStart}, ctx, map[string]Handler{
		"handler": func(*Context, *Event) []Event { return nil },
	})
	if err != nil {
		t.Fatalf("run loop: %v", err)
	}
	if gotAnswer == nil || *gotAnswer != answer {
		t.Fatalf("answer = %v, want %q", gotAnswer, answer)
	}
	if len(gotSteps) != 2 {
		t.Fatalf("steps = %+v, want 2", gotSteps)
	}
}

func TestStateMachineNilHandlerEventsDoNotCrash(t *testing.T) {
	machine, err := NewStateMachine([]Transition{
		{State: StateInit, Event: EventStart, Next: StateAwaitModel, Handler: "nop"},
	})
	if err != nil {
		t.Fatalf("new machine: %v", err)
	}
	answer, _, err := machine.RunLoop(Event{Type: EventStart}, NewContext(), map[string]Handler{
		"nop": func(*Context, *Event) []Event { return nil },
	})
	if err != nil {
		t.Fatalf("run loop: %v", err)
	}
	if machine.State() != StateAwaitModel {
		t.Fatalf("state = %v, want AWAIT_MODEL", machine.State())
	}
	if answer == nil || *answer == "" {
		t.Fatalf("expected an exit-state answer, got %v", answer)
	}
}

func TestStateMachineEventStepIDFollowsCurrentStep(t *testing.T) {
	machine, err := NewStateMachine([]Transition{
		{State: StateInit, Event: EventStart, Next: StateAwaitModel, Handler: "await"},
		{State: StateAwaitModel, Event: EventRoundReady, Next: StateAnswer, Handler: "answer"},
	})
	if err != nil {
		t.Fatalf("new machine: %v", err)
	}
	gotStep := -1
	handlers := map[string]Handler{
		"await": func(ctx *Context, _ *Event) []Event {
			ctx.Run.CurrentStep = 42
			return []Event{{Type: EventRoundReady}}
		},
		"answer": func(ctx *Context, event *Event) []Event {
			gotStep = event.StepID
			answer := "ok"
			ctx.LastAnswer = &answer
			return nil
		},
	}
	if _, _, err := machine.RunLoop(Event{Type: EventStart}, NewContext(), handlers); err != nil {
		t.Fatalf("run loop: %v", err)
	}
	if gotStep != 42 {
		t.Fatalf("queued event step_id = %d, want 42", gotStep)
	}
}

func TestStateMachineObserversReceiveTransitions(t *testing.T) {
	type observed struct {
		event    EventType
		from, to State
	}
	var first, second []observed
	machine, err := NewStateMachine([]Transition{
		{State: StateInit, Event: EventStart, Next: StateAwaitModel, Handler: "h1"},
		{State: StateAwaitModel, Event: EventRoundReady, Next: StateDone, Handler: "h2"},
	})
	if err != nil {
		t.Fatalf("new machine: %v", err)
	}
	machine.Subscribe(func(event *Event, from, to State) {
		first = append(first, observed{event.Type, from, to})
	})
	machine.Subscribe(func(event *Event, from, to State) {
		second = append(second, observed{event.Type, from, to})
	})
	handlers := map[string]Handler{
		"h1": func(*Context, *Event) []Event { return []Event{{Type: EventRoundReady}} },
		"h2": func(*Context, *Event) []Event { return nil },
	}
	if _, _, err := machine.RunLoop(Event{Type: EventStart}, NewContext(), handlers); err != nil {
		t.Fatalf("run loop: %v", err)
	}
	want := []observed{
		{EventStart, StateInit, StateAwaitModel},
		{EventRoundReady, StateAwaitModel, StateDone},
	}
	for name, got := range map[string][]observed{"first": first, "second": second} {
		if len(got) != len(want) {
			t.Fatalf("%s observer = %+v, want %+v", name, got, want)
		}
		for index := range want {
			if got[index] != want[index] {
				t.Fatalf("%s observer = %+v, want %+v", name, got, want)
			}
		}
	}
}

func TestStateMachineObserverPanicIsIsolated(t *testing.T) {
	machine, err := NewStateMachine([]Transition{{State: StateInit, Event: EventStart, Next: StateDone, Handler: "done"}})
	if err != nil {
		t.Fatalf("machine: %v", err)
	}
	machine.Subscribe(func(*Event, State, State) { panic("observer") })
	handled := false
	ctx := NewContext()
	answer, _, err := machine.RunLoop(Event{Type: EventStart}, ctx, map[string]Handler{
		"done": func(ctx *Context, _ *Event) []Event {
			handled = true
			value := "ok"
			ctx.LastAnswer = &value
			return nil
		},
	})
	if err != nil || !handled || answer == nil || *answer != "ok" {
		t.Fatalf("handled=%v answer=%v err=%v", handled, answer, err)
	}
}

func TestStateMachineDoneTransitionRunsHandler(t *testing.T) {
	machine, err := NewStateMachine([]Transition{{State: StateInit, Event: EventStart, Next: StateDone, Handler: "done"}})
	if err != nil {
		t.Fatalf("machine: %v", err)
	}
	handled := false
	ctx := NewContext()
	_, _, err = machine.RunLoop(Event{Type: EventStart}, ctx, map[string]Handler{
		"done": func(ctx *Context, _ *Event) []Event {
			handled = true
			value := "done"
			ctx.LastAnswer = &value
			return []Event{{Type: EventRoundReady}}
		},
	})
	if err != nil || !handled {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
}

func TestStateMachineEventSeqStrictlyIncreasing(t *testing.T) {
	machine, err := NewStateMachine([]Transition{
		{State: StateInit, Event: EventStart, Next: StateAwaitModel, Handler: "h1"},
		{State: StateAwaitModel, Event: EventRoundReady, Next: StateDone, Handler: "h2"},
	})
	if err != nil {
		t.Fatalf("new machine: %v", err)
	}
	seqs := []int{}
	machine.Subscribe(func(event *Event, _, _ State) {
		seqs = append(seqs, event.Seq)
	})
	handlers := map[string]Handler{
		"h1": func(*Context, *Event) []Event { return []Event{{Type: EventRoundReady}} },
		"h2": func(*Context, *Event) []Event { return nil },
	}
	if _, _, err := machine.RunLoop(Event{Type: EventStart}, NewContext(), handlers); err != nil {
		t.Fatalf("run loop: %v", err)
	}
	if len(seqs) != 2 {
		t.Fatalf("observed seqs = %v, want 2 transitions", seqs)
	}
	if seqs[0] >= seqs[1] {
		t.Fatalf("seqs not strictly increasing: %v", seqs)
	}
}

func TestTransferTableStatesAndReachability(t *testing.T) {
	wantStates := []string{"INIT", "AWAIT_MODEL", "EXECUTE_TOOL", "RECOVER", "ANSWER", "DONE"}
	gotStates := []string{
		StateInit.String(),
		StateAwaitModel.String(),
		StateExecuteTool.String(),
		StateRecover.String(),
		StateAnswer.String(),
		StateDone.String(),
	}
	for index := range wantStates {
		if gotStates[index] != wantStates[index] {
			t.Fatalf("state %d = %q, want %q", index, gotStates[index], wantStates[index])
		}
	}

	states := map[State]struct{}{StateInit: {}}
	outgoing := map[State]bool{}
	adjacency := map[State]map[State]struct{}{}
	for _, transition := range TransferTable {
		states[transition.State] = struct{}{}
		states[transition.Next] = struct{}{}
		outgoing[transition.State] = true
		if transition.State == StateDone {
			t.Fatalf("DONE must have no outgoing transition: %+v", transition)
		}
		if adjacency[transition.State] == nil {
			adjacency[transition.State] = map[State]struct{}{}
		}
		adjacency[transition.State][transition.Next] = struct{}{}
	}
	for state := range states {
		if state != StateDone && !outgoing[state] {
			t.Fatalf("state %v has no outgoing transition", state)
		}
	}

	seen := map[State]struct{}{StateInit: {}}
	queue := []State{StateInit}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		for next := range adjacency[current] {
			if _, ok := seen[next]; ok {
				continue
			}
			seen[next] = struct{}{}
			queue = append(queue, next)
		}
	}
	for state := range states {
		if _, ok := seen[state]; !ok {
			t.Fatalf("unreachable state %v", state)
		}
	}
}

func TestTransferTableFatalFaultReachesDone(t *testing.T) {
	handlers := map[string]Handler{}
	for _, transition := range TransferTable {
		handlers[transition.Handler] = func(*Context, *Event) []Event { return nil }
	}
	handlers["_on_round"] = func(*Context, *Event) []Event {
		return []Event{{Type: EventFault, Payload: map[string]any{"fatal": true, "detail": "boom"}}}
	}
	handlers["_on_recover"] = func(*Context, *Event) []Event {
		return []Event{{Type: EventAbort}}
	}
	aborted := false
	handlers["_on_error_abort"] = func(*Context, *Event) []Event {
		aborted = true
		return nil
	}
	machine, err := NewStateMachine(TransferTable)
	if err != nil {
		t.Fatalf("new machine: %v", err)
	}
	if _, _, err := machine.RunLoop(Event{Type: EventStart}, NewContext(), handlers); err != nil {
		t.Fatalf("run loop: %v", err)
	}
	if machine.State() != StateDone {
		t.Fatalf("state = %v, want DONE", machine.State())
	}
	if !aborted {
		t.Fatalf("abort handler was not called")
	}
}

func TestObserverPanicDoesNotAbortRunLoop(t *testing.T) {
	table := []Transition{{State: StateInit, Event: EventStart, Next: StateDone, Handler: "done"}}
	machine, err := NewStateMachine(table)
	if err != nil {
		t.Fatalf("machine: %v", err)
	}
	machine.Subscribe(func(*Event, State, State) { panic("observer exploded") })
	ctx := NewContext()
	answer, _, err := machine.RunLoop(Event{Type: EventStart}, ctx, map[string]Handler{
		"done": func(ctx *Context, _ *Event) []Event {
			value := "ok"
			ctx.LastAnswer = &value
			return nil
		},
	})
	if err != nil || answer == nil || *answer != "ok" {
		t.Fatalf("answer=%v err=%v", answer, err)
	}
}
