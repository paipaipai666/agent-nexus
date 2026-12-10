package react

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestReActTableMatchesTLA(t *testing.T) {
	const path = "../../../formal/tla/ReActTable.tla"
	specification, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	eventNames := map[EventType]string{
		EventNone:           "NONE",
		EventStart:          "START",
		EventToolsRequested: "TOOLS_REQUESTED",
		EventAnswerReady:    "ANSWER_READY",
		EventFault:          "FAULT",
		EventToolsDone:      "TOOLS_DONE",
		EventRoundReady:     "ROUND_READY",
		EventAbort:          "ABORT",
		EventAnswerVetoed:   "ANSWER_VETOED",
	}
	rows := make([]string, 0, len(TransferTable))
	for _, transition := range TransferTable {
		event, ok := eventNames[transition.Event]
		if !ok {
			t.Fatalf("give Go event %d a TLA+ name", transition.Event)
		}
		rows = append(rows, fmt.Sprintf("  <<%q, %q, %q>>", transition.State.String(), event, transition.Next.String()))
	}

	expected := "---- MODULE ReActTable ----\nTransitionRows == {\n" + strings.Join(rows, ",\n") + "\n}\n====\n"
	if strings.ReplaceAll(string(specification), "\r\n", "\n") != expected {
		t.Fatalf("%s differs from Go's TransferTable. Expected:\n%s", path, expected)
	}
}
