package config

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

func Load() (*Config, error) {
	dir, err := ConfigDir()
	if err != nil {
		return nil, err
	}
	data, err := LoadYAML(filepath.Join(dir, "config.yaml"))
	if err != nil {
		return nil, err
	}
	cfg, err := FromMap(data, dir)
	if err != nil {
		return nil, err
	}
	applyEnv(cfg, data)
	if err := cfg.Finalize(dir); err != nil {
		return nil, err
	}
	return cfg, nil
}

func LoadYAML(path string) (map[string]any, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]any{}, nil
		}
		return nil, err
	}
	var data map[string]any
	if err := yaml.Unmarshal(raw, &data); err != nil {
		return nil, err
	}
	if data == nil {
		data = map[string]any{}
	}
	return data, nil
}

func FromMap(data map[string]any, dir string) (*Config, error) {
	cfg := Default()
	coerceScalars(data, reflect.TypeOf(cfg))
	if err := decode(data, &cfg); err != nil {
		return nil, err
	}
	modules, _ := data["modules"].(map[string]any)
	_, wikiExplicit := modules["wiki"]
	if !wikiExplicit {
		cfg.Modules.Wiki.Enabled = cfg.WikiEnabled
	}
	cfg.WikiEnabled = cfg.Modules.Wiki.Enabled
	return &cfg, nil
}

func (c *Config) Finalize(dir string) error {
	if err := c.normalize(); err != nil {
		return err
	}
	paths := DefaultPaths(dir)
	if c.ChromaPersistDir == "" {
		c.ChromaPersistDir = paths["chroma_persist_dir"]
	}
	if c.MemoryDBPath == "" {
		c.MemoryDBPath = paths["memory_db_path"]
	}
	if c.TracesDir == "" {
		c.TracesDir = paths["traces_dir"]
	}
	if c.RAGCatalogDBPath == "" {
		c.RAGCatalogDBPath = paths["rag_catalog_db_path"]
	}
	return c.Validate()
}

func decode(data map[string]any, target any) error {
	raw, err := yaml.Marshal(data)
	if err != nil {
		return err
	}
	return yaml.Unmarshal(raw, target)
}

func applyEnv(cfg *Config, yamlData map[string]any) {
	prefix := "AGENTNEXUS_"
	for _, entry := range os.Environ() {
		name, value, found := strings.Cut(entry, "=")
		if !found || !strings.HasPrefix(name, prefix) {
			continue
		}
		path := strings.Split(strings.TrimPrefix(name, prefix), "__")
		if len(path) != 1 || path[0] == "" {
			continue
		}
		root := strings.ToLower(path[0])
		if _, exists := yamlData[root]; exists {
			continue
		}
		target := reflect.ValueOf(cfg).Elem()
		if err := setEnvPath(target, []string{root}, value); err != nil {
			continue
		}
	}
}

func setEnvPath(value reflect.Value, path []string, raw string) error {
	for value.Kind() == reflect.Pointer {
		if value.IsNil() {
			value.Set(reflect.New(value.Type().Elem()))
		}
		value = value.Elem()
	}
	if len(path) == 0 {
		return setScalar(value, raw)
	}
	switch value.Kind() {
	case reflect.Struct:
		field, ok := fieldByTag(value, path[0])
		if !ok {
			return fmt.Errorf("unknown setting %s", path[0])
		}
		return setEnvPath(field, path[1:], raw)
	case reflect.Slice:
		index, err := strconv.Atoi(path[0])
		if err != nil {
			return err
		}
		for value.Len() <= index {
			value.Set(reflect.Append(value, reflect.New(value.Type().Elem()).Elem()))
		}
		return setEnvPath(value.Index(index), path[1:], raw)
	case reflect.Map:
		if len(path) != 1 {
			return fmt.Errorf("nested map key %s", path[0])
		}
		if value.IsNil() {
			value.Set(reflect.MakeMap(value.Type()))
		}
		key := reflect.ValueOf(path[0]).Convert(value.Type().Key())
		current := value.MapIndex(key)
		var item reflect.Value
		if current.IsValid() {
			item = current
		} else {
			item = reflect.New(value.Type().Elem()).Elem()
		}
		if err := setScalar(item, raw); err != nil {
			return err
		}
		value.SetMapIndex(key, item)
		return nil
	default:
		return setScalar(value, raw)
	}
}

func fieldByTag(value reflect.Value, tag string) (reflect.Value, bool) {
	typ := value.Type()
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		name := strings.Split(field.Tag.Get("yaml"), ",")[0]
		if name == tag || (name == "" && strings.EqualFold(field.Name, tag)) {
			return value.Field(i), true
		}
	}
	return reflect.Value{}, false
}

