package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"agentnexus/internal/agent"
	"agentnexus/internal/config"
	"agentnexus/internal/domain"
	"agentnexus/internal/eval"
	"agentnexus/internal/hooks"
	"agentnexus/internal/mcp"
	"agentnexus/internal/memory"
	"agentnexus/internal/react"
	"agentnexus/internal/skills"
	"agentnexus/internal/store"
	"agentnexus/internal/tools"
)

type Session struct {
	ID                string
	Workspace         string
	Skill             string
	Profile           string
	Version           *store.VersionManager
	subagentListeners map[chan map[string]any]struct{}
	Agent             *agent.Agent
	Memory            *memory.Manager
	Todo              *tools.TodoList
	PlanMode          bool
	ThinkingEffort    *string
	mu                sync.Mutex
	running           bool
	removed           bool
	cancel            context.CancelFunc
	runDone           <-chan struct{}
	completion        *RunCompletion
	lastRunID         string
	ctxMax            int
	emit              EventEmitter
	lastRecovery      map[string]any
	submissions       map[string]map[string]any
	Toolkit           *tools.Toolkit
	SelectedSkill     string
	SkillRouter       func(string) string
	runtime           *Runtime
}

type Runtime struct {
	closeOnce     sync.Once
	lifecycle     sync.RWMutex
	closed        bool
	restoring     map[string]*sessionRestore
	Config        *config.Config
	MemoryStore   *store.MemoryStore
	AuthToken     string
	StartTime     time.Time
	Sessions      map[string]*Session
	mu            sync.RWMutex
	Audit         []tools.AuditEntry
	Shutdown      func()
	Skills        *skills.Service
	Hooks         *hooks.Manager
	MCP           *mcp.Manager
	Eval          *eval.Service
	ReflectionLLM func(prompt string) (string, error)
	subagents     map[string]map[string]any
	subagentSem   chan struct{}
	configMu      sync.RWMutex
	runGate       sync.RWMutex
	confirmMu     sync.Mutex
	confirmations map[string]*pendingConfirmation
	ltm           *memory.LongTerm
	ltmMu         sync.Mutex
}

func NewRuntime(cfg *config.Config) (*Runtime, error) {
	memoryStore, err := store.OpenMemory(cfg.MemoryDBPath)
	if err != nil {
		return nil, err
	}
	home, _ := config.HomeDir()
	_ = store.RemoveLegacyRetrievalFiles(home)
	workspace, _ := os.Getwd()
	skillRegistry := skills.FromConfig(home, cfg.ExtensionsDirs, workspace, cfg.SkillsDefaultNamespace)
	skillService := skills.NewService(skillRegistry, cfg.DefaultSkill)
	hookManager := hooks.NewManager(cfg, home, workspace)
	mcpManager := mcp.NewManager(cfg)
	evalService := eval.NewService(cfg.TracesDir, nil, func(ctx context.Context, prompt string) (string, error) {
		return agent.NewLLMClient(cfg).Complete(prompt)
	})
	subagentLimit := cfg.SubagentMaxConcurrent
	if subagentLimit < 1 {
		subagentLimit = 3
	}
	runtime := &Runtime{
		Config: cfg, MemoryStore: memoryStore,
		StartTime: time.Now(), Sessions: map[string]*Session{},
		Skills: skillService, Hooks: hookManager,
		MCP: mcpManager, Eval: evalService,
		subagents: map[string]map[string]any{}, subagentSem: make(chan struct{}, subagentLimit),
		confirmations: map[string]*pendingConfirmation{},
	}
	evalService.Runner = runtime.evalRunner
	return runtime, nil
}

func (r *Runtime) Close() {
	r.closeOnce.Do(r.close)
}

func (r *Runtime) close() {
	r.lifecycle.Lock()
	r.closed = true
	r.lifecycle.Unlock()
	r.CancelAllRuns()
	r.runGate.Lock()
	defer r.runGate.Unlock()
	r.mu.Lock()
	sessions := make([]*Session, 0, len(r.Sessions))
	for _, session := range r.Sessions {
		sessions = append(sessions, session)
	}
	r.mu.Unlock()
	for _, session := range sessions {
		if session.Memory != nil {
			session.Memory.Close()
		}
	}
	if r.MCP != nil {
		r.MCP.Close()
	}
	r.MemoryStore.Close()
}

