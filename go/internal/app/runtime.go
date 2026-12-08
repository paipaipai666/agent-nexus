package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"agentnexus/internal/agent"
	"agentnexus/internal/agents"
	"agentnexus/internal/config"
	"agentnexus/internal/domain"
	"agentnexus/internal/eval"
	"agentnexus/internal/hooks"
	"agentnexus/internal/mcp"
	"agentnexus/internal/memory"
	"agentnexus/internal/rag"
	"agentnexus/internal/skills"
	"agentnexus/internal/store"
	"agentnexus/internal/tools"
	"agentnexus/internal/wiki"
)

type Session struct {
	ID             string
	Workspace      string
	Skill          string
	Profile        string
	Version        *store.VersionManager
	Agent          *agent.Agent
	Memory         *memory.Manager
	Todo           *tools.TodoList
	PlanMode       bool
	ThinkingEffort *string
	mu             sync.Mutex
	running        bool
	cancel         context.CancelFunc
	lastRunID      string
	lastUsage      map[string]any
	ctxMax         int
	emit           EventEmitter
	lastRecovery   map[string]any
	submissions    map[string]map[string]any
	Toolkit        *tools.Toolkit
	SelectedSkill  string
	SkillRouter    func(string) string
}

type Runtime struct {
	Config        *config.Config
	MemoryStore   *store.MemoryStore
	Catalog       *store.CatalogStore
	AuthToken     string
	StartTime     time.Time
	Sessions      map[string]*Session
	mu            sync.RWMutex
	Audit         []tools.AuditEntry
	Shutdown      func()
	RAG           *rag.Service
	Wiki          *wiki.Service
	Skills        *skills.Service
	Hooks         *hooks.Manager
	MCP           *mcp.Manager
	Eval          *eval.Service
	ReflectionLLM func(prompt string) (string, error)
	subagents     map[string]map[string]any
	subagentSem   chan struct{}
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
	catalog, err := store.OpenCatalog(cfg.RAGCatalogDBPath)
	if err != nil {
		memoryStore.Close()
		return nil, err
	}
	ragCatalog, err := rag.NewCatalog(catalog.DB)
	if err != nil {
		memoryStore.Close()
		catalog.Close()
		return nil, err
	}
	ragService := rag.NewService(ragCatalog, rag.NewEmbedder(cfg.EmbeddingModel), cfg.RAGCollectionPrefix, cfg.RAGDefaultNamespace)
	ragService.Reranker = rag.NewReranker(cfg.RerankerModel)
	ragService.LLM = agent.NewLLMClient(cfg)
	ragService.EnableQueryRewrite = cfg.EnableQueryRewrite
	ragService.EnableMultiQuery = cfg.EnableMultiQuery
	ragService.RAGMultiQueryCount = cfg.RAGMultiQueryCount
	ragService.EnableHyDE = cfg.EnableHyDE
	ragService.HyDEQuestionOnly = cfg.HyDEQuestionOnly
	wikiService := wiki.NewService(wiki.NewStore(catalog.DB), ragService, cfg, rag.NewEmbedder(cfg.EmbeddingModel))
	home, _ := config.HomeDir()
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
		Config: cfg, MemoryStore: memoryStore, Catalog: catalog,
		StartTime: time.Now(), Sessions: map[string]*Session{},
		RAG: ragService, Wiki: wikiService, Skills: skillService, Hooks: hookManager,
		MCP: mcpManager, Eval: evalService,
		subagents: map[string]map[string]any{}, subagentSem: make(chan struct{}, subagentLimit),
		confirmations: map[string]*pendingConfirmation{},
	}
	evalService.Runner = runtime.evalRunner
	return runtime, nil
}

func (r *Runtime) Close() {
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
	r.Catalog.Close()
}

