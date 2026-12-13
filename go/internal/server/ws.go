package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"agentnexus/internal/app"
)

func newRunID() string {
	var raw [12]byte
	rand.Read(raw[:])
	return "run_" + hex.EncodeToString(raw[:])
}

func (s *Server) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("sid")
	if s.AuthToken != "" {
		provided := r.URL.Query().Get("api_key")
		if provided != s.AuthToken {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
	}
	session, ok := s.Runtime.GetSession(sessionID)
	if !ok {
		if restored, err := s.Runtime.RestoreSession(sessionID, ""); err == nil {
			session = restored
		} else {
			http.Error(w, "session not found", http.StatusNotFound)
			return
		}
	}
	run := r.URL.Query().Get("resumeRunId")
	completion := session.ActiveCompletion(run)
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	writer := &sync.Mutex{}
	s.wsMu.Lock()
	s.wsConns[conn] = writer
	s.wsMu.Unlock()
	defer func() {
		s.wsMu.Lock()
		delete(s.wsConns, conn)
		s.wsMu.Unlock()
		conn.Close()
	}()

	send := func(payload map[string]any) bool {
		writer.Lock()
		defer writer.Unlock()
		if ctx.Err() != nil {
			return false
		}
		if err := conn.SetWriteDeadline(time.Now().Add(5 * time.Second)); err == nil && conn.WriteJSON(payload) == nil {
			return true
		}
		cancel()
		conn.Close()
		return false
	}

	cursor := int64(intQuery(r, "resumeEventsFrom", 0))
	if run != "" && r.URL.Query().Has("resumeEventsFrom") {
		cursor, ok = s.replayRun(sessionID, run, cursor, send)
		if !ok {
			return
		}
		if completion != nil {
			go func() {
				recovery := completion.Wait(ctx)
				if recovery == nil || ctx.Err() != nil {
					return
				}
				if _, ok := s.replayRun(sessionID, run, cursor, send); ok {
					send(map[string]any{"type": "done", "run_id": run, "session_id": sessionID, "recovery": recovery})
				}
			}()
		}
	} else if cursor > 0 {
		events, err := s.Runtime.MemoryDB().ListEvents(sessionID, cursor, 2000)
		if err != nil {
			return
		}
		for _, event := range events {
			if !send(app.ReplayFrame(sessionID, event)) {
				return
			}
		}
	}
	updates, unsubscribe := session.SubscribeSubagents()
	defer unsubscribe()
	for _, record := range s.Runtime.Subagents(sessionID) {
		id, _ := record["id"].(string)
		if state := s.Runtime.SubagentCollaborationState(sessionID, id); state != nil && !send(state) {
			return
		}
	}
	go func() {
		for update := range updates {
			if !send(update) {
				return
			}
		}
	}()

	var lastSubmission string
	for {
		var message map[string]any
		if err := conn.ReadJSON(&message); err != nil {
			return
		}
		messageType, _ := message["type"].(string)
		switch messageType {
		case "ping":
			send(map[string]any{"type": "pong"})
		case "cancel":
			runID, _ := message["run_id"].(string)
			key, _ := message["client_message_id"].(string)
			if runID == "" && key == "" {
				key = lastSubmission
			}
			id, matched := session.CancelMatchingRun(runID, key)
			status := "not_running"
			if matched {
				status = "cancelled"
			}
			send(map[string]any{"type": "cancelled", "status": status, "run_id": id, "client_message_id": key, "matched": matched})
		case "confirm":
			confirmationID, _ := message["confirmation_id"].(string)
			runID, _ := message["run_id"].(string)
			approved, _ := message["approved"].(bool)
			if !s.Runtime.ResolveConfirmation(confirmationID, runID, approved) {
				send(map[string]any{
					"type": "confirm_result", "confirmation_id": confirmationID,
					"run_id": runID, "status": "rejected",
					"message": "确认请求已处理或已过期，请查询任务状态",
				})
			}
		case "send_message":
			content, _ := message["content"].(string)
			clientMessageID, _ := message["client_message_id"].(string)
			attachments := []map[string]any{}
			if raw, ok := message["attachments"].([]any); ok {
				for _, item := range raw {
					if mapping, ok := item.(map[string]any); ok {
						attachments = append(attachments, mapping)
					}
				}
			}
			if clientMessageID == "" {
				clientMessageID = newRunID()
			}
			lastSubmission = clientMessageID
			admitted := make(chan struct{})
			signal := sync.OnceFunc(func() { close(admitted) })
			go func() {
				defer signal()
				emit := func(kind string, payload map[string]any) {
					out := map[string]any{"type": kind, "session_id": sessionID}
					for key, value := range payload {
						if key != "type" {
							out[key] = value
						}
					}
					send(out)
					if kind == "message_ack" {
						signal()
					}
				}
				result := session.RunTurn(ctx, content, clientMessageID, "", attachments, emit)
				if result.Code != "" {
					action := "retry"
					if result.Code == "busy" {
						action = "cancel_or_wait"
					} else if result.Code == "submission_conflict" {
						action = "new_submission_id"
					}
					send(map[string]any{"type": "submission_rejected", "client_message_id": clientMessageID, "code": result.Code, "message": result.Error, "action": action})
				}
			}()
			<-admitted
		}
	}
}

func (s *Server) replayRun(sid, run string, cursor int64, send func(map[string]any) bool) (int64, bool) {
	const pageSize = 256
	for {
		events, err := s.Runtime.MemoryDB().ResumeEvents(sid, run, cursor, pageSize)
		if err != nil {
			return cursor, false
		}
		for _, event := range events {
			if !send(app.ReplayFrame(sid, event)) {
				return cursor, false
			}
			cursor = event.Seq
		}
		if len(events) < pageSize {
			return cursor, true
		}
	}
}

func decodeWSMessage(data []byte) (map[string]any, error) {
	var message map[string]any
	err := json.Unmarshal(data, &message)
	return message, err
}