func (r *Runtime) CreateSession(skill, profile, workspace string) (*Session, error) {
	return r.CreateSessionWithPlanMode(skill, profile, workspace, false)
}

func (r *Runtime) CreateSessionWithPlanMode(skill, profile, workspace string, planMode bool) (*Session, error) {
	r.lifecycle.RLock()
	defer r.lifecycle.RUnlock()
	if r.closed {
		return nil, errors.New("runtime is closed")
	}
	if workspace == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return nil, err
		}
		workspace = cwd
	}
	info, err := os.Stat(workspace)
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("workspace not found")
	}
	workspace, err = store.NormalizeWorkspace(workspace)
	if err != nil {
		return nil, err
	}
	sessionID, err := store.NewSessionID()
	if err != nil {
		return nil, err
	}
	if skill != "" && r.Skills != nil && r.Skills.Registry.Get(skill) == nil {
		return nil, fmt.Errorf("Skill not found: %s", skill)
	}
	session := &Session{ID: sessionID, Workspace: workspace, Skill: skill, Profile: profile, PlanMode: planMode}
	if err := r.initializeSession(session); err != nil {
		return nil, err
	}
	r.mu.Lock()
	r.Sessions[sessionID] = session
	r.mu.Unlock()
	return session, nil
}

func (r *Runtime) GetSession(sessionID string) (*Session, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	session, ok := r.Sessions[sessionID]
	return session, ok
}

type sessionRestore struct {
	ready   chan struct{}
	session *Session
	err     error
}

func (r *Runtime) RestoreSession(sessionID, workspace string) (*Session, error) {
	if workspace != "" {
		ok, err := r.MemoryStore.SessionBelongsToWorkspace(sessionID, workspace)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, errors.New("session does not belong to workspace")
		}
	}
	r.lifecycle.RLock()
	defer r.lifecycle.RUnlock()
	if r.closed {
		return nil, errors.New("runtime is closed")
	}
	r.mu.Lock()
	if existing := r.Sessions[sessionID]; existing != nil {
		r.mu.Unlock()
		return existing, nil
	}
	if pending := r.restoring[sessionID]; pending != nil {
		r.mu.Unlock()
		<-pending.ready
		return pending.session, pending.err
	}
	pending := &sessionRestore{ready: make(chan struct{})}
	if r.restoring == nil {
		r.restoring = make(map[string]*sessionRestore)
	}
	r.restoring[sessionID] = pending
	r.mu.Unlock()

	pending.session, pending.err = r.loadSession(sessionID, workspace)
	r.mu.Lock()
	if pending.err == nil {
		r.Sessions[sessionID] = pending.session
	}
	delete(r.restoring, sessionID)
	close(pending.ready)
	r.mu.Unlock()
	return pending.session, pending.err
}

func (r *Runtime) loadSession(sessionID, workspace string) (*Session, error) {
	exists, err := r.MemoryStore.SessionExists(sessionID)
	if err != nil || !exists {
		return nil, fmt.Errorf("session not found")
	}
	if workspace == "" {
		stored, err := r.MemoryStore.GetSessionWorkspace(sessionID)
		if err != nil {
			return nil, err
		}
		workspace = stored
	}
	normalized, err := store.NormalizeWorkspace(workspace)
	if err != nil {
		return nil, err
	}
	profile, _ := r.MemoryStore.GetSessionProfile(sessionID)
	session := &Session{ID: sessionID, Workspace: normalized, Profile: profile}
	if err := r.initializeSession(session); err != nil {
		return nil, err
	}
	return session, nil
}

