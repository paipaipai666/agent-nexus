package app

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"agentnexus/internal/agent"
	"agentnexus/internal/store"
)

var ErrSubagentNotFound = errors.New("找不到此会话中的子任务")
var ErrSubagentConflict = errors.New("子任务已结束、问题已处理或消息请求已冲突")
var ErrSubagentMessage = errors.New("请填写有效的消息、请求 ID 和子任务标识")

type childQuestion struct {
	answer    chan childReply
	expiresAt time.Time
}

type childReply struct {
	content   string
	messageID int64
}

type SubagentMessageInput struct {
	Content    string `json:"content"`
	RequestID  string `json:"request_id"`
	ChildRunID string `json:"child_run_id"`
	QuestionID int    `json:"question_id"`
}

func timestampSeconds(t time.Time) float64 {
	return float64(t.UnixNano()) / 1e9
}

func (r *Runtime) askParent(subagentID, content string, timeout time.Duration) string {
	r.mu.Lock()
	record := r.subagents[subagentID]
	if record == nil || record["status"] != "running" || r.MemoryStore == nil {
		r.mu.Unlock()
		return "[subagent_ask] 子代理上下文不存在。"
	}
	owner, _ := record["session_id"].(string)
	ctx, _ := record["child_context"].(context.Context)
	row, err := r.MemoryStore.CreateCollaborationMessage(childMessage(record, "question", subagentID, "parent", rand.Text(), content))
	if err != nil || row == nil {
		r.mu.Unlock()
		return "[subagent_ask] 问题未保存。"
	}
	id := int(row["id"].(int64))
	waiter := childQuestion{answer: make(chan childReply, 1), expiresAt: time.Now().Add(timeout)}
	answers := record["answers"].(map[int]childQuestion)
	answers[id] = waiter
	questions, _ := record["questions"].([]map[string]any)
	record["questions"] = append(questions, map[string]any{"question_id": id, "content": content, "status": "pending"})
	record["updated_at"] = timestampSeconds(time.Now())
	r.mu.Unlock()
	r.publishSubagentState(owner, subagentID)

	timer := time.NewTimer(time.Until(waiter.expiresAt))
	defer timer.Stop()
	select {
	case response := <-waiter.answer:
		return r.acceptChildReply(owner, subagentID, response)
	case <-timer.C:
	case <-ctx.Done():
	}
	r.mu.Lock()
	_, waiting := answers[id]
	if waiting {
		delete(answers, id)
		setChildQuestionState(record, id, "timeout", "")
		_ = r.MemoryStore.ExpireCollaborationQuestion(int64(id))
	}
	r.mu.Unlock()
	if !waiting {
		return r.acceptChildReply(owner, subagentID, <-waiter.answer)
	}
	r.publishSubagentState(owner, subagentID)
	return "[subagent_ask] 等待主代理答复结束，未收到答复。"
}

func (r *Runtime) acceptChildReply(sessionID, subagentID string, reply childReply) string {
	_ = r.MemoryStore.ApplyCollaborationMessages([]int64{reply.messageID}, 0)
	r.publishSubagentState(sessionID, subagentID)
	return "[subagent_ask] 主代理答复: " + reply.content
}

func childMessage(record map[string]any, kind, sender, recipient, requestID, content string) map[string]any {
	return map[string]any{
		"session_id": record["session_id"], "run_id": record["run_id"], "subagent_id": record["id"], "child_run_id": record["child_run_id"],
		"kind": kind, "sender": sender, "recipient": recipient, "request_id": requestID, "content": content,
	}
}

func setChildQuestionState(record map[string]any, questionID int, status, answer string) {
	questions, _ := record["questions"].([]map[string]any)
	for _, question := range questions {
		if question["question_id"] == questionID {
			question["status"] = status
			record["updated_at"] = timestampSeconds(time.Now())
			if answer != "" {
				question["answer"] = answer
			}
			return
		}
	}
}

func (r *Runtime) sendSubagentMessageWithQuestion(sessionID, subagentID, content string, questionID int) bool {
	r.mu.RLock()
	record := r.subagents[subagentID]
	owner, _ := record["session_id"].(string)
	childRunID, _ := record["child_run_id"].(string)
	r.mu.RUnlock()
	if sessionID != "" && owner != sessionID {
		return false
	}
	_, err := r.SubmitSubagentMessage(owner, subagentID, SubagentMessageInput{
		Content: content, RequestID: rand.Text(), ChildRunID: childRunID, QuestionID: questionID,
	})
	return err == nil
}

func (r *Runtime) SendSessionSubagentMessage(sessionID, subagentID, content string) bool {
	return sessionID != "" && r.sendSubagentMessageWithQuestion(sessionID, subagentID, content, 0)
}

func (r *Runtime) SubmitSubagentMessage(sessionID, subagentID string, input SubagentMessageInput) (map[string]any, error) {
	input.Content = strings.TrimSpace(input.Content)
	if input.Content == "" || utf8.RuneCountInString(input.Content) > 16000 ||
		strings.TrimSpace(input.RequestID) == "" || len(input.RequestID) > 128 || input.ChildRunID == "" || input.QuestionID < 0 {
		return nil, ErrSubagentMessage
	}
	receipt, err := r.submitSubagentMessage(sessionID, subagentID, input)
	if err == nil {
		r.publishSubagentState(sessionID, subagentID)
	}
	return receipt, err
}