func setScalar(value reflect.Value, raw string) error {
	for value.Kind() == reflect.Pointer {
		if value.IsNil() {
			value.Set(reflect.New(value.Type().Elem()))
		}
		value = value.Elem()
	}
	switch value.Kind() {
	case reflect.String:
		value.SetString(raw)
		return nil
	case reflect.Bool:
		parsed, ok := parseBool(raw)
		if !ok {
			return fmt.Errorf("invalid bool %q", raw)
		}
		value.SetBool(parsed)
		return nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		parsed, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if err != nil {
			return err
		}
		value.SetInt(parsed)
		return nil
	case reflect.Float32, reflect.Float64:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
		if err != nil {
			return err
		}
		value.SetFloat(parsed)
		return nil
	case reflect.Slice, reflect.Map, reflect.Struct:
		holder := reflect.New(value.Type())
		if err := yaml.Unmarshal([]byte(raw), holder.Interface()); err != nil {
			return err
		}
		value.Set(holder.Elem())
		return nil
	default:
		return fmt.Errorf("unsupported setting kind %s", value.Kind())
	}
}

func parseBool(raw string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "true", "1", "yes", "on", "t", "y":
		return true, true
	case "false", "0", "no", "off", "f", "n":
		return false, true
	default:
		return false, false
	}
}

func (c *Config) normalize() error {
	c.ModelThinkingEffort = normalizeThinkingEffort(c.ModelThinkingEffort)
	backend := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(c.ShellExecutionBackend)), "-", "_")
	if backend == "" {
		backend = "auto"
	}
	c.ShellExecutionBackend = backend

	c.LLMBaseURL = strings.TrimRight(c.LLMBaseURL, "/")
	c.JudgeBaseURL = strings.TrimRight(c.JudgeBaseURL, "/")

	if c.Capabilities == nil {
		c.Capabilities = map[string]any{}
	}
	for _, key := range []string{"mcp_servers", "plugins", "skills", "tools", "states"} {
		if _, exists := c.Capabilities[key]; !exists {
			c.Capabilities[key] = map[string]any{}
		}
	}
	for index := range c.Hooks {
		if c.Hooks[index].Timeout == 0 {
			c.Hooks[index].Timeout = 10
		}
	}
	for index := range c.Persona.Projects {
		if c.Persona.Projects[index].Focus == "" {
			c.Persona.Projects[index].Focus = "进行中"
		}
	}
	for index := range c.MCPServers {
		if err := normalizeMCPServer(&c.MCPServers[index]); err != nil {
			return err
		}
	}

	if len(c.LLMProviders) == 0 && c.LLMModelID != "" {
		c.LLMProviders = []LLMProvider{{
			Name:    "default",
			Models:  []ModelEntry{{ModelID: c.LLMModelID}},
			BaseURL: c.LLMBaseURL,
			APIKey:  c.LLMAPIKey,
			Timeout: c.LLMTimeout,
		}}
	}
	if c.ActiveModel == "" && c.ActiveProvider != "" {
		for _, provider := range c.LLMProviders {
			if provider.Name == c.ActiveProvider && len(provider.Models) > 0 {
				c.ActiveModel = provider.Name + "/" + provider.Models[0].ModelID
				break
			}
		}
	}
	if c.ActiveModel == "" && len(c.LLMProviders) == 1 &&
		c.LLMProviders[0].Name == "default" && len(c.LLMProviders[0].Models) > 0 {
		c.ActiveModel = "default/" + c.LLMProviders[0].Models[0].ModelID
	}
	return nil
}

func normalizeThinkingEffort(value string) string {
	normalized := strings.ToLower(strings.TrimSpace(value))
	if normalized == "" {
		return "medium"
	}
	return normalized
}

func normalizeMCPServer(server *MCPServerConfig) error {
	server.Transport = strings.ReplaceAll(strings.ToLower(strings.TrimSpace(server.Transport)), "-", "_")
	if server.Transport == "" {
		server.Transport = "stdio"
	}
	if server.Transport == "http" {
		server.Transport = "streamable_http"
	}
	server.RiskLevel = strings.ToLower(strings.TrimSpace(server.RiskLevel))
	if server.RiskLevel == "" {
		server.RiskLevel = "medium"
	}
	if server.URL != nil {
		trimmed := strings.TrimRight(*server.URL, "/")
		server.URL = &trimmed
	}
	if server.TimeoutSec == 0 {
		server.TimeoutSec = 60
	}
	if server.MaxConcurrencyPerServer == 0 {
		server.MaxConcurrencyPerServer = 4
	}
	if server.AutoContextMaxItems == 0 {
		server.AutoContextMaxItems = 20
	}
	return nil
}