func (r *Runtime) initializeSession(session *Session) error {
	session.runtime = r
	version, err := store.NewVersionManager(r.MemoryStore, session.ID, session.Workspace, session.Profile)
	if err != nil {
		return err
	}
	session.Version = version
	todo, err := tools.NewTodoList(r.MemoryStore.DB, session.ID)
	if err != nil {
		return err
	}
	session.Todo = todo
	cfg := r.Settings()
	client := agent.NewLLMClient(cfg)
	shortTerm := memory.NewShortTerm(50, 0, "")
	longTerm, err := memory.NewLongTerm(r.MemoryStore.DB, cfg.MaxMemories, cfg.MemoryTTLDays)
	if err != nil {
		return err
	}
	session.Memory = memory.NewManager(cfg, session.ID, session.Workspace, shortTerm, longTerm, client)
	session.Memory.Preferences = memory.NewPreferences(r.MemoryStore.DB, r.MemoryStore.Reader(), session.Workspace)
	initialized := false
	defer func() {
		if !initialized {
			session.Memory.Close()
		}
	}()
	if err := session.restoreVisibleContext(); err != nil {
		return err
	}
	registry := tools.NewSessionRegistry()
	registry.SetApprovalHandler(func(summary string) tools.ApprovalDecision {
		return r.requestConfirmation(session, summary)
	})
	toolkit := tools.NewToolkit(cfg, session.Workspace)
	toolkit.Todo = todo
	toolkit.Memory = session.Memory
	toolkit.VisibleHistory = version.VisibleHistory
	toolkit.NonInteractive = false
	if err := tools.RegisterCoreTools(registry, toolkit); err != nil {
		return err
	}
	if err := tools.RegisterWebTools(registry, toolkit); err != nil {
		return err
	}
	if r.MCP != nil {
		r.MCP.RegisterTools(registry)
	}
	registerSubagentTool(registry, r, session.Workspace, session)
	instance := agent.New(cfg, client, registry, session.Workspace)
	instance.Todo = todo
	instance.Memory = session.Memory
	instance.AgentID = "react_agent"
	instance.MCPContextProvider = func() string {
		if r.MCP == nil {
			return ""
		}
		return r.MCP.AutoContext()
	}
	if stats, err := r.MemoryStore.GetSessionStats(session.ID); err == nil {
		instance.TotalUsage.InputTokens = stats["total_input_tokens"]
		instance.TotalUsage.OutputTokens = stats["total_output_tokens"]
		instance.StepCount = stats["step_count"]
	}
	instance.Hooks = r.Hooks
	instance.PlanMode = session.PlanModeEnabled
	instance.ContextRecorder = r.contextRecorder(session.ID, session.CurrentRunID)
	registerPlanModeTool(registry, session)
	if err := registerSkillTool(registry, r.Skills); err != nil {
		return err
	}
	if r.MCP != nil {
		instance.MCPContext = mcpContext(r.MCP)
	}
	session.Agent = instance
	session.Toolkit = toolkit
	session.SkillRouter = session.prepareSkills
	session.ctxMax = client.Caps.MaxContextTokens
	initialized = true
	return nil
}

func (r *Runtime) contextRecorder(sessionID string, runID func() string) func(int, []domain.Message) {
	return func(step int, messages []domain.Message) {
		converted := make([]map[string]any, 0, len(messages))
		for _, message := range messages {
			if message.Private {
				chars := len([]rune(domain.ContentText(message.Content)))
				converted = append(converted, map[string]any{"role": message.Role, "content": fmt.Sprintf("[已省略私人偏好，共 %d 字]", chars), "private_chars": chars})
				continue
			}
			converted = append(converted, map[string]any{
				"role": message.Role, "content": message.Content,
				"tool_call_id": message.ToolCallID, "name": message.Name,
			})
		}
		_ = r.MemoryStore.RecordSnapshot(sessionID, runID(), step, converted)
	}
}

func (r *Runtime) SessionsSnapshot() []map[string]any {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := []map[string]any{}
	for _, session := range r.Sessions {
		out = append(out, map[string]any{
			"session_id": session.ID, "skill": session.Skill, "profile": session.Profile,
		})
	}
	return out
}

