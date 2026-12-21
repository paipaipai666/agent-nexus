package store

import (
	"strings"
	"unicode/utf8"
)

func (s *MemoryStore) TimelineRun(sessionID, agentID, runID string) (string, bool, error) {
	if agentID == "" || agentID == "main" {
		return runID, !strings.HasPrefix(runID, "child_"), nil
	}
	rows, err := s.readEvents(`SELECT id,run_id,seq,ts,event_type,step_id,payload FROM session_events WHERE session_id=? AND run_id GLOB 'child_*' AND event_type='run_started' AND json_extract(payload,'$.agent_id')=? ORDER BY id DESC LIMIT 1`, sessionID, agentID)
	if err != nil || len(rows) == 0 {
		return "", false, err
	}
	return rows[0].RunID, runID == "" || runID == rows[0].RunID, nil
}

func (s *MemoryStore) TimelinePage(sessionID, runID string, after int64, limit int) ([]TimelineEvent, int64, bool, error) {
	query := `SELECT id,run_id,seq,ts,event_type,step_id,payload FROM session_events WHERE session_id=? AND id>? AND event_type!='submission_received'`
	args := []any{sessionID, after}
	if runID != "" {
		query += " AND run_id=?"
		args = append(args, runID)
	} else {
		query += " AND run_id NOT GLOB 'child_*'"
	}
	rows, err := s.readEvents(query+" ORDER BY id LIMIT ?", append(args, limit+1)...)
	if err != nil {
		return nil, after, false, err
	}
	more := len(rows) > limit
	if more {
		rows = rows[:limit]
	}
	events := []TimelineEvent{}
	for _, e := range rows {
		after = e.ID
		switch e.EventType {
		case "token", "reasoning", "stream_token", "stream_reasoning", "message_delta":
			n := len(events)
			if n == 0 || events[n-1].EventType != "token_summary" || events[n-1].RunID != e.RunID || events[n-1].StepID != e.StepID || events[n-1].Payload["first_id"] == nil {
				summary := e
				summary.EventType = "token_summary"
				summary.Payload = map[string]any{"chunks": 0, "content_chars": 0, "reasoning_chars": 0, "first_id": e.ID}
				events = append(events, summary)
			}
			summary := &events[len(events)-1]
			summary.ID = e.ID
			summary.Seq = e.Seq
			summary.TS = e.TS
			field := "content_chars"
			if strings.Contains(e.EventType, "reasoning") {
				field = "reasoning_chars"
			}
			text, _ := e.Payload["content"].(string)
			if text == "" {
				text, _ = e.Payload["text"].(string)
			}
			summary.Payload[field] = summary.Payload[field].(int) + utf8.RuneCountInString(text)
			summary.Payload["chunks"] = summary.Payload["chunks"].(int) + 1
			continue
		case "model_metrics":
			e.EventType = "turn_journal"
		case "run_recovery":
			e.EventType = "run_finished"
			data := map[string]any{}
			for _, key := range []string{"status", "reason", "steps", "input_tokens", "output_tokens", "persisted"} {
				if v, ok := e.Payload[key]; ok {
					data[key] = v
				}
			}
			e.Payload = data
		}
		events = append(events, e)
	}
	return events, after, more, nil
}
