package config

type ModuleSelection struct {
	Enabled bool   `yaml:"enabled" json:"enabled"`
	Factory string `yaml:"factory" json:"factory"`
}

type ModulesConfig struct {
	Agent         ModuleSelection `yaml:"agent" json:"agent"`
	ShortTerm     ModuleSelection `yaml:"short_term" json:"short_term"`
	LongTerm      ModuleSelection `yaml:"long_term" json:"long_term"`
	Wiki          ModuleSelection `yaml:"wiki" json:"wiki"`
	Evaluation    ModuleSelection `yaml:"evaluation" json:"evaluation"`
	Observability ModuleSelection `yaml:"observability" json:"observability"`
}

type ModelOverride struct {
	ContextLength             *int     `yaml:"context_length" json:"context_length"`
	MaxOutputTokens           *int     `yaml:"max_output_tokens" json:"max_output_tokens"`
	SupportsVision            *bool    `yaml:"supports_vision" json:"supports_vision"`
	SupportsToolCalling       *bool    `yaml:"supports_tool_calling" json:"supports_tool_calling"`
	SupportsJSONMode          *bool    `yaml:"supports_json_mode" json:"supports_json_mode"`
	SupportsJSONSchema        *bool    `yaml:"supports_json_schema" json:"supports_json_schema"`
	SupportsThinking          *bool    `yaml:"supports_thinking" json:"supports_thinking"`
	SupportsParallelToolCalls *bool    `yaml:"supports_parallel_tool_calls" json:"supports_parallel_tool_calls"`
	InputPriceCNYPerMTok      *float64 `yaml:"input_price_cny_per_mtok" json:"input_price_cny_per_mtok"`
	OutputPriceCNYPerMTok     *float64 `yaml:"output_price_cny_per_mtok" json:"output_price_cny_per_mtok"`
}

type ModelEntry struct {
	ModelID  string         `yaml:"model_id" json:"model_id"`
	Override *ModelOverride `yaml:"override" json:"override"`
}

type LLMProvider struct {
	Name          string       `yaml:"name" json:"name"`
	Models        []ModelEntry `yaml:"models" json:"models"`
	BaseURL       string       `yaml:"base_url" json:"base_url"`
	APIKey        string       `yaml:"api_key" json:"api_key"`
	Timeout       int          `yaml:"timeout" json:"timeout"`
	LegacyModelID string       `yaml:"model_id" json:"-"`
}

type ResolvedModel struct {
	ModelID  string
	BaseURL  string
	APIKey   string
	Timeout  int
	Provider string
	Entry    ModelEntry
}

type MCPServerConfig struct {
	Name                     string            `yaml:"name" json:"name"`
	Enabled                  bool              `yaml:"enabled" json:"enabled"`
	Transport                string            `yaml:"transport" json:"transport"`
	Command                  *string           `yaml:"command" json:"command"`
	Args                     []string          `yaml:"args" json:"args"`
	Env                      map[string]string `yaml:"env" json:"env"`
	Cwd                      *string           `yaml:"cwd" json:"cwd"`
	URL                      *string           `yaml:"url" json:"url"`
	Headers                  map[string]string `yaml:"headers" json:"headers"`
	ToolPrefix               *string           `yaml:"tool_prefix" json:"tool_prefix"`
	IncludeTools             []string          `yaml:"include_tools" json:"include_tools"`
	ExcludeTools             []string          `yaml:"exclude_tools" json:"exclude_tools"`
	ImportTools              bool              `yaml:"import_tools" json:"import_tools"`
	ImportResources          bool              `yaml:"import_resources" json:"import_resources"`
	ImportPrompts            bool              `yaml:"import_prompts" json:"import_prompts"`
	AutoContext              bool              `yaml:"auto_context" json:"auto_context"`
	AutoContextMaxItems      int               `yaml:"auto_context_max_items" json:"auto_context_max_items"`
	AutoContextMaxChars      int               `yaml:"auto_context_max_chars" json:"auto_context_max_chars"`
	HealthCheckIntervalSec   int               `yaml:"health_check_interval_sec" json:"health_check_interval_sec"`
	ReconnectInitialDelaySec int               `yaml:"reconnect_initial_delay_sec" json:"reconnect_initial_delay_sec"`
	ReconnectMaxDelaySec     int               `yaml:"reconnect_max_delay_sec" json:"reconnect_max_delay_sec"`
	ReconnectMaxAttempts     int               `yaml:"reconnect_max_attempts" json:"reconnect_max_attempts"`
	MaxConcurrencyPerServer  int               `yaml:"max_concurrency_per_server" json:"max_concurrency_per_server"`
	AllowedAgents            []string          `yaml:"allowed_agents" json:"allowed_agents"`
	RiskLevel                string            `yaml:"risk_level" json:"risk_level"`
	RequireHITL              bool              `yaml:"require_hitl" json:"require_hitl"`
	TimeoutSec               int               `yaml:"timeout_sec" json:"timeout_sec"`
	RateLimitPerMin          int               `yaml:"rate_limit_per_min" json:"rate_limit_per_min"`
}