func (r *Runtime) DeleteSessions(ids []string) ([]string, []string) {
	deleted := []string{}
	skipped := []string{}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, id := range ids {
		if r.restoring[id] != nil {
			skipped = append(skipped, id)
			continue
		}
		session, ok := r.Sessions[id]
		if !ok {
			deleted = append(deleted, id)
			continue
		}
		session.mu.Lock()
		if session.running {
			session.mu.Unlock()
			skipped = append(skipped, id)
			continue
		}
		session.removed = true
		session.mu.Unlock()
		if session.Memory != nil {
			session.Memory.Close()
		}
		delete(r.Sessions, id)
		deleted = append(deleted, id)
	}
	return deleted, skipped
}

type TurnResult struct {
	Code    string
	RunID   string
	Answer  string
	Error   string
	Status  string
	Usage   map[string]any
	Steps   int
	Persist bool
}

type EventEmitter func(eventType string, payload map[string]any)

func (s *Session) RunTurn(ctx context.Context, question, clientMessageID, runID string, attachments []map[string]any, emit EventEmitter) TurnResult {
	if s.runtime != nil {
		s.runtime.runGate.RLock()
		defer s.runtime.runGate.RUnlock()
	}
	cancelCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	admission, err := s.admitTurn(cancelCtx, cancel, question, clientMessageID, runID, attachments, emit)
	if err != nil {
		return rejection(err)
	}
	if admission.previous != nil {
		return admission.replay(clientMessageID, emit)
	}
	defer s.releaseTurn()
	runID = admission.id
	if emit != nil {
		if clientMessageID != "" {
			emit("message_ack", map[string]any{"run_id": runID, "client_message_id": clientMessageID, "seq": 0})
		}
		emit("run_started", map[string]any{"run_id": runID, "client_message_id": clientMessageID, "seq": 0})
	}
	result, runErr, journalErr := s.executeTurn(cancelCtx, question, admission, emit)
	recovery := s.turnRecovery(runID, question, result, runErr, journalErr)
	s.publishTurn(clientMessageID, recovery)
	emitTurnCompletion(emit, recovery)
	return turnResultFromRecovery(recovery)
}

func (a turnAdmission) replay(clientMessageID string, emit EventEmitter) TurnResult {
	if emit != nil {
		emit("message_ack", map[string]any{"run_id": a.id, "client_message_id": clientMessageID, "seq": 0, "recovery": cloneMap(a.previous)})
		if a.previous["execution_active"] != true {
			emit("done", cloneMap(a.previous))
		}
	}
	return turnResultFromRecovery(a.previous)
}

func (s *Session) releaseTurn() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.running, s.cancel, s.emit, s.runDone = false, nil, nil, nil
	s.completion.recovery = s.lastRecovery
	close(s.completion.ready)
	s.completion = nil
}

func (s *Session) executeTurn(ctx context.Context, question string, admission turnAdmission, emit EventEmitter) (result *react.ReActResult, runErr, journalErr error) {
	if s.Memory != nil {
		s.Memory.SetRunID(admission.id)
		defer s.Memory.SetRunID("")
	}
	_ = s.Version.Store.UpdateSessionPreview(s.ID, question)
	journal := s.Version.Store.NewRunJournal(s.ID, admission.id)
	defer func() { journalErr = journal.Close() }()
	s.Agent.OnEvent = turnEventHandler(admission.id, journal, emit)
	if s.SkillRouter != nil {
		_ = s.SkillRouter(question)
	}
	s.Agent.Images = admission.images
	s.Agent.AttachmentNote = admission.note
	defer func() {
		s.Agent.OnEvent = nil
		s.Agent.Images = nil
		s.Agent.AttachmentNote = ""
	}()
	if s.Toolkit != nil {
		s.Toolkit.ExtraPaths = admission.paths
		defer func() { s.Toolkit.ExtraPaths = nil }()
	}
	result, runErr = s.Agent.Run(ctx, question)
	return result, runErr, nil
}

