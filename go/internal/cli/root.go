package cli

import (
	"bufio"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"agentnexus/internal/config"
	"agentnexus/internal/store"
)

const Version = "0.2.17"

var settableKeys = []string{
	"active_model", "autocompact_buffer_tokens", "budget_complex_max_tokens",
	"budget_exceed_strategy", "budget_high_value_max_tokens", "budget_simple_max_tokens",
	"default_skill", "embedding_model", "enable_context_expansion",
	"enable_contextual_retrieval", "enable_hyde", "enable_multi_query",
	"enable_query_rewrite", "file_read_max_mb", "hyde_question_only",
	"judge_api_key", "judge_base_url", "judge_model", "judge_model_id",
	"large_result_threshold", "llm_api_key", "llm_base_url", "llm_model_id",
	"llm_timeout", "max_agent_steps", "max_memories", "mcp_enabled",
	"mcp_startup_timeout", "memory_llm_gate", "memory_ttl_days",
	"model_json_mode", "model_thinking", "model_thinking_effort",
	"model_tool_calling", "offload_enabled", "post_compact_max_files",
	"post_compact_token_budget", "post_compact_token_per_file",
	"rag_collection_prefix", "rag_context_max_chunks", "rag_context_window",
	"rag_default_namespace", "rag_multi_query_count", "reranker_model",
	"runtime_profile", "shell_confirm", "shell_enabled",
	"shell_execution_backend", "shell_execution_docker_image",
	"shell_execution_memory_mb", "shell_timeout", "skill_auto_route",
	"skill_auto_route_llm_fallback", "skill_auto_route_margin",
	"skill_auto_route_min_score", "skill_context_max_tokens",
	"skill_context_token_ratio", "skills_default_namespace", "snip_enabled",
	"tavily_api_key", "time_microcompact_interval", "trace_retention_days",
	"transcript_enabled",
}

func NewRootCommand() *cobra.Command {
	root := &cobra.Command{
		Use:           "nexus",
		Short:         "AgentNexus 命令行工具",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.AddCommand(newVersionCommand())
	root.AddCommand(newConfigCommand())
	root.AddCommand(newInitCommand())
	root.AddCommand(newSessionsCommand())
	root.AddCommand(newLogsCommand())
	root.AddCommand(newStatsCommand())
	root.AddCommand(newAuditCommand())
	root.AddCommand(newTUICommand())
	root.AddCommand(newServeCommand())
	root.AddCommand(newKBCommand())
	root.AddCommand(newWikiCommand())
	root.AddCommand(newMemoryCommand())
	root.AddCommand(newSkillCommand())
	root.AddCommand(newHooksCommand())
	root.AddCommand(newMCPCommand())
	root.AddCommand(newEvalCommand())
	root.AddCommand(newHealthCommand())
	root.AddCommand(newAlertsCommand())
	return root
}

func Execute() int {
	if handled, code := continueFlag(os.Args[1:]); handled {
		return code
	}
	if err := NewRootCommand().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func continueFlag(args []string) (bool, int) {
	if len(args) == 0 || !strings.HasPrefix(args[0], "--continue") {
		return false, 0
	}
	sessionID := ""
	if strings.HasPrefix(args[0], "--continue=") {
		sessionID = strings.TrimPrefix(args[0], "--continue=")
	}
	if len(args) > 1 {
		fmt.Println("--continue accepts at most one session_id.")
		return true, 2
	}
	if sessionID == "" {
		cfg, err := config.Load()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return true, 1
		}
		workspace, err := os.Getwd()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return true, 1
		}
		memory, err := store.OpenMemory(cfg.MemoryDBPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return true, 1
		}
		sessionID, err = memory.FindLatestSession(workspace)
		memory.Close()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return true, 1
		}
		if sessionID == "" {
			fmt.Fprintln(os.Stderr, "No previous sessions found in this directory.")
			return true, 1
		}
	}
	if cfg, err := config.Load(); err == nil {
		if workspace, err := os.Getwd(); err == nil {
			if memory, err := store.OpenMemory(cfg.MemoryDBPath); err == nil {
				belongs, _ := memory.SessionBelongsToWorkspace(sessionID, workspace)
				memory.Close()
				if !belongs {
					fmt.Fprintf(os.Stderr, "Session not found in this directory: %s\n", sessionID)
					return true, 1
				}
			}
		}
	}
	if err := runTUI(sessionID); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return true, 1
	}
	return true, 0
}

func newVersionCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "显示版本。",
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Printf("AgentNexus v%s\n", Version)
		},
	}
}

func newConfigCommand() *cobra.Command {
	var setKey string
	var setValue string
	command := &cobra.Command{
		Use:   "config [key] [value]",
		Short: "查看或修改配置。",
		Args:  cobra.MaximumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			dir, err := config.ConfigDir()
			if err != nil {
				return err
			}
			configPath := dir + string(os.PathSeparator) + "config.yaml"
			if len(args) > 0 && setKey == "" {
				setKey = args[0]
				if len(args) > 1 {
					setValue = args[1]
				}
			}
			if setKey != "" {
				return setConfigValue(setKey, setValue, configPath)
			}
			return showConfig(cfg, configPath)
		},
	}
	command.Flags().StringVarP(&setKey, "set", "s", "", "设置配置项（旧式用法）")
	command.Flags().StringVarP(&setValue, "value", "v", "", "配置值（旧式用法）")
	return command
}