type HookConfig struct {
	Event     string  `yaml:"event" json:"event"`
	Command   string  `yaml:"command" json:"command"`
	Matcher   *string `yaml:"matcher" json:"matcher"`
	Timeout   float64 `yaml:"timeout" json:"timeout"`
	Async     bool    `yaml:"async" json:"async"`
	Enabled   bool    `yaml:"enabled" json:"enabled"`
	OnFailure string  `yaml:"on_failure" json:"on_failure"`
}

type PersonaProject struct {
	Name  string `yaml:"name" json:"name"`
	Focus string `yaml:"focus" json:"focus"`
}

type PersonaConfig struct {
	AgentName string           `yaml:"agent_name" json:"agent_name"`
	Identity  string           `yaml:"identity" json:"identity"`
	Tone      string           `yaml:"tone" json:"tone"`
	Projects  []PersonaProject `yaml:"projects" json:"projects"`
}

type Config struct {
	LLMAPIKey string        `yaml:"llm_api_key" json:"llm_api_key"`
	Modules   ModulesConfig `yaml:"modules" json:"modules"`

	LLMModelID          string        `yaml:"llm_model_id" json:"llm_model_id"`
	LLMBaseURL          string        `yaml:"llm_base_url" json:"llm_base_url"`
	LLMTimeout          int           `yaml:"llm_timeout" json:"llm_timeout"`
	ModelToolCalling    *bool         `yaml:"model_tool_calling" json:"model_tool_calling"`
	ModelJSONMode       *bool         `yaml:"model_json_mode" json:"model_json_mode"`
	ModelThinking       *bool         `yaml:"model_thinking" json:"model_thinking"`
	ModelThinkingEffort string        `yaml:"model_thinking_effort" json:"model_thinking_effort"`
	JudgeModelID        string        `yaml:"judge_model_id" json:"judge_model_id"`
	JudgeAPIKey         string        `yaml:"judge_api_key" json:"judge_api_key"`
	JudgeBaseURL        string        `yaml:"judge_base_url" json:"judge_base_url"`
	LLMProviders        []LLMProvider `yaml:"llm_providers" json:"llm_providers"`
	ActiveProvider      string        `yaml:"active_provider" json:"active_provider"`
	ActiveModel         string        `yaml:"active_model" json:"active_model"`
	JudgeModel          string        `yaml:"judge_model" json:"judge_model"`

	TavilyAPIKey string `yaml:"tavily_api_key" json:"tavily_api_key"`

	MaxAgentSteps                int    `yaml:"max_agent_steps" json:"max_agent_steps"`
	SubagentMaxConcurrent        int    `yaml:"subagent_max_concurrent" json:"subagent_max_concurrent"`
	SubagentTimeoutSec           int    `yaml:"subagent_timeout_sec" json:"subagent_timeout_sec"`
	SubagentCollaborationEnabled bool   `yaml:"subagent_collaboration_enabled" json:"subagent_collaboration_enabled"`
	AppendSystemPrompt           string `yaml:"append_system_prompt" json:"append_system_prompt"`

	Hooks               []HookConfig `yaml:"hooks" json:"hooks"`
	HookTrust           string       `yaml:"hook_trust" json:"hook_trust"`
	HooksEnabled        bool         `yaml:"hooks_enabled" json:"hooks_enabled"`
	HITLHooksMayApprove bool         `yaml:"hitl_hooks_may_approve" json:"hitl_hooks_may_approve"`
	HookSchemaCheck     bool         `yaml:"hook_schema_check" json:"hook_schema_check"`
	HooksJournal        bool         `yaml:"hooks_journal" json:"hooks_journal"`
	PluginsAllowCode    bool         `yaml:"plugins_allow_code" json:"plugins_allow_code"`

	EnableContextualRetrieval bool   `yaml:"enable_contextual_retrieval" json:"enable_contextual_retrieval"`
	EnableUserReaction        bool   `yaml:"enable_user_reaction" json:"enable_user_reaction"`
	EnableQueryRewrite        bool   `yaml:"enable_query_rewrite" json:"enable_query_rewrite"`
	EnableMultiQuery          bool   `yaml:"enable_multi_query" json:"enable_multi_query"`
	EnableHyDE                bool   `yaml:"enable_hyde" json:"enable_hyde"`
	HyDEQuestionOnly          bool   `yaml:"hyde_question_only" json:"hyde_question_only"`
	EnableContextExpansion    bool   `yaml:"enable_context_expansion" json:"enable_context_expansion"`
	RAGMultiQueryCount        int    `yaml:"rag_multi_query_count" json:"rag_multi_query_count"`
	RAGContextWindow          int    `yaml:"rag_context_window" json:"rag_context_window"`
	RAGContextMaxChunks       int    `yaml:"rag_context_max_chunks" json:"rag_context_max_chunks"`
	EmbeddingModel            string `yaml:"embedding_model" json:"embedding_model"`
	RerankerModel             string `yaml:"reranker_model" json:"reranker_model"`
	ChromaPersistDir          string `yaml:"chroma_persist_dir" json:"chroma_persist_dir"`
	RAGCatalogDBPath          string `yaml:"rag_catalog_db_path" json:"rag_catalog_db_path"`
	RAGDefaultNamespace       string `yaml:"rag_default_namespace" json:"rag_default_namespace"`
	RAGCollectionPrefix       string `yaml:"rag_collection_prefix" json:"rag_collection_prefix"`

	MemoryDBPath string `yaml:"memory_db_path" json:"memory_db_path"`
	TracesDir    string `yaml:"traces_dir" json:"traces_dir"`

	MaxMemories        int  `yaml:"max_memories" json:"max_memories"`
	MemoryTTLDays      int  `yaml:"memory_ttl_days" json:"memory_ttl_days"`
	MemoryLLMGate      bool `yaml:"memory_llm_gate" json:"memory_llm_gate"`
	TraceRetentionDays int  `yaml:"trace_retention_days" json:"trace_retention_days"`

	MCPEnabled               bool              `yaml:"mcp_enabled" json:"mcp_enabled"`
	MCPStartupTimeout        int               `yaml:"mcp_startup_timeout" json:"mcp_startup_timeout"`
	MCPServers               []MCPServerConfig `yaml:"mcp_servers" json:"mcp_servers"`
	AutocompactBufferTokens  int               `yaml:"autocompact_buffer_tokens" json:"autocompact_buffer_tokens"`
	MemoryIndexSegmentSize   int               `yaml:"memory_index_segment_size" json:"memory_index_segment_size"`
	MemoryIndexMaxTokens     int               `yaml:"memory_index_max_tokens" json:"memory_index_max_tokens"`
	LargeResultThreshold     int               `yaml:"large_result_threshold" json:"large_result_threshold"`
	OffloadEnabled           bool              `yaml:"offload_enabled" json:"offload_enabled"`
	SnipEnabled              bool              `yaml:"snip_enabled" json:"snip_enabled"`
	TimeMicrocompactInterval int               `yaml:"time_microcompact_interval" json:"time_microcompact_interval"`
	PostCompactMaxFiles      int               `yaml:"post_compact_max_files" json:"post_compact_max_files"`
	PostCompactTokenPerFile  int               `yaml:"post_compact_token_per_file" json:"post_compact_token_per_file"`
	PostCompactTokenBudget   int               `yaml:"post_compact_token_budget" json:"post_compact_token_budget"`

	TranscriptEnabled         bool     `yaml:"transcript_enabled" json:"transcript_enabled"`
	ShellEnabled              bool     `yaml:"shell_enabled" json:"shell_enabled"`
	ShellConfirm              bool     `yaml:"shell_confirm" json:"shell_confirm"`
	ShellTimeout              int      `yaml:"shell_timeout" json:"shell_timeout"`
	ShellExecutionBackend     string   `yaml:"shell_execution_backend" json:"shell_execution_backend"`
	ShellExecutionMemoryMB    int      `yaml:"shell_execution_memory_mb" json:"shell_execution_memory_mb"`
	ShellExecutionDockerImage string   `yaml:"shell_execution_docker_image" json:"shell_execution_docker_image"`
	FileReadMaxMB             float64  `yaml:"file_read_max_mb" json:"file_read_max_mb"`
	AllowedPaths              []string `yaml:"allowed_paths" json:"allowed_paths"`
	ShellBlacklist            []string `yaml:"shell_blacklist" json:"shell_blacklist"`

	ExtensionsEnabled         bool     `yaml:"extensions_enabled" json:"extensions_enabled"`
	ExtensionsDirs            []string `yaml:"extensions_dirs" json:"extensions_dirs"`
	PluginsAutoDiscover       bool     `yaml:"plugins_auto_discover" json:"plugins_auto_discover"`
	SkillsDefaultNamespace    string   `yaml:"skills_default_namespace" json:"skills_default_namespace"`
	DefaultSkill              string   `yaml:"default_skill" json:"default_skill"`
	SkillAutoRoute            bool     `yaml:"skill_auto_route" json:"skill_auto_route"`
	SkillAutoRouteLLMFallback bool     `yaml:"skill_auto_route_llm_fallback" json:"skill_auto_route_llm_fallback"`
	SkillAutoRouteMinScore    float64  `yaml:"skill_auto_route_min_score" json:"skill_auto_route_min_score"`
	SkillAutoRouteMargin      float64  `yaml:"skill_auto_route_margin" json:"skill_auto_route_margin"`
	SkillContextTokenRatio    float64  `yaml:"skill_context_token_ratio" json:"skill_context_token_ratio"`
	SkillContextMaxTokens     int      `yaml:"skill_context_max_tokens" json:"skill_context_max_tokens"`

	RuntimeProfile           string `yaml:"runtime_profile" json:"runtime_profile"`
	BudgetSimpleMaxTokens    int    `yaml:"budget_simple_max_tokens" json:"budget_simple_max_tokens"`
	BudgetComplexMaxTokens   int    `yaml:"budget_complex_max_tokens" json:"budget_complex_max_tokens"`
	BudgetHighValueMaxTokens int    `yaml:"budget_high_value_max_tokens" json:"budget_high_value_max_tokens"`
	BudgetExceedStrategy     string `yaml:"budget_exceed_strategy" json:"budget_exceed_strategy"`

	WikiEnabled                 bool    `yaml:"wiki_enabled" json:"wiki_enabled"`
	WikiNamespace               string  `yaml:"wiki_namespace" json:"wiki_namespace"`
	WikiReviewSLAP1Days         int     `yaml:"wiki_review_sla_p1_days" json:"wiki_review_sla_p1_days"`
	WikiReviewSLAP2Days         int     `yaml:"wiki_review_sla_p2_days" json:"wiki_review_sla_p2_days"`
	WikiReviewSLAP3Days         int     `yaml:"wiki_review_sla_p3_days" json:"wiki_review_sla_p3_days"`
	WikiPropagationMaxDepth     int     `yaml:"wiki_propagation_max_depth" json:"wiki_propagation_max_depth"`
	WikiCalibrationRetriggerPct float64 `yaml:"wiki_calibration_retrigger_pct" json:"wiki_calibration_retrigger_pct"`
	WikiJaccardDirectQuote      float64 `yaml:"wiki_jaccard_direct_quote" json:"wiki_jaccard_direct_quote"`
	WikiJaccardParaphrase       float64 `yaml:"wiki_jaccard_paraphrase" json:"wiki_jaccard_paraphrase"`
	WikiCosineParaphrase        float64 `yaml:"wiki_cosine_paraphrase" json:"wiki_cosine_paraphrase"`
	WikiCosineSource            float64 `yaml:"wiki_cosine_source" json:"wiki_cosine_source"`
	WikiDriftThreshold          float64 `yaml:"wiki_drift_threshold" json:"wiki_drift_threshold"`

	Capabilities map[string]any `yaml:"capabilities" json:"capabilities"`
	Persona      PersonaConfig  `yaml:"persona" json:"persona"`
}