func turnEventHandler(runID string, journal *store.RunJournal, emit EventEmitter) func(*react.Event, *react.State, *react.State) {
	seq := 0
	return func(event *react.Event, _, _ *react.State) {
		if event == nil {
			return
		}
		if event.Type == react.EventLLMCall {
			journal.Append(-3-event.StepID, "model_metrics", event.StepID, event.Payload)
			return
		}
		name, payload := mapAgentEvent(event)
		if name == "" {
			return
		}
		seq++
		if emit != nil {
			frame := cloneMap(payload)
			frame["run_id"], frame["seq"] = runID, seq
			emit(name, frame)
		}
		if name == "tool_call" || name == "tool_result" {
			if name == "tool_call" {
				name = "tool_start"
			} else {
				name = "tool_done"
			}
			payload["name"], payload["id"] = payload["tool_name"], payload["tool_call_id"]
		}
		journal.Append(seq, name, event.StepID, payload)
	}
}

func (s *Session) turnRecovery(runID, question string, result *react.ReActResult, err, journalErr error) map[string]any {
	answer := ""
	if result != nil && result.Answer != nil {
		answer = *result.Answer
	}
	status := "finished"
	errorText := ""
	if err != nil {
		status = "failed"
		errorText = err.Error()
		if errors.Is(err, context.Canceled) || errors.Is(err, react.ErrCancelled) {
			status = "interrupted"
		}
	} else if answer == "" {
		status = "empty_answer"
	} else if result.Status != "" {
		status = result.Status
	}
	reason := ""
	if result != nil {
		reason = result.Reason
	}
	failureCode := ""
	nextAction := ""
	if status == "failed" || status == "empty_answer" {
		failureCode, nextAction = failureAdvice(errorText)
	}
	recovery := map[string]any{
		"run_id": runID, "session_id": s.ID, "question": question, "answer": answer,
		"status": status, "reason": reason, "detail": errorText, "journal": []string{},
		"persisted": true, "save_error": "", "started": true,
		"execution_active": false, "failure_code": failureCode, "next_action": nextAction,
		"input_tokens": s.Agent.TotalUsage.InputTokens, "output_tokens": s.Agent.TotalUsage.OutputTokens, "steps": s.Agent.StepCount,
	}
	if journalErr != nil {
		recovery["timeline_error"] = journalErr.Error()
	}
	return recovery
}

func (s *Session) publishTurn(clientMessageID string, recovery map[string]any) {
	s.saveTurn(recovery)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastRecovery = recovery
	if receipt := s.submissions[clientMessageID]; receipt != nil {
		receipt["status"], receipt["recovery"] = recovery["status"], recovery
	}
}

func emitTurnCompletion(emit EventEmitter, recovery map[string]any) {
	if emit == nil {
		return
	}
	answer, _ := recovery["answer"].(string)
	errorText, _ := recovery["detail"].(string)
	if answer != "" || errorText == "" {
		payload := cloneMap(recovery)
		payload["type"], payload["content"], payload["error"] = "answer", answer, errorText
		emit("answer", payload)
	}
	if errorText != "" {
		payload := cloneMap(recovery)
		payload["type"], payload["message"] = "error", errorText
		emit("error", payload)
	}
	done := cloneMap(recovery)
	done["type"] = "done"
	emit("done", done)
}

func (s *Session) LastRunID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastRunID
}

func (r *Runtime) CancelRun(runID string) bool {
	if runID == "" {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, session := range r.Sessions {
		if _, matched := session.CancelMatchingRun(runID, ""); matched {
			return true
		}
	}
	return false
}

func (s *Session) CancelRun() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cancelLocked()
}

func (s *Session) cancelLocked() bool {
	if !s.running || s.cancel == nil {
		return false
	}
	s.cancel()
	return true
}

func (s *Session) CancelMatchingRun(runID, clientMessageID string) (string, bool) {
	if runID == "" && clientMessageID == "" {
		return "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if runID != "" && s.lastRunID != runID {
		return "", false
	}
	if clientMessageID != "" && s.submissions[clientMessageID]["run_id"] != s.lastRunID {
		return "", false
	}
	if !s.cancelLocked() {
		return "", false
	}
	return s.lastRunID, true
}

func (s *Session) ContextMax() int {
	if s.Agent != nil && s.Agent.Client != nil && s.Agent.Client.Caps.MaxContextTokens > 0 {
		return s.Agent.Client.Caps.MaxContextTokens
	}
	return 128000
}

func (s *Session) IsRunning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

