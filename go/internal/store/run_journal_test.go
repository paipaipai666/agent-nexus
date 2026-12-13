package store

import (
	"testing"
	"time"
)

func TestBatchedTimelineFlushesWithoutAnotherEvent(t *testing.T) {
	db, _ := openPortMemory(t)
	j := db.NewRunJournal("s", "r")
	j.Append(1, "reasoning", 4, map[string]any{"content": "first"})
	until := time.Now().Add(2 * time.Second)
	for {
		rows, err := db.ResumeEvents("s", "r", 0, 2)
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) == 1 && rows[0].StepID == 4 {
			break
		}
		if time.Now().After(until) {
			t.Fatal("pending event was not flushed")
		}
		time.Sleep(5 * time.Millisecond)
	}
	for i := 2; i <= 130; i++ {
		j.Append(i, "token", 4, map[string]any{"content": "x"})
	}
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}
	if j.batches < 4 || j.batches > 6 {
		t.Fatalf("batch count %d", j.batches)
	}
	rows, err := db.ResumeEvents("s", "r", 0, 200)
	if err != nil || len(rows) != 130 {
		t.Fatalf("count %d err %v", len(rows), err)
	}
}