func (r *Runtime) submitSubagentMessage(sessionID, subagentID string, input SubagentMessageInput) (map[string]any, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	record := r.subagents[subagentID]
	if record == nil || sessionID == "" || record["session_id"] != sessionID || r.MemoryStore == nil {
		return nil, ErrSubagentNotFound
	}
	if record["child_run_id"] != input.ChildRunID {
		return nil, ErrSubagentConflict
	}
	runID, _ := record["run_id"].(string)
	existing, err := r.MemoryStore.FindCollaborationRequest(sessionID, runID, "parent", input.RequestID)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		questionID, _ := existing["question_id"].(float64)
		if existing["subagent_id"] != subagentID || existing["child_run_id"] != input.ChildRunID || existing["content"] != input.Content || int(questionID) != input.QuestionID {
			return nil, ErrSubagentConflict
		}
		return existing, nil
	}
	if record["status"] != "running" || record["collaborative"] != true {
		return nil, ErrSubagentConflict
	}
	message := childMessage(record, "instruction", "parent", subagentID, input.RequestID, input.Content)
	answers, _ := record["answers"].(map[int]childQuestion)
	waiter, waiting := answers[input.QuestionID]
	inbox, _ := record["inbox"].(chan agent.InboxMessage)
	if input.QuestionID > 0 {
		if !waiting || !time.Now().Before(waiter.expiresAt) {
			return nil, ErrSubagentConflict
		}
		message["kind"], message["question_id"] = "reply", input.QuestionID
	} else if inbox == nil || len(inbox) >= cap(inbox) {
		return nil, ErrSubagentConflict
	}
	row, err := r.MemoryStore.CreateCollaborationMessage(message)
	if err != nil || row == nil {
		return nil, errors.New("无法保存协作消息")
	}
	id := row["id"].(int64)
	if input.QuestionID > 0 {
		delete(answers, input.QuestionID)
		setChildQuestionState(record, input.QuestionID, "answered", input.Content)
		waiter.answer <- childReply{content: input.Content, messageID: id}
	} else {
		inbox <- agent.InboxMessage{Content: input.Content, Acknowledge: func(step int) {
			_ = r.MemoryStore.ApplyCollaborationMessages([]int64{id}, step)
			r.publishSubagentState(sessionID, subagentID)
		}}
	}
	return store.CollaborationMessagePayload(row), nil
}

func (s *Session) SubscribeSubagents() (<-chan map[string]any, func()) {
	channel := make(chan map[string]any, 64)
	s.mu.Lock()
	if s.subagentListeners == nil {
		s.subagentListeners = make(map[chan map[string]any]struct{})
	}
	s.subagentListeners[channel] = struct{}{}
	s.mu.Unlock()
	return channel, func() {
		s.mu.Lock()
		if _, ok := s.subagentListeners[channel]; ok {
			delete(s.subagentListeners, channel)
			close(channel)
		}
		s.mu.Unlock()
	}
}

func (r *Runtime) SubagentCollaborationState(sessionID, subagentID string) map[string]any {
	r.mu.RLock()
	record := r.subagents[subagentID]
	if record == nil || record["session_id"] != sessionID || r.MemoryStore == nil {
		r.mu.RUnlock()
		return nil
	}
	status, _ := record["status"].(string)
	answers, _ := record["answers"].(map[int]childQuestion)
	switch status {
	case "running":
		status = "thinking"
		if len(answers) > 0 {
			status = "waiting"
		}
	case "cancelled":
		status = "interrupted"
	}
	state := map[string]any{
		"type": "subagent_event", "kind": "communication", "session_id": sessionID, "run_id": record["run_id"],
		"subagent_id": subagentID, "child_run_id": record["child_run_id"], "collaborative": record["collaborative"],
		"status": status, "name": record["name"], "waiting_questions": len(answers), "ts": record["updated_at"],
	}
	messages, err := r.MemoryStore.ReadSubagentUpdates(sessionID, subagentID)
	r.mu.RUnlock()
	if err != nil {
		return nil
	}
	state["messages"] = messages
	return state
}

func (r *Runtime) publishSubagentState(sessionID, subagentID string) {
	session, ok := r.GetSession(sessionID)
	if !ok {
		return
	}
	state := r.SubagentCollaborationState(sessionID, subagentID)
	if state == nil {
		return
	}
	session.mu.Lock()
	defer session.mu.Unlock()
	for listener := range session.subagentListeners {
		select {
		case listener <- state:
		default:
		}
	}
}

func (r *Runtime) publishSubagentFinish(sessionID, subagentID, answer string) {
	if r.MemoryStore == nil || sessionID == "" {
		return
	}
	r.mu.Lock()
	record := r.subagents[subagentID]
	runID, _ := record["run_id"].(string)
	childRunID, _ := record["child_run_id"].(string)
	if childRunID != "" {
		_ = r.MemoryStore.CloseCollaboration(sessionID, runID, "child_finished", childRunID)
		if answer != "" {
			row, _ := r.MemoryStore.CreateCollaborationMessage(childMessage(record, "result", subagentID, "parent", rand.Text(), answer))
			if row != nil {
				_ = r.MemoryStore.ApplyCollaborationMessages([]int64{row["id"].(int64)}, 0)
			}
		}
	}
	r.mu.Unlock()
	r.publishSubagentState(sessionID, subagentID)
}