func randomRunID() string {
	var raw [12]byte
	rand.Read(raw[:])
	return hex.EncodeToString(raw[:])
}

func (r *Runtime) AuditSnapshot() []tools.AuditEntry {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]tools.AuditEntry(nil), r.Audit...)
}

func (r *Runtime) RecordAudit(entries []tools.AuditEntry) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.Audit = append(r.Audit, entries...)
	if len(r.Audit) > 10000 {
		r.Audit = r.Audit[len(r.Audit)-10000:]
	}
}

func (r *Runtime) RecentSessions(limit, offset int, query string) ([]store.Session, bool, error) {
	return r.RecentSessionsContext(context.Background(), limit, offset, query)
}
func (r *Runtime) RecentSessionsContext(ctx context.Context, limit, offset int, query string) ([]store.Session, bool, error) {
	sessions, err := r.MemoryStore.FindRecentSessionsContext(ctx, "*", limit+1, query, offset)
	if err != nil {
		return nil, false, err
	}
	hasMore := len(sessions) > limit
	if hasMore {
		sessions = sessions[:limit]
	}
	return sessions, hasMore, nil
}

func (r *Runtime) ModelName() string {
	model, _, _, _ := r.Settings().ActiveProfile()
	return model
}

func (r *Runtime) mcpHealth() map[string]any {
	if r.MCP == nil {
		return map[string]any{"status": "ok", "detail": "MCP not enabled"}
	}
	status := r.MCP.Status()
	rawServers, _ := status["servers"].([]any)
	if len(rawServers) == 0 {
		return map[string]any{"status": "ok", "detail": "No MCP servers configured"}
	}
	healthy, degraded, failed := 0, 0, 0
	for _, raw := range rawServers {
		server, _ := raw.(map[string]any)
		switch server["state"] {
		case "healthy":
			healthy++
		case "degraded":
			degraded++
		default:
			failed++
		}
	}
	result := "ok"
	if failed == len(rawServers) {
		result = "error"
	} else if degraded > 0 || failed > 0 {
		result = "degraded"
	}
	return map[string]any{
		"status": result, "total": len(rawServers), "healthy": healthy,
		"degraded": degraded, "failed": failed,
	}
}

func (r *Runtime) Health() (map[string]any, bool) {
	status := "ok"
	checks := map[string]any{}
	model, baseURL, apiKey, _ := r.Settings().ActiveProfile()
	client := agent.LLMClient{Model: model, BaseURL: baseURL, APIKey: apiKey}
	if !client.IsConfigured() {
		status = "degraded"
		checks["llm"] = map[string]any{"status": "degraded", "detail": "no model configured"}
	} else {
		checks["llm"] = map[string]any{"status": "ok", "model": model}
	}
	memoryTotal := 0
	_ = r.MemoryStore.DB.QueryRow("SELECT COUNT(*) FROM long_term_memories").Scan(&memoryTotal)
	checks["memory"] = map[string]any{"status": "ok", "memory_count": memoryTotal}
	free, total, usedPct := diskSpace(r.Settings().TracesDir)
	checks["disk_space"] = map[string]any{"status": "ok", "free_gb": free, "total_gb": total, "used_pct": usedPct}
	if _, err := os.Stat(r.Settings().TracesDir); err != nil {
		checks["traces_dir"] = map[string]any{"status": "degraded", "path": r.Settings().TracesDir}
	} else {
		checks["traces_dir"] = map[string]any{"status": "ok", "path": r.Settings().TracesDir}
	}
	checks["mcp"] = r.mcpHealth()
	checks["shell_sandbox"] = shellSandboxHealth(r.Settings())
	if _, err := os.Stat(r.Settings().TracesDir); err != nil {
		_ = os.MkdirAll(r.Settings().TracesDir, 0o755)
		healthFile := filepath.Join(r.Settings().TracesDir, ".health_check")
		if writeErr := os.WriteFile(healthFile, []byte("ok"), 0o644); writeErr == nil {
			_ = os.Remove(healthFile)
			checks["traces_dir"] = map[string]any{"status": "ok", "path": r.Settings().TracesDir}
		}
	}
	return map[string]any{
		"status": status, "checks": checks,
		"uptime_seconds": int(time.Since(r.StartTime).Seconds()),
		"timestamp":      float64(time.Now().UnixNano()) / 1e9,
	}, status == "ok"
}