func (c *Config) ResolveActiveModel() *ResolvedModel {
	if c.ActiveModel != "" {
		if provider, entry, ok := c.FindModel(c.ActiveModel); ok {
			return &ResolvedModel{
				ModelID:  entry.ModelID,
				BaseURL:  provider.BaseURL,
				APIKey:   provider.APIKey,
				Timeout:  provider.Timeout,
				Provider: provider.Name,
				Entry:    entry,
			}
		}
	}
	if c.ActiveProvider != "" {
		for _, provider := range c.LLMProviders {
			if provider.Name == c.ActiveProvider && len(provider.Models) > 0 {
				return &ResolvedModel{
					ModelID:  provider.Models[0].ModelID,
					BaseURL:  provider.BaseURL,
					APIKey:   provider.APIKey,
					Timeout:  provider.Timeout,
					Provider: provider.Name,
					Entry:    provider.Models[0],
				}
			}
		}
	}
	return nil
}

func (c *Config) ActiveProfile() (string, string, string, int) {
	if resolved := c.ResolveActiveModel(); resolved != nil {
		return resolved.ModelID, resolved.BaseURL, resolved.APIKey, resolved.Timeout
	}
	return c.LLMModelID, c.LLMBaseURL, c.LLMAPIKey, c.LLMTimeout
}

func (c *Config) JudgeProfile() (string, string, string, int) {
	if c.JudgeModel != "" {
		if provider, entry, ok := c.FindModel(c.JudgeModel); ok {
			return entry.ModelID, provider.BaseURL, provider.APIKey, provider.Timeout
		}
	}
	if c.judgeLegacyConfigured() {
		key := c.JudgeAPIKey
		if key == "" {
			key = c.LLMAPIKey
		}
		return c.JudgeModelID, c.JudgeBaseURL, key, c.LLMTimeout
	}
	return c.ActiveProfile()
}

func (c *Config) judgeLegacyConfigured() bool {
	return c.JudgeAPIKey != "" || strings.TrimSpace(c.JudgeModelID) != "" || strings.TrimSpace(c.JudgeBaseURL) != ""
}

func (c *Config) FindModel(selector string) (LLMProvider, ModelEntry, bool) {
	providerName, modelID, found := strings.Cut(selector, "/")
	if !found || providerName == "" || modelID == "" {
		return LLMProvider{}, ModelEntry{}, false
	}
	for _, provider := range c.LLMProviders {
		if provider.Name != providerName {
			continue
		}
		for _, entry := range provider.Models {
			if entry.ModelID == modelID {
				return provider, entry, true
			}
		}
	}
	return LLMProvider{}, ModelEntry{}, false
}

func (c *Config) FindModelOverride(modelID, baseURL string) *ModelEntry {
	target := strings.ToLower(strings.TrimRight(baseURL, "/"))
	for index := range c.LLMProviders {
		provider := &c.LLMProviders[index]
		if strings.ToLower(strings.TrimRight(provider.BaseURL, "/")) != target {
			continue
		}
		for entryIndex := range provider.Models {
			if provider.Models[entryIndex].ModelID == modelID {
				return &provider.Models[entryIndex]
			}
		}
	}
	return nil
}

func (h *HookConfig) UnmarshalYAML(value *yaml.Node) error {
	type plain HookConfig
	defaults := DefaultHook()
	if err := value.Decode((*plain)(&defaults)); err != nil {
		return err
	}
	*h = HookConfig(defaults)
	return nil
}

func (s *ModuleSelection) UnmarshalYAML(value *yaml.Node) error {
	type plain ModuleSelection
	defaults := ModuleSelection{Enabled: true}
	if err := value.Decode((*plain)(&defaults)); err != nil {
		return err
	}
	*s = ModuleSelection(defaults)
	return nil
}

func (p *LLMProvider) UnmarshalYAML(value *yaml.Node) error {
	type plain LLMProvider
	defaults := LLMProvider{Timeout: 60, Models: []ModelEntry{}}
	if err := value.Decode((*plain)(&defaults)); err != nil {
		return err
	}
	if len(defaults.Models) == 0 && defaults.LegacyModelID != "" {
		defaults.Models = []ModelEntry{{ModelID: defaults.LegacyModelID}}
	}
	*p = LLMProvider(defaults)
	return nil
}

func (m *MCPServerConfig) UnmarshalYAML(value *yaml.Node) error {
	type plain MCPServerConfig
	defaults := DefaultMCPServer()
	if err := value.Decode((*plain)(&defaults)); err != nil {
		return err
	}
	*m = MCPServerConfig(defaults)
	return nil
}

func (p *PersonaProject) UnmarshalYAML(value *yaml.Node) error {
	type plain PersonaProject
	defaults := PersonaProject{Focus: "进行中"}
	if err := value.Decode((*plain)(&defaults)); err != nil {
		return err
	}
	*p = PersonaProject(defaults)
	return nil
}
