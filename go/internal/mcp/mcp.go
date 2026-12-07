package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"agentnexus/internal/config"
	"agentnexus/internal/tools"
)

type Tool struct {
	Name        string         `json:"name"`
	RemoteName  string         `json:"remote_name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"input_schema"`
}

type Resource struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

type Prompt struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type ServerState struct {
	Name              string     `json:"name"`
	Transport         string     `json:"transport"`
	State             string     `json:"state"`
	Connected         bool       `json:"connected"`
	ToolNames         []string   `json:"tool_names"`
	ResourceToolNames []string   `json:"resource_tool_names"`
	PromptToolNames   []string   `json:"prompt_tool_names"`
	ResourceCount     int        `json:"resource_count"`
	TemplateCount     int        `json:"resource_template_count"`
	PromptCount       int        `json:"prompt_count"`
	LastError         string     `json:"last_error,omitempty"`
	LastPingAt        *time.Time `json:"last_ping_at"`
	ReconnectAttempts int        `json:"reconnect_attempts"`
}

type server struct {
	cfg          config.MCPServerConfig
	state        string
	lastError    string
	client       *client
	tools        []Tool
	resources    []Resource
	prompts      []Prompt
	lastPing     *time.Time
	disabled     bool
	reconnects   int
	resourceTool []string
	promptTool   []string
}

type Manager struct {
	mu        sync.RWMutex
	cfg       *config.Config
	servers   map[string]*server
	order     []string
	started   bool
	startOnce sync.Once
}

func NewManager(cfg *config.Config) *Manager {
	manager := &Manager{cfg: cfg, servers: map[string]*server{}}
	for _, serverCfg := range cfg.MCPServers {
		manager.servers[serverCfg.Name] = &server{cfg: serverCfg, state: "disconnected", disabled: !serverCfg.Enabled}
		manager.order = append(manager.order, serverCfg.Name)
	}
	return manager
}

func (m *Manager) Start() {
	m.startOnce.Do(func() {
		m.mu.Lock()
		m.started = true
		m.mu.Unlock()
		if m.cfg == nil || !m.cfg.MCPEnabled {
			return
		}
		var wait sync.WaitGroup
		for _, name := range m.order {
			m.mu.RLock()
			entry := m.servers[name]
			m.mu.RUnlock()
			if entry == nil || entry.disabled || !entry.cfg.Enabled {
				continue
			}
			wait.Add(1)
			go func(serverName string) {
				defer wait.Done()
				_ = m.connect(serverName)
			}(name)
		}
		wait.Wait()
	})
}

func (m *Manager) connect(name string) error {
	m.mu.Lock()
	entry := m.servers[name]
	if entry == nil {
		m.mu.Unlock()
		return errors.New("unknown MCP server: " + name)
	}
	entry.state = "connecting"
	entry.lastError = ""
	m.mu.Unlock()
	timeout := time.Duration(15) * time.Second
	if entry.cfg.TimeoutSec > 0 {
		timeout = time.Duration(entry.cfg.TimeoutSec) * time.Second
	}
	transport := strings.ReplaceAll(strings.ToLower(entry.cfg.Transport), "-", "_")
	if transport == "" {
		transport = "stdio"
	}
	var rpcClient *client
	var err error
	if transport == "stdio" {
		rpcClient, err = newStdioClient(entry.cfg, timeout)
	} else if transport == "http" || transport == "streamable_http" {
		rpcClient, err = newHTTPClient(entry.cfg, timeout)
	} else {
		err = errors.New("unsupported MCP transport: " + entry.cfg.Transport)
	}
	if err != nil {
		m.markError(name, err)
		return err
	}
	initialize := map[string]any{
		"protocolVersion": "2024-11-05",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "agentnexus-go", "version": "0.1.0"},
	}
	if _, err := rpcClient.Request("initialize", initialize, timeout); err != nil {
		rpcClient.Close()
		m.markError(name, err)
		return err
	}
	_ = rpcClient.Notify("notifications/initialized", map[string]any{})
	toolList, _ := rpcClient.Request("tools/list", map[string]any{}, timeout)
	resourceList, _ := rpcClient.Request("resources/list", map[string]any{}, timeout)
	promptList, _ := rpcClient.Request("prompts/list", map[string]any{}, timeout)
	parsedTools := parseTools(toolList, entry.cfg)
	resources := parseResources(resourceList)
	prompts := parsePrompts(promptList)
	now := time.Now().UTC()
	m.mu.Lock()
	entry.client = rpcClient
	entry.tools = parsedTools
	entry.resources = resources
	entry.prompts = prompts
	entry.state = "healthy"
	entry.lastPing = &now
	entry.lastError = ""
	for _, tool := range parsedTools {
		entry.resourceTool = appendUnique(entry.resourceTool, localToolName(entry.cfg, tool.RemoteName))
	}
	for _, prompt := range prompts {
		entry.promptTool = appendUnique(entry.promptTool, localToolName(entry.cfg, "prompt__"+prompt.Name))
	}
	m.mu.Unlock()
	return nil
}