func (r *Runtime) CreateSession(skill, profile, workspace string) (*Session, error) {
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
	session := &Session{ID: sessionID, Workspace: workspace, Skill: skill, Profile: profile}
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

func (r *Runtime) RestoreSession(sessionID, workspace string) (*Session, error) {
	if existing, ok := r.GetSession(sessionID); ok {
		return existing, nil
	}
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
	r.mu.Lock()
	r.Sessions[sessionID] = session
	r.mu.Unlock()
	return session, nil
}

func (r *Runtime) initializeSession(session *Session) error {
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
	client := agent.NewLLMClient(r.Config)
	shortTerm := memory.NewShortTerm(50, 0, "")
	longTerm, err := memory.NewLongTerm(r.MemoryStore.DB, r.Config.MaxMemories, r.Config.MemoryTTLDays, r.RAG.Embedder)
	if err != nil {
		return err
	}
	session.Memory = memory.NewManager(r.Config, session.ID, session.Workspace, shortTerm, longTerm, client)
	registry := tools.NewRegistry()
	registry.SetApprover(func(summary string) bool {
		return r.requestConfirmation(session, summary)
	})
	toolkit := tools.NewToolkit(r.Config, session.Workspace)
	toolkit.Todo = todo
	toolkit.Memory = session.Memory
	toolkit.RAG = r.RAG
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
	instance := agent.New(r.Config, client, registry, session.Workspace)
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
	instance.PlanMode = func() bool {
		session.mu.Lock()
		defer session.mu.Unlock()
		return session.PlanMode
	}
	instance.Confirm = func(summary string) bool {
		return r.requestConfirmation(session, summary)
	}
	instance.ApprovePlan = func(plan string) string {
		return approvePlan(session, plan)
	}
	instance.ContextRecorder = func(step int, messages []domain.Message) {
		converted := make([]map[string]any, 0, len(messages))
		for _, message := range messages {
			converted = append(converted, map[string]any{
				"role": message.Role, "content": message.Content,
				"tool_call_id": message.ToolCallID, "name": message.Name,
			})
		}
		_ = r.MemoryStore.RecordSnapshot(session.ID, session.CurrentRunID(), step, converted)
	}
	registerPlanModeTool(registry, session)
	if r.Skills != nil {
		if session.Skill != "" {
			if entry := r.Skills.Use(session.Skill); entry != nil {
				instance.SkillContext = r.Skills.Context(entry.QualifiedID())
			}
		}
		if instance.SkillContext == "" {
			instance.SkillContext = r.Skills.Context("")
		}
	}
	if r.MCP != nil {
		instance.MCPContext = mcpContext(r.MCP)
	}
	session.Agent = instance
	session.Toolkit = toolkit
	session.SkillRouter = func(question string) string {
		if !r.Config.SkillAutoRoute || r.Skills == nil {
			return ""
		}
		recommendations := r.Skills.Recommend(question, 2)
		if len(recommendations) == 0 {
			return ""
		}
		topScore := skillScore(recommendations[0]["score"])
		if topScore < r.Config.SkillAutoRouteMinScore {
			return ""
		}
		if len(recommendations) > 1 && topScore-skillScore(recommendations[1]["score"]) < r.Config.SkillAutoRouteMargin {
			return ""
		}
		id, _ := recommendations[0]["id"].(string)
		if id != "" && session.Agent != nil {
			session.Agent.SkillContext = r.Skills.Context(id)
			session.SelectedSkill = id
		}
		return id
	}
	session.ctxMax = client.Caps.MaxContextTokens
	return nil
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
		session, ok := r.Sessions[id]
		if !ok {
			deleted = append(deleted, id)
			continue
		}
		session.mu.Lock()
		running := session.running
		session.mu.Unlock()
		if running {
			skipped = append(skipped, id)
			continue
		}
		if session.Memory != nil {
			session.Memory.Close()
		}
		delete(r.Sessions, id)
		deleted = append(deleted, id)
	}
	return deleted, skipped
}

