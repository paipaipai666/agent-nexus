package capabilities

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"agentnexus/internal/config"
)

var capabilityKinds = []string{"tools", "skills", "mcp"}

type State struct {
	Enabled          bool   `json:"enabled"`
	Generation       int    `json:"generation"`
	LoadedGeneration int    `json:"loaded_generation"`
	LastError        string `json:"last_error"`
}

type RuntimeHooks struct {
	ReloadTools  func() error
	UnloadTools  func() error
	ReloadSkills func() error
	UnloadSkills func() error
	ReloadMCP    func() error
	UnloadMCP    func() error
}

type Runtime struct {
	mu           sync.Mutex
	Path         string
	States       map[string]State
	SkillEnabled map[string]bool
	MCPEnabled   map[string]bool
	Hooks        RuntimeHooks
}

func NewRuntime(home string, raw map[string]any) *Runtime {
	runtime := &Runtime{
		Path: filepath.Join(home, "config.yaml"), States: map[string]State{},
		SkillEnabled: map[string]bool{}, MCPEnabled: map[string]bool{},
	}
	states, _ := raw["states"].(map[string]any)
	for _, kind := range capabilityKinds {
		state := State{Enabled: kind != "mcp", LoadedGeneration: -1}
		if entry, ok := states[kind].(map[string]any); ok {
			if enabled, ok := entry["enabled"].(bool); ok {
				state.Enabled = enabled
			}
			state.Generation = intFrom(entry["generation"])
			if loaded, exists := entry["loaded_generation"]; exists {
				state.LoadedGeneration = intFrom(loaded)
			}
			if lastError, ok := entry["last_error"].(string); ok {
				state.LastError = lastError
			}
		}
		runtime.States[kind] = state
	}
	if skills, ok := raw["skills"].(map[string]any); ok {
		for name, value := range skills {
			if enabled, ok := value.(bool); ok {
				runtime.SkillEnabled[name] = enabled
			}
		}
	}
	if servers, ok := raw["mcp_servers"].(map[string]any); ok {
		for name, value := range servers {
			if enabled, ok := value.(bool); ok {
				runtime.MCPEnabled[name] = enabled
			}
		}
	}
	return runtime
}

func intFrom(value any) int {
	switch typed := value.(type) {
	case float64:
		return int(typed)
	case int:
		return typed
	case int64:
		return int(typed)
	default:
		return 0
	}
}

func (r *Runtime) Snapshot() map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	states := map[string]State{}
	for kind, state := range r.States {
		states[kind] = state
	}
	skills := map[string]bool{}
	for name, enabled := range r.SkillEnabled {
		skills[name] = enabled
	}
	servers := map[string]bool{}
	for name, enabled := range r.MCPEnabled {
		servers[name] = enabled
	}
	return map[string]any{"states": states, "skills": skills, "mcp_servers": servers}
}

func (r *Runtime) Reload(kind string) map[string]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	kinds := capabilityKinds
	if kind != "" {
		kinds = []string{normalizeKind(kind)}
	}
	results := map[string]string{}
	for _, item := range kinds {
		state := r.States[item]
		state.Generation++
		r.States[item] = state
		results[item] = r.reloadLocked(item)
	}
	r.persistLocked()
	return results
}

func (r *Runtime) RefreshIfStale() map[string]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	results := map[string]string{}
	for _, kind := range capabilityKinds {
		state := r.States[kind]
		if state.Enabled && state.Generation != state.LoadedGeneration {
			results[kind] = r.reloadLocked(kind)
		} else if !state.Enabled && state.LoadedGeneration != -1 {
			results[kind] = r.unloadLocked(kind)
		}
	}
	return results
}

func (r *Runtime) Enable(kind, name string) map[string]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	kind = normalizeKind(kind)
	if name != "" {
		r.setNamedLocked(kind, name, true)
	}
	state := r.States[kind]
	state.Enabled = true
	state.Generation++
	r.States[kind] = state
	r.persistLocked()
	return map[string]string{kind: r.reloadLocked(kind)}
}

func (r *Runtime) Disable(kind, name string) map[string]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	kind = normalizeKind(kind)
	if name != "" {
		r.setNamedLocked(kind, name, false)
		state := r.States[kind]
		state.Generation++
		r.States[kind] = state
		r.persistLocked()
		return map[string]string{kind: r.reloadLocked(kind)}
	}
	state := r.States[kind]
	state.Enabled = false
	state.Generation++
	r.States[kind] = state
	r.persistLocked()
	return map[string]string{kind: r.unloadLocked(kind)}
}

func (r *Runtime) reloadLocked(kind string) string {
	var err error
	switch kind {
	case "tools":
		if r.Hooks.ReloadTools != nil {
			err = r.Hooks.ReloadTools()
		}
	case "skills":
		if r.Hooks.ReloadSkills != nil {
			err = r.Hooks.ReloadSkills()
		}
	case "mcp":
		if r.Hooks.ReloadMCP != nil {
			err = r.Hooks.ReloadMCP()
		}
	}
	state := r.States[kind]
	if err != nil {
		state.LastError = err.Error()
		r.States[kind] = state
		r.persistLocked()
		return "error: " + err.Error()
	}
	state.LoadedGeneration = state.Generation
	state.LastError = ""
	r.States[kind] = state
	r.persistLocked()
	return "reloaded"
}

func (r *Runtime) unloadLocked(kind string) string {
	switch kind {
	case "tools":
		if r.Hooks.UnloadTools != nil {
			_ = r.Hooks.UnloadTools()
		}
	case "skills":
		if r.Hooks.UnloadSkills != nil {
			_ = r.Hooks.UnloadSkills()
		}
	case "mcp":
		if r.Hooks.UnloadMCP != nil {
			_ = r.Hooks.UnloadMCP()
		}
	}
	state := r.States[kind]
	state.LoadedGeneration = -1
	r.States[kind] = state
	r.persistLocked()
	return "unloaded"
}

func (r *Runtime) setNamedLocked(kind, name string, enabled bool) {
	if kind == "skills" {
		r.SkillEnabled[name] = enabled
	} else if kind == "mcp" {
		r.MCPEnabled[name] = enabled
	}
}

func normalizeKind(kind string) string {
	switch kind {
	case "tools", "skills", "mcp":
		return kind
	default:
		return kind
	}
}

func (r *Runtime) persistLocked() {
	if r.Path == "" {
		return
	}
	if _, err := os.Stat(r.Path); err != nil {
		return
	}
	data, err := config.LoadYAML(r.Path)
	if err != nil {
		return
	}
	capabilities, _ := data["capabilities"].(map[string]any)
	if capabilities == nil {
		capabilities = map[string]any{}
	}
	states := map[string]any{}
	for kind, state := range r.States {
		states[kind] = map[string]any{
			"enabled": state.Enabled, "generation": state.Generation,
			"loaded_generation": state.LoadedGeneration, "last_error": state.LastError,
		}
	}
	capabilities["states"] = states
	if len(r.SkillEnabled) > 0 {
		skills := map[string]any{}
		for name, enabled := range r.SkillEnabled {
			skills[name] = enabled
		}
		capabilities["skills"] = skills
	}
	if len(r.MCPEnabled) > 0 {
		servers := map[string]any{}
		for name, enabled := range r.MCPEnabled {
			servers[name] = enabled
		}
		capabilities["mcp_servers"] = servers
	}
	data["capabilities"] = capabilities
	_ = config.WriteYAML(r.Path, data)
}

func (r *Runtime) String() string {
	return fmt.Sprintf("capability runtime (%d kinds)", len(r.States))
}
