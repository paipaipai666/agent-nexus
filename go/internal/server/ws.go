package server

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"sync"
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
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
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
		return conn.WriteJSON(payload) == nil
	}

	if resume := intQuery(r, "resumeEventsFrom", 0); resume > 0 {
		runID := r.URL.Query().Get("resumeRunId")
		events, _ := s.Runtime.MemoryDB().ListEvents(sessionID, int64(resume), 2000)
		for _, event := range events {
			if runID != "" && event.RunID != runID {
				continue
			}
			payload := map[string]any{
				"type": event.EventType, "run_id": event.RunID, "session_id": sessionID,
				"seq": event.Seq, "ts": event.TS,
			}
			for key, value := range event.Payload {
				payload[key] = value
			}
			if !send(payload) {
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

	for {
		var message map[string]any
		if err := conn.ReadJSON(&message); err != nil {
			if session != nil {
				session.CancelRun()
			}
			return
		}
		messageType, _ := message["type"].(string)
		switch messageType {
		case "ping":
			send(map[string]any{"type": "pong"})
		case "cancel":
			runID, _ := message["run_id"].(string)
			if runID != "" {
				s.Runtime.CancelRun(runID)
			} else {
				session.CancelRun()
			}
			send(map[string]any{"type": "cancelled", "status": "cancelled", "run_id": runID})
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
			if session.IsRunning() {
				send(map[string]any{
					"type": "submission_rejected", "client_message_id": clientMessageID,
					"code": "busy", "message": "此会话仍在执行任务，请先停止任务或等待完成",
					"action": "cancel_or_wait",
				})
				continue
			}
			claimedRunID, _, claimErr := session.ClaimSubmission(clientMessageID, content, attachments)
			if claimErr != nil {
				send(map[string]any{
					"type": "submission_rejected", "client_message_id": clientMessageID,
					"code": "submission_conflict", "message": "该提交 ID 已用于不同内容，请生成新的提交 ID",
					"action": "new_submission_id",
				})
				continue
			}
			runID := claimedRunID
			if runID == "" {
				runID = newRunID()
			}
			send(map[string]any{
				"type": "message_ack", "client_message_id": clientMessageID,
				"run_id": runID, "seq": 0,
			})
			seq := 0
			emit := func(eventType string, payload map[string]any) {
				if eventType == "run_started" {
					if !send(map[string]any{
						"type": "run_started", "run_id": runID, "client_message_id": clientMessageID, "seq": 0,
					}) {
						return
					}
					return
				}
				seq++
				out := map[string]any{
					"type": eventType, "run_id": runID, "session_id": sessionID, "seq": seq,
				}
				for key, value := range payload {
					if key == "type" {
						continue
					}
					out[key] = value
				}
				send(out)
			}
			go session.RunTurn(r.Context(), content, clientMessageID, runID, attachments, emit)
		}
	}
}

func decodeWSMessage(data []byte) (map[string]any, error) {
	var message map[string]any
	err := json.Unmarshal(data, &message)
	return message, err
}