func (m *Manager) markError(name string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	entry := m.servers[name]
	if entry == nil {
		return
	}
	entry.state = "disconnected"
	entry.lastError = err.Error()
	entry.reconnects++
}

func parseTools(value any, cfg config.MCPServerConfig) []Tool {
	mapping, _ := value.(map[string]any)
	items, _ := mapping["tools"].([]any)
	out := []Tool{}
	for _, item := range items {
		entry, _ := item.(map[string]any)
		name, _ := entry["name"].(string)
		if name == "" || !includeTool(cfg, name) {
			continue
		}
		description, _ := entry["description"].(string)
		schema, _ := entry["inputSchema"].(map[string]any)
		if schema == nil {
			schema = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		out = append(out, Tool{Name: localToolName(cfg, name), RemoteName: name, Description: description, InputSchema: schema})
	}
	return out
}

func includeTool(cfg config.MCPServerConfig, name string) bool {
	if !cfg.ImportTools {
		return false
	}
	local := localToolName(cfg, name)
	matches := func(pattern string) bool {
		return pattern == name || pattern == local
	}
	for _, excluded := range cfg.ExcludeTools {
		if matches(excluded) {
			return false
		}
	}
	if len(cfg.IncludeTools) == 0 {
		return true
	}
	for _, included := range cfg.IncludeTools {
		if matches(included) {
			return true
		}
	}
	return false
}

func parseResources(value any) []Resource {
	mapping, _ := value.(map[string]any)
	items, _ := mapping["resources"].([]any)
	out := []Resource{}
	for _, item := range items {
		entry, _ := item.(map[string]any)
		uri, _ := entry["uri"].(string)
		name, _ := entry["name"].(string)
		description, _ := entry["description"].(string)
		if uri == "" {
			continue
		}
		out = append(out, Resource{URI: uri, Name: name, Description: description})
	}
	return out
}

func parsePrompts(value any) []Prompt {
	mapping, _ := value.(map[string]any)
	items, _ := mapping["prompts"].([]any)
	out := []Prompt{}
	for _, item := range items {
		entry, _ := item.(map[string]any)
		name, _ := entry["name"].(string)
		if name == "" {
			continue
		}
		description, _ := entry["description"].(string)
		out = append(out, Prompt{Name: name, Description: description})
	}
	return out
}

var sanitizePattern = regexp.MustCompile(`[^a-zA-Z0-9_]+`)

func sanitizeName(value string) string {
	value = sanitizePattern.ReplaceAllString(strings.ToLower(strings.TrimSpace(value)), "_")
	value = strings.Trim(value, "_")
	if value == "" {
		return "tool"
	}
	return value
}

func localToolName(cfg config.MCPServerConfig, remote string) string {
	prefix := cfg.Name
	if cfg.ToolPrefix != nil && *cfg.ToolPrefix != "" {
		prefix = *cfg.ToolPrefix
	}
	return "mcp_" + sanitizeName(prefix) + "__" + sanitizeName(remote)
}

func appendUnique(values []string, value string) []string {
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}

func (m *Manager) Status() map[string]any {
	m.mu.RLock()
	defer m.mu.RUnlock()
	servers := []ServerState{}
	totalTools, totalResources, totalPrompts := 0, 0, 0
	connected := 0
	failures := 0
	for _, name := range m.order {
		entry := m.servers[name]
		if entry == nil || entry.disabled {
			continue
		}
		state := entry.state
		if entry.disabled {
			state = "disconnected"
		}
		if state == "healthy" {
			connected++
		}
		if state != "healthy" && state != "connecting" {
			failures++
		}
		toolNames := []string{}
		for _, tool := range entry.tools {
			toolNames = append(toolNames, tool.Name)
		}
		sort.Strings(toolNames)
		servers = append(servers, ServerState{
			Name: entry.cfg.Name, Transport: entry.cfg.Transport, State: state,
			Connected: state == "healthy", ToolNames: toolNames,
			ResourceToolNames: entry.resourceTool, PromptToolNames: entry.promptTool,
			ResourceCount: len(entry.resources), TemplateCount: 0,
			PromptCount: len(entry.prompts), LastError: entry.lastError,
			LastPingAt: entry.lastPing, ReconnectAttempts: entry.reconnects,
		})
		totalTools += len(entry.tools)
		totalResources += len(entry.resources)
		totalPrompts += len(entry.prompts)
	}
	return map[string]any{
		"started": m.started, "servers": servers, "server_count": len(servers),
		"connected_count": connected, "failure_count": failures,
		"total_tools": totalTools, "total_resources": totalResources, "total_prompts": totalPrompts,
	}
}

func (m *Manager) ListTools(serverName string) []map[string]any {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []map[string]any{}
	for _, name := range m.order {
		entry := m.servers[name]
		if entry == nil || entry.disabled {
			continue
		}
		if serverName != "" && entry.cfg.Name != serverName {
			continue
		}
		for _, tool := range entry.tools {
			out = append(out, map[string]any{
				"server": entry.cfg.Name, "tool": tool.Name, "remote_tool": tool.RemoteName,
				"transport": entry.cfg.Transport, "description": tool.Description,
			})
		}
	}
	return out
}

func (m *Manager) ListResources(serverName string) []map[string]any {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []map[string]any{}
	for _, name := range m.order {
		entry := m.servers[name]
		if entry == nil || entry.disabled || entry.cfg.Name != serverName && serverName != "" {
			continue
		}
		out = append(out, map[string]any{
			"server": entry.cfg.Name, "resource_count": len(entry.resources),
			"template_count": 0, "resource_tool_names": entry.resourceTool,
			"resources": entry.resources,
		})
	}
	return out
}

func (m *Manager) ListPrompts(serverName string) []map[string]any {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []map[string]any{}
	for _, name := range m.order {
		entry := m.servers[name]
		if entry == nil || entry.disabled || entry.cfg.Name != serverName && serverName != "" {
			continue
		}
		out = append(out, map[string]any{
			"server": entry.cfg.Name, "prompt_count": len(entry.prompts),
			"prompt_tool_names": entry.promptTool, "prompts": entry.prompts,
		})
	}
	return out
}

func (m *Manager) Failures() []map[string]any {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []map[string]any{}
	for _, name := range m.order {
		entry := m.servers[name]
		if entry == nil || entry.disabled || entry.state == "healthy" {
			continue
		}
		out = append(out, map[string]any{
			"name": entry.cfg.Name, "state": entry.state, "last_error": entry.lastError,
			"reconnect_attempts": entry.reconnects,
		})
	}
	return out
}

func (m *Manager) Retry(serverName string) map[string]any {
	m.mu.RLock()
	names := m.order
	m.mu.RUnlock()
	results := map[string]any{}
	for _, name := range names {
		if serverName != "" && name != serverName {
			continue
		}
		if err := m.connect(name); err != nil {
			results[name] = map[string]any{"error": err.Error()}
		} else {
			results[name] = map[string]any{"status": "connected"}
		}
	}
	return results
}

func (m *Manager) Reload(serverName string) map[string]any {
	m.mu.RLock()
	names := m.order
	m.mu.RUnlock()
	results := map[string]any{}
	for _, name := range names {
		if serverName != "" && name != serverName {
			continue
		}
		m.mu.Lock()
		if entry := m.servers[name]; entry != nil && entry.client != nil {
			entry.client.Close()
			entry.client = nil
			entry.tools = nil
		}
		m.mu.Unlock()
		if err := m.connect(name); err != nil {
			results[name] = map[string]any{"error": err.Error()}
		} else {
			results[name] = map[string]any{"status": "reloaded"}
		}
	}
	return results
}

func (m *Manager) SetEnabled(serverName string, enabled bool) error {
	m.mu.Lock()
	entry := m.servers[serverName]
	if entry == nil {
		m.mu.Unlock()
		return errors.New("unknown MCP server: " + serverName)
	}
	entry.disabled = !enabled
	entry.cfg.Enabled = enabled
	if !enabled && entry.client != nil {
		entry.client.Close()
		entry.client = nil
		entry.tools = nil
		entry.state = "disconnected"
	}
	m.mu.Unlock()
	if enabled {
		return m.connect(serverName)
	}
	return nil
}

func (m *Manager) AutoContext() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	parts := []string{}
	for _, name := range m.order {
		entry := m.servers[name]
		if entry == nil || entry.disabled || !entry.cfg.AutoContext || entry.state != "healthy" {
			continue
		}
		limit := entry.cfg.AutoContextMaxItems
		if limit <= 0 {
			limit = 20
		}
		lines := []string{}
		resources := entry.resources
		if len(resources) > limit {
			resources = resources[:limit]
		}
		if len(resources) > 0 {
			lines = append(lines, "resources:")
			for _, resource := range resources {
				description := " - " + resource.Name + ": " + resource.URI
				if resource.Description != "" {
					description += " - " + resource.Description
				}
				lines = append(lines, description)
			}
		}
		prompts := entry.prompts
		if len(prompts) > limit {
			prompts = prompts[:limit]
		}
		if len(prompts) > 0 {
			lines = append(lines, "prompts:")
			for _, prompt := range prompts {
				description := " - " + prompt.Name
				if prompt.Description != "" {
					description += ": " + prompt.Description
				}
				lines = append(lines, description)
			}
		}
		if len(lines) > 0 {
			text := "== MCP " + entry.cfg.Name + " capabilities ==\n" + strings.Join(lines, "\n")
			if entry.cfg.AutoContextMaxChars > 0 && len([]rune(text)) > entry.cfg.AutoContextMaxChars {
				text = string([]rune(text)[:entry.cfg.AutoContextMaxChars])
			}
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, "\n\n")
}

func (m *Manager) ResourcesForServer(serverName string) []Resource {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if entry := m.servers[serverName]; entry != nil {
		return append([]Resource(nil), entry.resources...)
	}
	return []Resource{}
}

func (m *Manager) PromptsForServer(serverName string) []Prompt {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if entry := m.servers[serverName]; entry != nil {
		return append([]Prompt(nil), entry.prompts...)
	}
	return []Prompt{}
}

func (m *Manager) CallTool(serverName, remoteName string, arguments map[string]any) (any, error) {
	m.mu.RLock()
	entry := m.servers[serverName]
	m.mu.RUnlock()
	if entry == nil {
		return nil, errors.New("unknown MCP server: " + serverName)
	}
	m.mu.RLock()
	client := entry.client
	state := entry.state
	timeoutSec := entry.cfg.TimeoutSec
	m.mu.RUnlock()
	if client == nil || state != "healthy" {
		return nil, errors.New("MCP server '" + serverName + "' is not connected")
	}
	timeout := time.Duration(timeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	response, err := client.Request("tools/call", map[string]any{"name": remoteName, "arguments": arguments}, timeout)
	if err != nil {
		return nil, err
	}
	mapping, _ := response.(map[string]any)
	parts := []string{}
	if structured, exists := mapping["structuredContent"]; exists && structured != nil {
		raw, _ := json.Marshal(structured)
		parts = append(parts, string(raw))
	}
	content, _ := mapping["content"].([]any)
	for _, item := range content {
		block, _ := item.(map[string]any)
		if text, ok := block["text"].(string); ok {
			parts = append(parts, text)
			continue
		}
		if resource, ok := block["resource"].(map[string]any); ok {
			if text, ok := resource["text"].(string); ok {
				parts = append(parts, text)
			}
			continue
		}
		if mimeType, ok := block["mimeType"].(string); ok {
			parts = append(parts, "[binary content: "+mimeType+"]")
		}
	}
	result := strings.Join(parts, "\n")
	if isError, _ := mapping["isError"].(bool); isError {
		if result == "" {
			result = "MCP tool returned an error"
		}
		return nil, errors.New(result)
	}
	if result != "" {
		return result, nil
	}
	raw, _ := json.Marshal(mapping)
	return string(raw), nil
}

func (m *Manager) ReadResource(serverName, uri string) (any, error) {
	m.mu.RLock()
	entry := m.servers[serverName]
	m.mu.RUnlock()
	if entry == nil || entry.client == nil {
		return nil, errors.New("MCP server '" + serverName + "' is not connected")
	}
	return entry.client.Request("resources/read", map[string]any{"uri": uri}, 60*time.Second)
}

func (m *Manager) GetPrompt(serverName, promptName string, arguments map[string]any) (any, error) {
	m.mu.RLock()
	entry := m.servers[serverName]
	m.mu.RUnlock()
	if entry == nil || entry.client == nil {
		return nil, errors.New("MCP server '" + serverName + "' is not connected")
	}
	return entry.client.Request("prompts/get", map[string]any{"name": promptName, "arguments": arguments}, 60*time.Second)
}

func (m *Manager) RegisterTools(registry *tools.Registry) {
	m.mu.RLock()
	entries := []struct {
		name      string
		cfg       config.MCPServerConfig
		tools     []Tool
		resources []Resource
		prompts   []Prompt
	}{}
	for _, name := range m.order {
		entry := m.servers[name]
		if entry == nil || entry.disabled || entry.state != "healthy" {
			continue
		}
		entries = append(entries, struct {
			name      string
			cfg       config.MCPServerConfig
			tools     []Tool
			resources []Resource
			prompts   []Prompt
		}{name: entry.cfg.Name, cfg: entry.cfg, tools: entry.tools, resources: entry.resources, prompts: entry.prompts})
	}
	m.mu.RUnlock()
	for _, entry := range entries {
		serverName := entry.name
		for _, tool := range entry.tools {
			meta := tools.ToolMeta{
				Name: tool.Name, Description: tool.Description, ParamSchema: tool.InputSchema,
				AllowedAgents: entry.cfg.AllowedAgents, RiskLevel: tools.RiskLevel(entry.cfg.RiskLevel),
				RequireHITL: entry.cfg.RequireHITL, TimeoutSec: entry.cfg.TimeoutSec,
				RateLimitPerMin: entry.cfg.RateLimitPerMin, AuditEnabled: true,
				SourceType: "mcp", SourceID: serverName, Enabled: true, ConcurrencySafe: true,
			}
			if meta.RiskLevel == "" {
				meta.RiskLevel = tools.RiskMedium
			}
			remoteName := tool.RemoteName
			_ = registry.Register(meta, func(params map[string]any) (any, error) {
				return m.CallTool(serverName, remoteName, params)
			})
		}
		internalMeta := func(name, description string, schema map[string]any) tools.ToolMeta {
			return tools.ToolMeta{
				Name: name, Description: description, ParamSchema: schema,
				AllowedAgents: entry.cfg.AllowedAgents, RiskLevel: tools.RiskMedium,
				RequireHITL: entry.cfg.RequireHITL, TimeoutSec: entry.cfg.TimeoutSec,
				RateLimitPerMin: entry.cfg.RateLimitPerMin, AuditEnabled: true,
				SourceType: "mcp", SourceID: serverName, Enabled: true, ConcurrencySafe: true,
			}
		}
		if len(entry.resources) > 0 {
			_ = registry.Register(internalMeta(
				localToolName(entry.cfg, "list_resources"),
				"[MCP:"+serverName+"] List available MCP resources.",
				map[string]any{"type": "object", "properties": map[string]any{}},
			), func(map[string]any) (any, error) {
				return m.ResourcesForServer(serverName), nil
			})
			_ = registry.Register(internalMeta(
				localToolName(entry.cfg, "read_resource"),
				"[MCP:"+serverName+"] Read an MCP resource by uri.",
				map[string]any{"type": "object", "properties": map[string]any{
					"uri": map[string]any{"type": "string"},
				}, "required": []any{"uri"}},
			), func(params map[string]any) (any, error) {
				uri, _ := params["uri"].(string)
				return m.ReadResource(serverName, uri)
			})
		}
		if len(entry.prompts) > 0 {
			_ = registry.Register(internalMeta(
				localToolName(entry.cfg, "list_prompts"),
				"[MCP:"+serverName+"] List available MCP prompts.",
				map[string]any{"type": "object", "properties": map[string]any{}},
			), func(map[string]any) (any, error) {
				return m.PromptsForServer(serverName), nil
			})
			_ = registry.Register(internalMeta(
				localToolName(entry.cfg, "get_prompt"),
				"[MCP:"+serverName+"] Get an MCP prompt by name and optional arguments.",
				map[string]any{"type": "object", "properties": map[string]any{
					"name":      map[string]any{"type": "string"},
					"arguments": map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}},
				}, "required": []any{"name"}},
			), func(params map[string]any) (any, error) {
				name, _ := params["name"].(string)
				arguments, _ := params["arguments"].(map[string]any)
				return m.GetPrompt(serverName, name, arguments)
			})
		}
	}
}

