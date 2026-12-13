package store

import (
	"encoding/json"
	"strings"
	"time"
)

const (
	journalBatchSize = 64
	journalByteLimit = 64 << 10
	journalInterval  = 40 * time.Millisecond
)

type queuedEvent struct {
	seq     int
	kind    string
	step    int
	ts      float64
	payload string
}

type RunJournal struct {
	db               *MemoryStore
	sessionID, runID string
	queue            chan queuedEvent
	done             chan struct{}
	err              error
	marshalErr       error
	batches          int
}

func (s *MemoryStore) NewRunJournal(sessionID, runID string) *RunJournal {
	j := &RunJournal{db: s, sessionID: sessionID, runID: runID, queue: make(chan queuedEvent, 2*journalBatchSize), done: make(chan struct{})}
	go j.write()
	return j
}

func (j *RunJournal) Append(seq int, kind string, step int, payload map[string]any) {
	raw, err := json.Marshal(payload)
	if err != nil {
		if j.marshalErr == nil {
			j.marshalErr = err
		}
		return
	}
	j.queue <- queuedEvent{seq: seq, step: step, kind: kind, ts: float64(time.Now().UnixNano()) / 1e9, payload: string(raw)}
}

func (j *RunJournal) Close() error {
	close(j.queue)
	<-j.done
	if j.err != nil {
		return j.err
	}
	return j.marshalErr
}

func (j *RunJournal) write() {
	defer close(j.done)
	timer := time.NewTimer(journalInterval)
	defer timer.Stop()
	timer.Stop()
	var deadline <-chan time.Time
	batch := make([]queuedEvent, 0, journalBatchSize)
	bytes := 0
	flush := func() {
		if len(batch) == 0 {
			return
		}
		timer.Stop()
		deadline = nil
		if err := j.insert(batch); err != nil && j.err == nil {
			j.err = err
		}
		j.batches++
		clear(batch)
		batch = batch[:0]
		bytes = 0
	}
	for {
		select {
		case item, ok := <-j.queue:
			if !ok {
				flush()
				return
			}
			if len(batch) == 0 {
				timer.Reset(journalInterval)
				deadline = timer.C
			}
			batch = append(batch, item)
			bytes += len(item.payload)
			if len(batch) >= journalBatchSize || bytes >= journalByteLimit || (item.kind != "token" && item.kind != "reasoning") {
				flush()
			}
		case <-deadline:
			flush()
		}
	}
}

func (j *RunJournal) insert(batch []queuedEvent) error {
	args := make([]any, 0, len(batch)*7)
	for _, item := range batch {
		args = append(args, j.sessionID, j.runID, item.seq, item.ts, item.kind, item.step, item.payload)
	}
	values := strings.TrimSuffix(strings.Repeat("(?,?,?,?,?,?,?),", len(batch)), ",")
	_, err := j.db.DB.Exec("INSERT INTO session_events(session_id,run_id,seq,ts,event_type,step_id,payload) VALUES "+values, args...)
	return err
}
