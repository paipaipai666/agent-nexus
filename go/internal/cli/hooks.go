package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"agentnexus/internal/config"
	"agentnexus/internal/hooks"
)

func openHooks() (*hooks.Manager, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	home, _ := config.HomeDir()
	workspace, _ := os.Getwd()
	return hooks.NewManager(cfg, home, workspace), nil
}

func newHooksCommand() *cobra.Command {
	command := &cobra.Command{Use: "hooks", Short: "命令钩子管理"}
	list := &cobra.Command{
		Use:   "list",
		Short: "列出发现的命令钩子。",
		RunE: func(cmd *cobra.Command, args []string) error {
			manager, err := openHooks()
			if err != nil {
				return err
			}
			loaded, errors := manager.Discover(true)
			if len(loaded) == 0 {
				fmt.Println("No hooks discovered")
			}
			for _, item := range loaded {
				trusted := "trusted"
				if !item.Trusted {
					trusted = "UNTRUSTED"
				}
				fmt.Printf("[%s/%s] %s -> %s (%s)\n", item.Source, item.Config.Event, item.Fingerprint[:12], item.Config.Command, trusted)
			}
			for _, message := range errors {
				fmt.Printf("error: %s\n", message)
			}
			return nil
		},
	}
	trust := &cobra.Command{Use: "trust", Short: "管理钩子信任指纹"}
	approve := &cobra.Command{
		Use:   "approve FINGERPRINT",
		Short: "信任一个项目钩子。",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			manager, err := openHooks()
			if err != nil {
				return err
			}
			if err := manager.Approve(args[0]); err != nil {
				return err
			}
			fmt.Printf("✓ Trusted %s\n", args[0])
			return nil
		},
	}
	revoke := &cobra.Command{
		Use:   "revoke FINGERPRINT",
		Short: "撤销项目钩子信任。",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			manager, err := openHooks()
			if err != nil {
				return err
			}
			if err := manager.Revoke(args[0]); err != nil {
				return err
			}
			fmt.Printf("✓ Revoked %s\n", args[0])
			return nil
		},
	}
	journal := &cobra.Command{
		Use:   "journal",
		Short: "显示最近的钩子执行记录。",
		RunE: func(cmd *cobra.Command, args []string) error {
			manager, err := openHooks()
			if err != nil {
				return err
			}
			records := manager.Journal(50)
			if len(records) == 0 {
				fmt.Println("No hook journal entries")
				return nil
			}
			for _, record := range records {
				fmt.Printf("%s %s %s %s %.1fms\n", record.Timestamp, record.Event, record.Hook, record.Outcome, record.DurationMS)
			}
			return nil
		},
	}
	trust.AddCommand(approve, revoke)
	command.AddCommand(list, trust, journal)
	return command
}