type TurnResult struct {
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
	vision := s.Agent != nil && s.Agent.Client != nil && s.Agent.Client.Caps.SupportsVision
	images, attachmentPaths, attachmentNote, attachmentErr := prepareAttachments(attachments, vision)
	if attachmentErr != nil {
		return TurnResult{Status: "failed", Error: attachmentErr.Error()}
	}
	if clientMessageID != "" && runID == "" {
		claimed, created, claimErr := s.ClaimSubmission(clientMessageID, question, attachments)
		if claimErr != nil {
			return TurnResult{Status: "failed", Error: "submission_conflict: 该提交 ID 已用于不同内容，请生成新的提交 ID"}
		}
		runID = claimed
		if !created {
			if receipt := s.SubmissionReceipt(clientMessageID); receipt != nil {
				if recovery, ok := receipt["recovery"].(map[string]any); ok {
					return turnResultFromRecovery(recovery)
				}
			}
		}
	}
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return TurnResult{Status: "busy", Error: "session is already running"}
	}
	s.running = true
	if runID == "" {
		runID = "run_" + randomRunID()
	}
	s.lastRunID = runID
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.running = false
		s.cancel = nil
		s.mu.Unlock()
	}()

	if emit != nil {
		emit("run_started", map[string]any{
			"run_id": runID, "client_message_id": clientMessageID, "seq": 0,
		})
	}
	watermark, _ := s.Version.MaxMessageID()
	_ = s.Version.AppendMessage("user", question)
	_ = s.Version.Store.UpdateSessionPreview(s.ID, question)
	if clientMessageID != "" {
		s.mu.Lock()
		if s.submissions == nil {
			s.submissions = map[string]map[string]any{}
		}
		s.submissions[clientMessageID] = map[string]any{
			"run_id": runID, "session_id": s.ID, "question": question,
			"client_message_id": clientMessageID, "status": "running",
			"received_at": time.Now().UTC().Format(time.RFC3339),
		}
		s.mu.Unlock()
	}

	cancelCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	s.mu.Lock()
	s.lastRunID = runID
	s.cancel = cancel
	s.mu.Unlock()

	s.mu.Lock()
	s.emit = emit
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.emit = nil
		s.mu.Unlock()
	}()
	seq := 0
	persist := func(eventType string, payload map[string]any) {
		seq++
		_ = s.Version.Store.RecordEvent(s.ID, runID, int64(seq), eventType, payload, 0)
	}
	if s.Agent != nil && s.Skill == "" && s.SkillRouter != nil {
		_ = s.SkillRouter(question)
	}
	if s.Agent != nil {
		s.Agent.Images = images
		s.Agent.AttachmentNote = attachmentNote
		defer func() {
			s.Agent.Images = nil
			s.Agent.AttachmentNote = ""
		}()
		if s.Toolkit != nil {
			s.Toolkit.ExtraPaths = attachmentPaths
			defer func() { s.Toolkit.ExtraPaths = nil }()
		}
		s.Agent.OnEvent = func(event *agents.Event, from, to *agents.State) {
			if event == nil {
				return
			}
			name, payload := mapAgentEvent(event)
			if name == "" {
				return
			}
			persistName := name
			if name == "tool_call" || name == "tool_result" {
				persistName = "tool_start"
				if name == "tool_result" {
					persistName = "tool_done"
				}
				persistPayload := cloneMap(payload)
				if _, ok := persistPayload["name"]; !ok {
					persistPayload["name"] = payload["tool_name"]
				}
				if _, ok := persistPayload["id"]; !ok {
					persistPayload["id"] = payload["tool_call_id"]
				}
				persist(persistName, persistPayload)
			} else {
				persist(persistName, payload)
			}
			if emit != nil {
				emit(name, payload)
			}
		}
	}

	result, err := s.Agent.Run(cancelCtx, question)
	answer := ""
	if result != nil && result.Answer != nil {
		answer = *result.Answer
	}
	status := "finished"
	errorText := ""
	if err != nil {
		status = "failed"
		errorText = err.Error()
		if errors.Is(err, context.Canceled) || errors.Is(err, agents.ErrCancelled) {
			status = "interrupted"
		}
	} else if answer == "" {
		status = "empty_answer"
	}
	if answer != "" {
		_ = s.Version.AppendMessage("assistant", answer)
	}
	messages, _ := s.Version.AllMessages()
	_, commitErr := s.Version.CommitWithWatermark(question, answer, len(messages), watermark)
	persisted := commitErr == nil
	_ = s.Version.UpdateStats(s.Agent.TotalUsage.InputTokens, s.Agent.TotalUsage.OutputTokens, s.Agent.StepCount)
	failureCode := ""
	nextAction := ""
	if status == "failed" || status == "empty_answer" {
		failureCode, nextAction = failureAdvice(errorText)
	}
	recovery := map[string]any{
		"run_id": runID, "session_id": s.ID, "question": question, "answer": answer,
		"status": status, "reason": "", "detail": errorText, "journal": []string{},
		"persisted": persisted, "save_error": "", "started": true,
		"execution_active": false, "failure_code": failureCode, "next_action": nextAction,
	}
	s.mu.Lock()
	s.lastRecovery = recovery
	if clientMessageID != "" && s.submissions != nil {
		if receipt := s.submissions[clientMessageID]; receipt != nil {
			receipt["status"] = status
			receipt["recovery"] = recovery
		}
	}
	s.mu.Unlock()
	_ = s.Version.Store.RecordEvent(s.ID, runID, -2, "run_recovery", recovery, 0)
	if emit != nil {
		if answer != "" || errorText == "" {
			answerPayload := cloneMap(recovery)
			answerPayload["type"] = "answer"
			answerPayload["content"] = answer
			answerPayload["error"] = errorText
			emit("answer", answerPayload)
		}
		if errorText != "" {
			errorPayload := cloneMap(recovery)
			errorPayload["type"] = "error"
			errorPayload["message"] = errorText
			emit("error", errorPayload)
		}
		donePayload := map[string]any{}
		for key, value := range recovery {
			donePayload[key] = value
		}
		donePayload["type"] = "done"
		emit("done", donePayload)
	}
	s.mu.Lock()
	s.lastUsage = map[string]any{
		"input_tokens":  s.Agent.TotalUsage.InputTokens,
		"output_tokens": s.Agent.TotalUsage.OutputTokens,
	}
	s.mu.Unlock()
	return TurnResult{
		RunID: runID, Answer: answer, Error: errorText, Status: status,
		Usage: map[string]any{
			"input_tokens":  s.Agent.TotalUsage.InputTokens,
			"output_tokens": s.Agent.TotalUsage.OutputTokens,
		},
		Steps: s.Agent.StepCount, Persist: persisted,
	}
}

