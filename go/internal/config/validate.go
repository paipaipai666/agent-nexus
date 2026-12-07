package config

import (
	"fmt"
	"strings"
)

var hookEvents = map[string]struct{}{
	"user_prompt_submit": {}, "agent_stop": {}, "permission_request": {}, "notification": {},
	"before_tool_call": {}, "after_tool_call": {}, "on_tool_error": {},
	"before_model_call": {}, "after_model_call": {}, "agent_start": {}, "agent_end": {},
	"before_memory_op": {}, "after_memory_op": {},
	"before_llm_call": {}, "after_llm_call": {},
	"before_ltm_save": {}, "after_ltm_save": {}, "before_ltm_search": {}, "after_ltm_search": {},
	"before_shell_exec": {}, "after_shell_exec": {},
	"before_registry_invoke": {}, "after_registry_invoke": {},
	"before_mcp_connect": {}, "after_mcp_connect": {},
	"before_mcp_call_tool": {}, "after_mcp_call_tool": {},
	"before_subagent_run": {}, "after_subagent_run": {},
	"before_rag_search": {}, "after_rag_search": {},
	"before_kb_ingest": {}, "after_kb_ingest": {},
	"before_checkpoint": {}, "after_checkpoint": {},
	"before_plugin_load": {}, "after_plugin_load": {},
	"before_app_build": {}, "after_app_build": {},
	"before_compact": {}, "after_compact": {},
	"before_workflow_step": {}, "after_workflow_step": {},
	"before_eval_run": {}, "after_eval_run": {},
}

func (c *Config) Validate() error {
	if err := validateURL("llm_base_url", c.LLMBaseURL); err != nil {
		return err
	}
	if err := validateURL("judge_base_url", c.JudgeBaseURL); err != nil {
		return err
	}
	if !validThinkingEffort(c.ModelThinkingEffort) {
		return fmt.Errorf("不支持的思考强度: %s，可选: none, low, medium, high", c.ModelThinkingEffort)
	}
	if !validShellBackend(c.ShellExecutionBackend) {
		return fmt.Errorf("Unsupported shell execution backend: %s", c.ShellExecutionBackend)
	}

	bounds := []struct {
		name     string
		value    int
		min, max int
	}{
		{"max_agent_steps", c.MaxAgentSteps, 1, 200},
		{"subagent_max_concurrent", c.SubagentMaxConcurrent, 1, 8},
		{"subagent_timeout_sec", c.SubagentTimeoutSec, 1, 0},
		{"rag_multi_query_count", c.RAGMultiQueryCount, 1, 5},
		{"rag_context_window", c.RAGContextWindow, 0, 3},
		{"rag_context_max_chunks", c.RAGContextMaxChunks, 1, 12},
		{"max_memories", c.MaxMemories, 100, 100000},
		{"memory_ttl_days", c.MemoryTTLDays, 7, 365},
		{"trace_retention_days", c.TraceRetentionDays, 1, 365},
		{"mcp_startup_timeout", c.MCPStartupTimeout, 1, 300},
		{"autocompact_buffer_tokens", c.AutocompactBufferTokens, 1000, 100000},
		{"memory_index_segment_size", c.MemoryIndexSegmentSize, 5, 100},
		{"memory_index_max_tokens", c.MemoryIndexMaxTokens, 500, 100000},
		{"large_result_threshold", c.LargeResultThreshold, 1024, 1048576},
		{"time_microcompact_interval", c.TimeMicrocompactInterval, 60, 3600},
		{"post_compact_max_files", c.PostCompactMaxFiles, 1, 100},
		{"post_compact_token_per_file", c.PostCompactTokenPerFile, 500, 50000},
		{"post_compact_token_budget", c.PostCompactTokenBudget, 1000, 200000},
		{"shell_timeout", c.ShellTimeout, 1, 300},
		{"shell_execution_memory_mb", c.ShellExecutionMemoryMB, 64, 8192},
		{"skill_context_max_tokens", c.SkillContextMaxTokens, 200, 50000},
		{"budget_simple_max_tokens", c.BudgetSimpleMaxTokens, 1000, 100000},
		{"budget_complex_max_tokens", c.BudgetComplexMaxTokens, 5000, 500000},
		{"budget_high_value_max_tokens", c.BudgetHighValueMaxTokens, 10000, 2000000},
		{"wiki_review_sla_p1_days", c.WikiReviewSLAP1Days, 1, 90},
		{"wiki_review_sla_p2_days", c.WikiReviewSLAP2Days, 1, 90},
		{"wiki_review_sla_p3_days", c.WikiReviewSLAP3Days, 1, 180},
		{"wiki_propagation_max_depth", c.WikiPropagationMaxDepth, 1, 10},
	}
	for _, bound := range bounds {
		if bound.value < bound.min || (bound.max > 0 && bound.value > bound.max) {
			return boundError(bound.name, bound.value, bound.min, bound.max)
		}
	}
	floatBounds := []struct {
		name     string
		value    float64
		min, max float64
	}{
		{"file_read_max_mb", c.FileReadMaxMB, 1, 100},
		{"skill_auto_route_min_score", c.SkillAutoRouteMinScore, 0.1, 100},
		{"skill_auto_route_margin", c.SkillAutoRouteMargin, 0, 100},
		{"skill_context_token_ratio", c.SkillContextTokenRatio, 0.001, 0.2},
		{"wiki_calibration_retrigger_pct", c.WikiCalibrationRetriggerPct, 0.1, 2.0},
		{"wiki_jaccard_direct_quote", c.WikiJaccardDirectQuote, 0, 1},
		{"wiki_jaccard_paraphrase", c.WikiJaccardParaphrase, 0, 1},
		{"wiki_cosine_paraphrase", c.WikiCosineParaphrase, 0, 1},
		{"wiki_cosine_source", c.WikiCosineSource, 0, 1},
		{"wiki_drift_threshold", c.WikiDriftThreshold, 0, 1},
	}
	for _, bound := range floatBounds {
		if bound.value < bound.min || bound.value > bound.max {
			return fmt.Errorf("%s must be between %v and %v", bound.name, bound.min, bound.max)
		}
	}

	for _, provider := range c.LLMProviders {
		if err := validateURL("base_url", provider.BaseURL); err != nil {
			return err
		}
		if provider.Timeout < 1 {
			return fmt.Errorf("timeout must be greater than 0")
		}
		for _, entry := range provider.Models {
			if entry.Override == nil {
				continue
			}
			if entry.Override.ContextLength != nil && *entry.Override.ContextLength < 1024 {
				return fmt.Errorf("context_length must be >= 1024")
			}
			if entry.Override.MaxOutputTokens != nil && *entry.Override.MaxOutputTokens < 1 {
				return fmt.Errorf("max_output_tokens must be >= 1")
			}
			if entry.Override.InputPriceCNYPerMTok != nil && *entry.Override.InputPriceCNYPerMTok < 0 {
				return fmt.Errorf("input_price_cny_per_mtok must be >= 0")
			}
			if entry.Override.OutputPriceCNYPerMTok != nil && *entry.Override.OutputPriceCNYPerMTok < 0 {
				return fmt.Errorf("output_price_cny_per_mtok must be >= 0")
			}
		}
	}

	for _, server := range c.MCPServers {
		if err := validateMCPServer(server); err != nil {
			return err
		}
	}
	for _, hook := range c.Hooks {
		if err := validateHook(hook); err != nil {
			return err
		}
	}
	return nil
}

