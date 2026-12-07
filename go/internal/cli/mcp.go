package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"agentnexus/internal/config"
	"agentnexus/internal/mcp"
)

func openMCP(start bool) (*mcp.Manager, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	manager := mcp.NewManager(cfg)
	if start {
		manager.Start()
	}
	return manager, nil
}

func newMCPCommand() *cobra.Command {
	command := &cobra.Command{Use: "mcp", Short: "MCP 服务器管理"}
	command.AddCommand(newMCPStatusCommand())
	command.AddCommand(newMCPToolsCommand())
	command.AddCommand(newMCPResourcesCommand())
	command.AddCommand(newMCPPromptsCommand())
	command.AddCommand(newMCPRetryCommand())
	command.AddCommand(newMCPReloadCommand())
	command.AddCommand(newMCPToggleCommand(true))
	command.AddCommand(newMCPToggleCommand(false))
	return command
}

func newMCPStatusCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "显示 MCP 服务器状态。",
		RunE: func(cmd *cobra.Command, args []string) error {
			manager, err := openMCP(true)
			if err != nil {
				return err
			}
			defer manager.Close()
			status := manager.Status()
			fmt.Printf("started=%v servers=%v connected=%v tools=%v\n",
				status["started"], status["server_count"], status["connected_count"], status["total_tools"])
			if servers, ok := status["servers"].([]mcp.ServerState); ok {
				for _, entry := range servers {
					fmt.Printf("  %s [%s] %s tools=%d error=%s\n", entry.Name, entry.Transport, entry.State, len(entry.ToolNames), entry.LastError)
				}
			}
			return nil
		},
	}
}

func newMCPToolsCommand() *cobra.Command {
	var server string
	command := &cobra.Command{
		Use:   "tools",
		Short: "列出 MCP 工具。",
		RunE: func(cmd *cobra.Command, args []string) error {
			manager, err := openMCP(true)
			if err != nil {
				return err
			}
			defer manager.Close()
			entries := manager.ListTools(server)
			if len(entries) == 0 {
				fmt.Println("No MCP tools")
			}
			for _, entry := range entries {
				fmt.Printf("%s (%s) %s\n", entry["tool"], entry["server"], entry["description"])
			}
			return nil
		},
	}
	command.Flags().StringVar(&server, "server", "", "按服务器过滤")
	return command
}

func newMCPResourcesCommand() *cobra.Command {
	var server string
	command := &cobra.Command{
		Use:   "resources",
		Short: "列出 MCP 资源。",
		RunE: func(cmd *cobra.Command, args []string) error {
			manager, err := openMCP(true)
			if err != nil {
				return err
			}
			defer manager.Close()
			for _, entry := range manager.ListResources(server) {
				fmt.Printf("%s resources=%v templates=%v\n", entry["server"], entry["resource_count"], entry["template_count"])
			}
			return nil
		},
	}
	command.Flags().StringVar(&server, "server", "", "按服务器过滤")
	return command
}

func newMCPPromptsCommand() *cobra.Command {
	var server string
	command := &cobra.Command{
		Use:   "prompts",
		Short: "列出 MCP 提示。",
		RunE: func(cmd *cobra.Command, args []string) error {
			manager, err := openMCP(true)
			if err != nil {
				return err
			}
			defer manager.Close()
			for _, entry := range manager.ListPrompts(server) {
				fmt.Printf("%s prompts=%v\n", entry["server"], entry["prompt_count"])
			}
			return nil
		},
	}
	command.Flags().StringVar(&server, "server", "", "按服务器过滤")
	return command
}

func newMCPRetryCommand() *cobra.Command {
	var server string
	command := &cobra.Command{
		Use:   "retry",
		Short: "重试失败的 MCP 服务器。",
		RunE: func(cmd *cobra.Command, args []string) error {
			manager, err := openMCP(false)
			if err != nil {
				return err
			}
			defer manager.Close()
			fmt.Printf("%v\n", manager.Retry(server))
			return nil
		},
	}
	command.Flags().StringVar(&server, "server", "", "按服务器过滤")
	return command
}

func newMCPReloadCommand() *cobra.Command {
	var server string
	command := &cobra.Command{
		Use:   "reload",
		Short: "重新加载 MCP 服务器。",
		RunE: func(cmd *cobra.Command, args []string) error {
			manager, err := openMCP(false)
			if err != nil {
				return err
			}
			defer manager.Close()
			fmt.Printf("%v\n", manager.Reload(server))
			return nil
		},
	}
	command.Flags().StringVar(&server, "server", "", "按服务器过滤")
	return command
}

func newMCPToggleCommand(enable bool) *cobra.Command {
	name := "disable"
	short := "禁用 MCP 服务器。"
	if enable {
		name = "enable"
		short = "启用 MCP 服务器。"
	}
	return &cobra.Command{
		Use:   name + " SERVER",
		Short: short,
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			manager, err := openMCP(false)
			if err != nil {
				return err
			}
			defer manager.Close()
			if err := manager.SetEnabled(args[0], enable); err != nil {
				return err
			}
			fmt.Printf("%s %s\n", map[bool]string{true: "enabled", false: "disabled"}[enable], args[0])
			return nil
		},
	}
}