func diskSpace(path string) (float64, float64, float64) {
	target := path
	if target == "" {
		target = "."
	}
	for {
		if _, err := os.Stat(target); err == nil {
			break
		}
		parent := filepath.Dir(target)
		if parent == target {
			break
		}
		target = parent
	}
	return diskUsage(target)
}

func round1(value float64) float64 {
	return float64(int(value*10+0.5)) / 10
}

func FileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func JsonCopy(value any) map[string]any {
	raw, _ := json.Marshal(value)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return out
}

func cloneMap(input map[string]any) map[string]any {
	out := make(map[string]any, len(input)+3)
	for key, value := range input {
		out[key] = value
	}
	return out
}

func mapAgentEvent(event *react.Event) (string, map[string]any) {
	switch event.Type {
	case react.EventToolStart:
		return "tool_call", map[string]any{
			"tool_name": stringOr(event.Payload["name"]), "arguments": event.Payload["arguments"],
			"tool_call_id": stringOr(event.Payload["id"]), "risk_level": stringOr(event.Payload["risk_level"]),
		}
	case react.EventToolDone:
		return "tool_result", map[string]any{
			"tool_name": stringOr(event.Payload["name"]), "arguments": event.Payload["arguments"],
			"result": event.Payload["result"], "tool_call_id": stringOr(event.Payload["id"]),
			"duration_ms": event.Payload["duration_ms"], "risk_level": stringOr(event.Payload["risk_level"]),
			"error": event.Payload["error"], "error_code": event.Payload["error_code"], "retryable": event.Payload["retryable"],
		}
	case react.EventAnswerVetoed:
		return "turn_journal", map[string]any{"event": "ANSWER_VETOED", "reason": event.Payload["reason"]}
	case react.EventSkillSelected:
		return "skill_auto_selected", event.Payload
	case react.EventSkillRecommended:
		return "skill_recommended", event.Payload
	case react.EventSkillLoaded:
		return "skill_loaded", event.Payload
	case react.EventStreamToken:
		return "token", map[string]any{"content": stringOr(event.Payload["token"]), "tok_seq": event.Seq}
	case react.EventStreamReasoning:
		return "reasoning", map[string]any{"content": stringOr(event.Payload["token"])}
	case react.EventAnswerThought:
		return "thinking", map[string]any{"content": stringOr(event.Payload["thought"])}
	default:
		return "", nil
	}
}

func stringOr(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}

var _ = strings.TrimSpace

func (r *Runtime) evalRunner(ctx context.Context, prompt string, tools []string) eval.RunResult {
	workspace, err := os.MkdirTemp("", "agentnexus-eval-")
	if err != nil {
		return eval.RunResult{Error: err.Error()}
	}
	defer os.RemoveAll(workspace)
	session, err := r.CreateSession("", "", workspace)
	if err != nil {
		return eval.RunResult{Error: err.Error()}
	}
	toolCalls := []string{}
	start := time.Now()
	result := session.RunTurn(ctx, prompt, "", "", nil, func(eventType string, payload map[string]any) {
		if eventType == "tool_call" {
			if name, ok := payload["tool_name"].(string); ok {
				toolCalls = append(toolCalls, name)
			}
		}
	})
	return eval.RunResult{
		Answer: result.Answer, ToolCalls: toolCalls, Steps: result.Steps,
		DurationMS: float64(time.Since(start).Milliseconds()), Error: result.Error,
	}
}

func (s *Session) ClaimSubmission(clientMessageID, content string, attachments []map[string]any) (string, bool, error) {
	if clientMessageID == "" {
		return "", true, nil
	}
	rawAttachments := make([]any, 0, len(attachments))
	for _, attachment := range attachments {
		rawAttachments = append(rawAttachments, attachment)
	}
	return s.Version.Store.ClaimSubmission(s.ID, clientMessageID, content, rawAttachments)
}

func (s *Session) CurrentRunID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastRunID
}