func boundError(name string, value, min, max int) error {
	if max > 0 {
		return fmt.Errorf("%s must be between %d and %d", name, min, max)
	}
	return fmt.Errorf("%s must be >= %d", name, min)
}

func validateURL(name, value string) error {
	if value == "" {
		return nil
	}
	if !strings.HasPrefix(value, "http://") && !strings.HasPrefix(value, "https://") {
		return fmt.Errorf("%s 必须以 http:// 或 https:// 开头", name)
	}
	return nil
}

func validThinkingEffort(value string) bool {
	switch value {
	case "none", "low", "medium", "high":
		return true
	default:
		return false
	}
}

func validShellBackend(value string) bool {
	switch value {
	case "auto", "native", "docker", "disabled", "local_unsafe":
		return true
	default:
		return false
	}
}

func validateMCPServer(server MCPServerConfig) error {
	if server.Transport != "stdio" && server.Transport != "streamable_http" {
		return fmt.Errorf("不支持的 MCP transport: %s", server.Transport)
	}
	if server.RiskLevel != "low" && server.RiskLevel != "medium" && server.RiskLevel != "high" {
		return fmt.Errorf("不支持的风险等级: %s", server.RiskLevel)
	}
	if server.URL != nil && *server.URL != "" {
		if err := validateURL("url", *server.URL); err != nil {
			return fmt.Errorf("MCP URL 必须以 http:// 或 https:// 开头: %s", *server.URL)
		}
	}
	if server.Transport == "stdio" && (server.Command == nil || *server.Command == "") {
		return fmt.Errorf("stdio MCP server 必须提供 command")
	}
	if server.Transport == "streamable_http" && (server.URL == nil || *server.URL == "") {
		return fmt.Errorf("Streamable HTTP MCP server 必须提供 url")
	}
	bounds := []struct {
		name     string
		value    int
		min, max int
	}{
		{"auto_context_max_items", server.AutoContextMaxItems, 0, 200},
		{"auto_context_max_chars", server.AutoContextMaxChars, 0, 50000},
		{"health_check_interval_sec", server.HealthCheckIntervalSec, 1, 3600},
		{"reconnect_initial_delay_sec", server.ReconnectInitialDelaySec, 1, 3600},
		{"reconnect_max_delay_sec", server.ReconnectMaxDelaySec, 1, 3600},
		{"reconnect_max_attempts", server.ReconnectMaxAttempts, 0, 1000000},
		{"max_concurrency_per_server", server.MaxConcurrencyPerServer, 1, 100},
		{"timeout_sec", server.TimeoutSec, 1, 600},
		{"rate_limit_per_min", server.RateLimitPerMin, 0, 1000},
	}
	for _, bound := range bounds {
		if bound.value < bound.min || bound.value > bound.max {
			return fmt.Errorf("%s must be between %d and %d", bound.name, bound.min, bound.max)
		}
	}
	return nil
}

func validateHook(hook HookConfig) error {
	if _, ok := hookEvents[hook.Event]; !ok {
		return fmt.Errorf("unknown hook event %q", hook.Event)
	}
	if hook.OnFailure != "warn" && hook.OnFailure != "block" {
		return fmt.Errorf("on_failure must be 'warn' or 'block'")
	}
	interceptable := strings.HasPrefix(hook.Event, "before_") ||
		hook.Event == "user_prompt_submit" ||
		hook.Event == "agent_stop" ||
		hook.Event == "permission_request"
	if hook.OnFailure == "block" && !interceptable {
		return fmt.Errorf("on_failure='block' only makes sense for interceptable events")
	}
	if hook.Timeout <= 0 || hook.Timeout > 600 {
		return fmt.Errorf("timeout must be greater than 0 and at most 600")
	}
	return nil
}