func setConfigValue(key, value, configPath string) error {
	valid := false
	for _, candidate := range settableKeys {
		if candidate == key {
			valid = true
			break
		}
	}
	if !valid {
		fmt.Printf("Invalid config key: %s\n", key)
		fmt.Printf("Available keys: %s\n", strings.Join(settableKeys, ", "))
		return nil
	}
	if value == "" {
		fmt.Println("Please provide a value with --value / -v")
		fmt.Println("Example: nexus config --set llm_model_id --value deepseek/deepseek-chat")
		return nil
	}
	data, err := config.LoadYAML(configPath)
	if err != nil {
		return err
	}
	data[key] = value
	if err := config.WriteYAML(configPath, data); err != nil {
		return err
	}
	fmt.Printf("Saved %s = %s\n", key, value)
	fmt.Printf("Config file: %s\n", configPath)
	return nil
}

func showConfig(cfg *config.Config, configPath string) error {
	yamlData, err := config.LoadYAML(configPath)
	if err != nil {
		return err
	}
	rows := configRows(cfg)
	width := len("Key")
	for _, row := range rows {
		if len(row.key) > width {
			width = len(row.key)
		}
	}
	fmt.Println("AgentNexus Configuration")
	fmt.Printf("%-*s  %s\n", width, "Key", "Value  Source")
	for _, row := range rows {
		source := "default"
		env := "AGENTNEXUS_" + strings.ToUpper(row.key)
		if _, exists := os.LookupEnv(env); exists {
			source = "env"
		} else if _, exists := yamlData[row.key]; exists {
			source = "config.yaml"
		}
		fmt.Printf("%-*s  %s  %s\n", width, row.key, row.value, source)
	}
	fmt.Printf("Config file: %s\n", configPath)
	return nil
}

type configRow struct {
	key   string
	value string
}

func configRows(cfg *config.Config) []configRow {
	value := reflect.ValueOf(cfg).Elem()
	typ := value.Type()
	rows := make([]configRow, 0, typ.NumField())
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		name := strings.Split(field.Tag.Get("yaml"), ",")[0]
		if name == "" || name == "-" {
			continue
		}
		if name == "capabilities" || name == "persona" {
			continue
		}
		rows = append(rows, configRow{key: name, value: displayValue(value.Field(i), name)})
	}
	return rows
}

func displayValue(value reflect.Value, name string) string {
	if strings.Contains(name, "api_key") {
		raw := value.String()
		if raw == "" {
			return "(not set)"
		}
		if len(raw) > 7 {
			return raw[:3] + "****" + raw[len(raw)-4:]
		}
		return "****"
	}
	for value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return "None"
		}
		value = value.Elem()
	}
	switch value.Kind() {
	case reflect.String:
		if value.String() == "" {
			return "(not set)"
		}
		return value.String()
	case reflect.Bool:
		if value.Bool() {
			return "True"
		}
		return "False"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(value.Int(), 10)
	case reflect.Float32, reflect.Float64:
		return strconv.FormatFloat(value.Float(), 'f', -1, 64)
	case reflect.Slice:
		if value.Len() == 0 {
			return "[]"
		}
		items := make([]string, 0, value.Len())
		for i := 0; i < value.Len(); i++ {
			items = append(items, displayValue(value.Index(i), ""))
		}
		return "[" + strings.Join(items, ", ") + "]"
	case reflect.Map:
		if value.Len() == 0 {
			return "{}"
		}
		keys := make([]string, 0, value.Len())
		for _, key := range value.MapKeys() {
			keys = append(keys, key.String())
		}
		sort.Strings(keys)
		items := make([]string, 0, len(keys))
		for _, key := range keys {
			items = append(items, key+": "+displayValue(value.MapIndex(reflect.ValueOf(key)), ""))
		}
		return "{" + strings.Join(items, ", ") + "}"
	case reflect.Struct:
		if name == "persona" {
			return "PersonaConfig"
		}
		return "{}"
	default:
		return fmt.Sprint(value.Interface())
	}
}

func newInitCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "init",
		Short: "首次初始化向导。",
		RunE: func(cmd *cobra.Command, args []string) error {
			reader := bufio.NewReader(os.Stdin)
			apiKey := promptRequired(reader, "LLM API Key (required): ", "API Key cannot be empty", "")
			model := promptRequired(reader, "LLM Model (required, e.g. deepseek-v4-flash): ", "Model cannot be empty", "")
			baseURL := promptRequired(reader, "LLM Base URL (required, e.g. https://api.example.com): ", "Base URL cannot be empty", "http")
			dir, err := config.ConfigDir()
			if err != nil {
				return err
			}
			configPath := dir + string(os.PathSeparator) + "config.yaml"
			data, err := config.LoadYAML(configPath)
			if err != nil {
				return err
			}
			data["llm_api_key"] = apiKey
			data["llm_model_id"] = model
			data["llm_base_url"] = baseURL
			if err := config.WriteYAML(configPath, data); err != nil {
				return err
			}
			fmt.Println()
			fmt.Println("Configuration complete! Try: nexus run 'hello'")
			fmt.Printf("Config file: %s\n", configPath)
			return nil
		},
	}
}

func promptRequired(reader *bufio.Reader, prompt, emptyMessage, requirement string) string {
	for {
		fmt.Print(prompt)
		line, _ := reader.ReadString('\n')
		value := strings.TrimSpace(line)
		if value == "" {
			fmt.Println(emptyMessage)
			continue
		}
		if requirement == "http" && !strings.HasPrefix(value, "http://") && !strings.HasPrefix(value, "https://") {
			fmt.Println("Base URL must start with http(s)://")
			continue
		}
		return value
	}
}