func (s *Session) LastRunID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastRunID
}

func (r *Runtime) CancelRun(runID string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, session := range r.Sessions {
		if session.LastRunID() == runID {
			return session.CancelRun()
		}
	}
	return false
}

func (s *Session) CancelRun() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running || s.cancel == nil {
		return false
	}
	s.cancel()
	return true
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
	raw := make([]byte, 6)
	f, err := os.Open("/dev/urandom")
	if err == nil {
		_, _ = f.Read(raw)
		f.Close()
	}
	const alphabet = "0123456789abcdef"
	out := make([]byte, len(raw)*2)
	for index, value := range raw {
		out[index*2] = alphabet[value>>4]
		out[index*2+1] = alphabet[value&15]
	}
	return string(out)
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
	sessions, err := r.MemoryStore.FindRecentSessions("*", limit+1, query, offset)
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
	model, _, _, _ := r.Config.ActiveProfile()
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
	model := r.ModelName()
	if model == "" {
		status = "degraded"
		checks["llm"] = map[string]any{"status": "degraded", "detail": "no model configured"}
	} else {
		checks["llm"] = map[string]any{"status": "ok", "model": model}
	}
	memoryTotal := 0
	_ = r.MemoryStore.DB.QueryRow("SELECT COUNT(*) FROM long_term_memories").Scan(&memoryTotal)
	checks["memory"] = map[string]any{"status": "ok", "memory_count": memoryTotal}
	free, total, usedPct := diskSpace(r.Config.TracesDir)
	checks["disk_space"] = map[string]any{"status": "ok", "free_gb": free, "total_gb": total, "used_pct": usedPct}
	if _, err := os.Stat(r.Config.TracesDir); err != nil {
		checks["traces_dir"] = map[string]any{"status": "degraded", "path": r.Config.TracesDir}
	} else {
		checks["traces_dir"] = map[string]any{"status": "ok", "path": r.Config.TracesDir}
	}
	checks["mcp"] = r.mcpHealth()
	checks["shell_sandbox"] = shellSandboxHealth(r.Config)
	if _, err := os.Stat(r.Config.TracesDir); err != nil {
		_ = os.MkdirAll(r.Config.TracesDir, 0o755)
		healthFile := filepath.Join(r.Config.TracesDir, ".health_check")
		if writeErr := os.WriteFile(healthFile, []byte("ok"), 0o644); writeErr == nil {
			_ = os.Remove(healthFile)
			checks["traces_dir"] = map[string]any{"status": "ok", "path": r.Config.TracesDir}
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

func mapAgentEvent(event *agents.Event) (string, map[string]any) {
	switch event.Type {
	case agents.EventToolStart:
		return "tool_call", map[string]any{
			"tool_name": stringOr(event.Payload["name"]), "arguments": event.Payload["arguments"],
			"tool_call_id": stringOr(event.Payload["id"]), "risk_level": stringOr(event.Payload["risk_level"]),
		}
	case agents.EventToolDone:
		return "tool_result", map[string]any{
			"tool_name": stringOr(event.Payload["name"]), "arguments": event.Payload["arguments"],
			"result": event.Payload["result"], "tool_call_id": stringOr(event.Payload["id"]),
			"duration_ms": event.Payload["duration_ms"], "risk_level": stringOr(event.Payload["risk_level"]),
			"error": event.Payload["error"],
		}
	case agents.EventStreamToken:
		return "token", map[string]any{"content": stringOr(event.Payload["token"]), "tok_seq": event.Seq}
	case agents.EventStreamReasoning:
		return "reasoning", map[string]any{"content": stringOr(event.Payload["token"])}
	case agents.EventAnswerThought:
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
	for _, session := range sessions {
		if session.Agent == nil {
			continue
		}
		session.Agent.Client = agent.NewLLMClient(r.Config)
		session.Agent.Config = r.Config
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
	longTerm, err := memory.NewLongTerm(r.MemoryStore.DB, r.Config.MaxMemories, r.Config.MemoryTTLDays, r.RAG.Embedder)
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

func (r *Runtime) SetEmbedder(embedder rag.Embedder) {
	r.RAG.Embedder = embedder
	r.RAG.ResetVectors()
	if r.Wiki != nil {
		r.Wiki.Embedder = embedder
	}
	r.ltmMu.Lock()
	if r.ltm != nil {
		r.ltm.Embedder = embedder
	}
	r.ltmMu.Unlock()
	r.mu.RLock()
	sessions := make([]*Session, 0, len(r.Sessions))
	for _, session := range r.Sessions {
		sessions = append(sessions, session)
	}
	r.mu.RUnlock()
	for _, session := range sessions {
		if session.Memory != nil && session.Memory.LongTerm != nil {
			session.Memory.LongTerm.Embedder = embedder
		}
	}
}

func turnResultFromRecovery(recovery map[string]any) TurnResult {
	result := TurnResult{}
	result.RunID, _ = recovery["run_id"].(string)
	result.Answer, _ = recovery["answer"].(string)
	result.Error, _ = recovery["detail"].(string)
	result.Status, _ = recovery["status"].(string)
	result.Persist, _ = recovery["persisted"].(bool)
	return result
}