func (m *Manager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, entry := range m.servers {
		if entry.client != nil {
			entry.client.Close()
			entry.client = nil
		}
	}
}

type client struct {
	writeMu   sync.Mutex
	nextID    int
	pending   map[int]chan rpcResponse
	mu        sync.Mutex
	timeout   time.Duration
	transport string
	stdio     *stdioTransport
	http      *httpTransport
	closed    bool
}

type rpcResponse struct {
	ID     int             `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

type stdioTransport struct {
	command *exec.Cmd
	stdin   io.WriteCloser
	stdout  io.ReadCloser
}

type httpTransport struct {
	url       string
	headers   map[string]string
	sessionID string
	client    *http.Client
}

func newStdioClient(cfg config.MCPServerConfig, timeout time.Duration) (*client, error) {
	if cfg.Command == nil || *cfg.Command == "" {
		return nil, errors.New("stdio MCP server requires a command")
	}
	command := exec.Command(*cfg.Command, cfg.Args...)
	if cfg.Cwd != nil && *cfg.Cwd != "" {
		command.Dir = *cfg.Cwd
	}
	command.Env = os.Environ()
	for key, value := range cfg.Env {
		command.Env = append(command.Env, key+"="+value)
	}
	stdin, err := command.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := command.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, _ := command.StderrPipe()
	if err := command.Start(); err != nil {
		return nil, err
	}
	go io.Copy(io.Discard, stderr)
	rpc := &client{
		nextID: 1, pending: map[int]chan rpcResponse{}, timeout: timeout,
		transport: "stdio", stdio: &stdioTransport{command: command, stdin: stdin, stdout: stdout},
	}
	go rpc.readStdio()
	return rpc, nil
}

func newHTTPClient(cfg config.MCPServerConfig, timeout time.Duration) (*client, error) {
	if cfg.URL == nil || *cfg.URL == "" {
		return nil, errors.New("http MCP server requires a url")
	}
	headers := map[string]string{}
	for key, value := range cfg.Headers {
		headers[key] = value
	}
	return &client{
		nextID: 1, pending: map[int]chan rpcResponse{}, timeout: timeout, transport: "http",
		http: &httpTransport{
			url: *cfg.URL, headers: headers,
			client: &http.Client{Timeout: timeout},
		},
	}, nil
}

func (c *client) readStdio() {
	scanner := bufio.NewScanner(c.stdio.stdout)
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var response rpcResponse
		if err := json.Unmarshal(line, &response); err != nil {
			continue
		}
		c.deliver(response)
	}
	c.failPending(errors.New("MCP stdio connection closed"))
}

func (c *client) deliver(response rpcResponse) {
	c.mu.Lock()
	channel := c.pending[response.ID]
	delete(c.pending, response.ID)
	c.mu.Unlock()
	if channel != nil {
		channel <- response
	}
}

func (c *client) failPending(err error) {
	c.mu.Lock()
	pending := c.pending
	c.pending = map[int]chan rpcResponse{}
	c.closed = true
	c.mu.Unlock()
	for _, channel := range pending {
		channel <- rpcResponse{Error: &struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		}{Code: -32000, Message: err.Error()}}
	}
}

func (c *client) Request(method string, params map[string]any, timeout time.Duration) (any, error) {
	c.writeMu.Lock()
	id := c.nextID
	c.nextID++
	c.writeMu.Unlock()
	request := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		request["params"] = params
	}
	raw, _ := json.Marshal(request)
	if c.transport == "stdio" {
		channel := make(chan rpcResponse, 1)
		c.mu.Lock()
		c.pending[id] = channel
		c.mu.Unlock()
		c.writeMu.Lock()
		_, err := c.stdio.stdin.Write(append(raw, '\n'))
		c.writeMu.Unlock()
		if err != nil {
			return nil, err
		}
		select {
		case response := <-channel:
			if response.Error != nil {
				return nil, errors.New(response.Error.Message)
			}
			var result any
			_ = json.Unmarshal(response.Result, &result)
			return result, nil
		case <-time.After(timeout):
			c.mu.Lock()
			delete(c.pending, id)
			c.mu.Unlock()
			return nil, errors.New("MCP request timed out: " + method)
		}
	}
	response, err := c.httpPost(raw, timeout)
	if err != nil {
		return nil, err
	}
	if response.Error != nil {
		return nil, errors.New(response.Error.Message)
	}
	var result any
	_ = json.Unmarshal(response.Result, &result)
	return result, nil
}

func (c *client) Notify(method string, params map[string]any) error {
	notification := map[string]any{"jsonrpc": "2.0", "method": method}
	if params != nil {
		notification["params"] = params
	}
	raw, _ := json.Marshal(notification)
	if c.transport == "stdio" {
		c.writeMu.Lock()
		defer c.writeMu.Unlock()
		_, err := c.stdio.stdin.Write(append(raw, '\n'))
		return err
	}
	_, err := c.httpPost(raw, 30*time.Second)
	return err
}

func (c *client) httpPost(payload []byte, timeout time.Duration) (rpcResponse, error) {
	request, err := http.NewRequest(http.MethodPost, c.http.url, bytes.NewReader(payload))
	if err != nil {
		return rpcResponse{}, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	for key, value := range c.http.headers {
		request.Header.Set(key, value)
	}
	if c.http.sessionID != "" {
		request.Header.Set("Mcp-Session-Id", c.http.sessionID)
	}
	response, err := c.http.client.Do(request)
	if err != nil {
		return rpcResponse{}, err
	}
	defer response.Body.Close()
	if session := response.Header.Get("Mcp-Session-Id"); session != "" {
		c.http.sessionID = session
	}
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return rpcResponse{}, err
	}
	if strings.Contains(response.Header.Get("Content-Type"), "text/event-stream") {
		for _, line := range strings.Split(string(body), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "data:") {
				body = []byte(strings.TrimSpace(strings.TrimPrefix(line, "data:")))
				break
			}
		}
	}
	var rpcResponseValue rpcResponse
	if err := json.Unmarshal(body, &rpcResponseValue); err != nil {
		return rpcResponse{}, fmt.Errorf("invalid MCP response: %w", err)
	}
	return rpcResponseValue, nil
}

func (c *client) Close() {
	if c.transport == "stdio" && c.stdio != nil {
		_ = c.stdio.stdin.Close()
		if c.stdio.command.Process != nil {
			_ = c.stdio.command.Process.Kill()
		}
		_ = c.stdio.command.Wait()
	}
	c.failPending(errors.New("MCP client closed"))
}

var _ = context.Background
