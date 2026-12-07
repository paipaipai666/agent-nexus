package agents

import (
	"errors"
	"testing"
)

func TestStateMachineRejectsDuplicateTransition(t *testing.T) {
	_, err := NewStateMachine([]Transition{
		{State: StateInit, Event: EventStart, Next: StateDone, Handler: "a"},
		{State: StateInit, Event: EventStart, Next: StateDone, Handler: "b"},
	})
	if !errors.Is(err, ErrFSM) {
		t.Fatalf("expected duplicate error, got %v", err)
	}
}

func TestStateMachineRejectsMissingHandler(t *testing.T) {
	machine, err := NewStateMachine([]Transition{
		{State: StateInit, Event: EventStart, Next: StateDone, Handler: "missing"},
	})
	if err != nil {
		t.Fatalf("new machine: %v", err)
	}
	_, _, err = machine.RunLoop(Event{Type: EventStart}, NewContext(), map[string]Handler{})
	if !errors.Is(err, ErrFSM) {
		t.Fatalf("expected missing handler error, got %v", err)
	}
}

func TestStateMachineAutoAdvanceAndTerminal(t *testing.T) {
	ctx := NewContext()
	machine, err := NewStateMachine([]Transition{
		{State: StateInit, Event: EventStart, Next: StateAwaitModel, Handler: "init"},
		{State: StateAwaitModel, Event: EventNone, Next: StateAnswer, Handler: "round"},
		{State: StateAnswer, Event: EventNone, Next: StateDone, Handler: "answer"},
	})
	if err != nil {
		t.Fatalf("new machine: %v", err)
	}
	handlers := map[string]Handler{
		"init": func(*Context, *Event) []Event { return nil },
		"round": func(ctx *Context, _ *Event) []Event {
			ctx.Run.CurrentStep++
			return []Event{{Type: EventNone}}
		},
		"answer": func(ctx *Context, _ *Event) []Event {
			answer := "done"
			ctx.LastAnswer = &answer
			return nil
		},
	}
	answer, _, err := machine.RunLoop(Event{Type: EventStart}, ctx, handlers)
	if err != nil {
		t.Fatalf("run loop: %v", err)
	}
	if answer == nil || *answer != "done" {
		t.Fatalf("unexpected answer %v", answer)
	}
	if machine.State() != StateDone {
		t.Fatalf("unexpected state %v", machine.State())
	}
}

func TestStateMachineCancellation(t *testing.T) {
	ctx := NewContext()
	ctx.Run.CancelChecker = func() bool { return true }
	machine, err := NewStateMachine([]Transition{
		{State: StateInit, Event: EventStart, Next: StateAwaitModel, Handler: "init"},
	})
	if err != nil {
		t.Fatalf("new machine: %v", err)
	}
	_, _, err = machine.RunLoop(Event{Type: EventStart}, ctx, map[string]Handler{
		"init": func(*Context, *Event) []Event { return nil },
	})
	if !errors.Is(err, ErrCancelled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
}

func TestStateMachineFiresHandlerInLandingState(t *testing.T) {
	ctx := NewContext()
	machine, err := NewStateMachine([]Transition{
		{State: StateInit, Event: EventStart, Next: StateAwaitModel, Handler: "init"},
		{State: StateAwaitModel, Event: EventNone, Next: StateDone, Handler: "round"},
	})
	if err != nil {
		t.Fatalf("new machine: %v", err)
	}
	handlers := map[string]Handler{
		"init": func(*Context, *Event) []Event { return nil },
		"round": func(*Context, *Event) []Event {
			if machine.State() != StateAnswer {
				t.Fatalf("handler ran in %v", machine.State())
			}
			return nil
		},
		"answer": func(*Context, *Event) []Event {
			answer := "done"
			ctx.LastAnswer = &answer
			return nil
		},
	}
	machine, err = NewStateMachine([]Transition{
		{State: StateInit, Event: EventStart, Next: StateAwaitModel, Handler: "init"},
		{State: StateAwaitModel, Event: EventNone, Next: StateAnswer, Handler: "round"},
		{State: StateAnswer, Event: EventNone, Next: StateDone, Handler: "answer"},
	})
	if err != nil {
		t.Fatalf("new machine: %v", err)
	}
	if _, _, err := machine.RunLoop(Event{Type: EventStart}, ctx, handlers); err != nil {
		t.Fatalf("run loop: %v", err)
	}
}

func TestTransferTableIsTotal(t *testing.T) {
	seen := map[transitionKey]bool{}
	for _, transition := range TransferTable {
		key := transitionKey{state: transition.State, event: transition.Event}
		if seen[key] {
			t.Fatalf("duplicate transition %v/%v", transition.State, transition.Event)
		}
		seen[key] = true
	}
	expected := []transitionKey{
		{StateInit, EventStart},
		{StateAwaitModel, EventNone},
		{StateAwaitModel, EventRoundReady},
		{StateAwaitModel, EventToolsRequested},
		{StateAwaitModel, EventAnswerReady},
		{StateAwaitModel, EventFault},
		{StateExecuteTool, EventToolsDone},
		{StateExecuteTool, EventAnswerReady},
		{StateExecuteTool, EventFault},
		{StateRecover, EventRoundReady},
		{StateRecover, EventAnswerReady},
		{StateRecover, EventAbort},
		{StateAnswer, EventAnswerVetoed},
		{StateAnswer, EventNone},
	}
	for _, key := range expected {
		if !seen[key] {
			t.Fatalf("missing transition %v/%v", key.state, key.event)
		}
	}
	if len(seen) != len(expected) {
		t.Fatalf("transition count %d, want %d", len(seen), len(expected))
	}
}
