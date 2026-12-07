package agents

import (
	"errors"
	"fmt"
)

var ErrCancelled = errors.New("cancelled")
var ErrFSM = errors.New("fsm error")

type Handler func(*Context, *Event) []Event

type Observer func(*Event, State, State)

type transitionKey struct {
	state State
	event EventType
}

type StateMachine struct {
	table     []Transition
	byKey     map[transitionKey]Transition
	queue     []Event
	observers []Observer
	state     State
}

func NewStateMachine(table []Transition) (*StateMachine, error) {
	machine := &StateMachine{
		table: append([]Transition(nil), table...),
		byKey: make(map[transitionKey]Transition, len(table)),
		state: StateInit,
	}
	for _, transition := range table {
		key := transitionKey{state: transition.State, event: transition.Event}
		if _, exists := machine.byKey[key]; exists {
			return nil, fmt.Errorf("%w: duplicate transition for state %s event %d", ErrFSM, transition.State, transition.Event)
		}
		machine.byKey[key] = transition
	}
	return machine, nil
}

func (m *StateMachine) State() State {
	return m.state
}

func (m *StateMachine) Subscribe(observer Observer) {
	m.observers = append(m.observers, observer)
}

func (m *StateMachine) notify(event *Event, from, to State) {
	for _, observer := range m.observers {
		func() {
			defer func() { _ = recover() }()
			observer(event, from, to)
		}()
	}
}

func (m *StateMachine) lookup(eventType EventType) (Transition, bool) {
	if transition, ok := m.byKey[transitionKey{state: m.state, event: eventType}]; ok {
		return transition, true
	}
	transition, ok := m.byKey[transitionKey{state: m.state, event: EventNone}]
	return transition, ok
}

func (m *StateMachine) RunLoop(initial Event, ctx *Context, handlers map[string]Handler) (*string, []AgentStep, error) {
	for _, transition := range m.table {
		if _, ok := handlers[transition.Handler]; !ok {
			return nil, nil, fmt.Errorf("%w: missing handler %s", ErrFSM, transition.Handler)
		}
	}

	m.state = StateInit
	m.queue = m.queue[:0]
	initial.Seq = ctx.NextSeq()
	m.queue = append(m.queue, initial)

	for {
		if err := raiseIfCancelled(ctx); err != nil {
			return nil, nil, err
		}

		var event Event
		if len(m.queue) > 0 {
			event = m.queue[0]
			m.queue = m.queue[1:]
		} else {
			advanced, err := m.tryAutoAdvance(ctx, handlers)
			if err != nil {
				return nil, nil, err
			}
			if !advanced {
				break
			}
			continue
		}

		transition, ok := m.lookup(event.Type)
		if !ok {
			return nil, nil, fmt.Errorf("%w: no transition for state %s event %d", ErrFSM, m.state, event.Type)
		}

		if err := m.fire(transition, &event, ctx, handlers); err != nil {
			return nil, nil, err
		}

		if transition.Next == StateDone {
			return ctx.LastAnswer, ctx.Steps, nil
		}
	}

	if m.state != StateDone {
		if ctx.LastAnswer == nil || *ctx.LastAnswer == "" {
			answer := fmt.Sprintf("[Agent exited in state %s]", m.state)
			ctx.LastAnswer = &answer
		}
	}

	return ctx.LastAnswer, ctx.Steps, nil
}

func (m *StateMachine) tryAutoAdvance(ctx *Context, handlers map[string]Handler) (bool, error) {
	if err := raiseIfCancelled(ctx); err != nil {
		return false, err
	}
	transition, ok := m.byKey[transitionKey{state: m.state, event: EventNone}]
	if !ok {
		return false, nil
	}
	if err := m.fire(transition, nil, ctx, handlers); err != nil {
		return false, err
	}
	return true, nil
}

func (m *StateMachine) fire(transition Transition, event *Event, ctx *Context, handlers map[string]Handler) error {
	from := m.state
	m.state = transition.Next
	m.notify(event, from, transition.Next)

	handler, ok := handlers[transition.Handler]
	if !ok || handler == nil {
		return nil
	}
	if err := raiseIfCancelled(ctx); err != nil {
		return err
	}
	newEvents := handler(ctx, event)
	if err := raiseIfCancelled(ctx); err != nil {
		return err
	}
	for i := range newEvents {
		newEvents[i].StepID = ctx.Run.CurrentStep
		newEvents[i].Seq = ctx.NextSeq()
		m.queue = append(m.queue, newEvents[i])
	}
	return nil
}

func raiseIfCancelled(ctx *Context) error {
	if ctx.Run.CancelChecker != nil && ctx.Run.CancelChecker() {
		return ErrCancelled
	}
	return nil
}