func (s *Session) EmitEvent(eventType string, payload map[string]any) {
	s.mu.Lock()
	emit := s.emit
	s.mu.Unlock()
	if emit != nil {
		emit(eventType, payload)
	}
}

func (r *Runtime) ReloadClients() {
	r.mu.RLock()
	sessions := make([]*Session, 0, len(r.Sessions))
	for _, session := range r.Sessions {
		sessions = append(sessions, session)
	}
	r.mu.RUnlock()
	cfg := r.Settings()
	for _, session := range sessions {
		if session.Agent == nil {
			continue
		}
		session.Agent.Client = agent.NewLLMClient(cfg)
		if session.Toolkit != nil {
			session.Toolkit.Config = cfg
		}
		session.Agent.MaxSteps = cfg.MaxAgentSteps
		session.Agent.Config = cfg
		session.ctxMax = session.Agent.Client.Caps.MaxContextTokens
	}
}

func (s *Session) PlanModeEnabled() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.PlanMode
}

func (s *Session) SetPlanMode(enabled bool) {
	s.mu.Lock()
	s.PlanMode = enabled
	s.mu.Unlock()
}

func (r *Runtime) LongTermMemory() (*memory.LongTerm, error) {
	r.ltmMu.Lock()
	defer r.ltmMu.Unlock()
	if r.ltm != nil {
		return r.ltm, nil
	}
	settings := r.Settings()
	longTerm, err := memory.NewLongTerm(r.MemoryStore.DB, settings.MaxMemories, settings.MemoryTTLDays)
	if err != nil {
		return nil, err
	}
	r.ltm = longTerm
	return longTerm, nil
}

func (r *Runtime) FirstSession() *Session {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, session := range r.Sessions {
		return session
	}
	return nil
}

func (r *Runtime) Settings() *config.Config {
	r.configMu.RLock()
	defer r.configMu.RUnlock()
	return r.Config
}

func (r *Runtime) SkillService() *skills.Service {
	return r.Skills
}

func (r *Runtime) MCPService() *mcp.Manager {
	return r.MCP
}

func (r *Runtime) HookService() *hooks.Manager {
	return r.Hooks
}

func (r *Runtime) EvalService() *eval.Service {
	return r.Eval
}

func (r *Runtime) MemoryDB() *store.MemoryStore {
	return r.MemoryStore
}

var ErrSessionRunning = errors.New("session is running")

func (r *Runtime) ApplyConfig(cfg *config.Config) error {
	return r.ApplyConfigWithPersistence(cfg, nil)
}

func (r *Runtime) ApplyConfigWithPersistence(cfg *config.Config, persist func() error) error {
	if !r.runGate.TryLock() {
		return ErrSessionRunning
	}
	defer r.runGate.Unlock()
	if persist != nil {
		if err := persist(); err != nil {
			return err
		}
	}
	r.configMu.Lock()
	r.Config = cfg
	r.configMu.Unlock()
	r.ReloadClients()
	return nil
}

func (r *Runtime) CancelAllRuns() {
	r.mu.RLock()
	sessions := make([]*Session, 0, len(r.Sessions))
	for _, session := range r.Sessions {
		sessions = append(sessions, session)
	}
	r.mu.RUnlock()
	for _, session := range sessions {
		session.CancelRun()
	}
}

func skillScore(value any) float64 {
	switch typed := value.(type) {
	case float64:
		return typed
	case int:
		return float64(typed)
	default:
		return 0
	}
}

func turnResultFromRecovery(recovery map[string]any) TurnResult {
	result := TurnResult{}
	result.RunID, _ = recovery["run_id"].(string)
	result.Answer, _ = recovery["answer"].(string)
	result.Error, _ = recovery["detail"].(string)
	result.Status, _ = recovery["status"].(string)
	result.Persist, _ = recovery["persisted"].(bool)
	if _, ok := recovery["steps"]; ok {
		result.Steps = recoveryCount(recovery["steps"])
		result.Usage = map[string]any{
			"input_tokens":  recoveryCount(recovery["input_tokens"]),
			"output_tokens": recoveryCount(recovery["output_tokens"]),
		}
	}
	return result
}
