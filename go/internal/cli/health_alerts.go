package cli

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"agentnexus/internal/app"
	"agentnexus/internal/config"
	"agentnexus/internal/observability"
)

func newHealthCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "health",
		Short: "运行系统健康检查。",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			runtime, err := app.NewRuntime(cfg)
			if err != nil {
				return err
			}
			defer runtime.Close()
			health, ok := runtime.Health()
			fmt.Printf("Overall: %s\n\n", health["status"])
			if checks, ok := health["checks"].(map[string]any); ok {
				for name, raw := range checks {
					check, _ := raw.(map[string]any)
					fmt.Printf("  %s: %v", name, check["status"])
					if model, ok := check["model"].(string); ok && model != "" {
						fmt.Printf(" (%s)", model)
					}
					if detail, ok := check["detail"].(string); ok && detail != "" {
						fmt.Printf(" — %s", detail)
					}
					fmt.Println()
				}
			}
			_ = ok
			return nil
		},
	}
}

func newAlertsCommand() *cobra.Command {
	var days int
	var severity string
	command := &cobra.Command{
		Use:   "alerts",
		Short: "显示告警历史。",
		RunE: func(cmd *cobra.Command, args []string) error {
			home, err := config.HomeDir()
			if err != nil {
				return err
			}
			alerts := observability.ReadAlerts(home, days, severity)
			if len(alerts) == 0 {
				fmt.Printf("No alerts in the last %d days\n", days)
				return nil
			}
			for _, alert := range alerts {
				stamp := time.Unix(int64(alert.Timestamp), 0).Format("2006-01-02 15:04")
				fmt.Printf("%s [%s] %s: %s\n", stamp, alert.Severity, alert.AlertType, alert.Message)
			}
			return nil
		},
	}
	command.Flags().IntVarP(&days, "days", "d", 7, "显示最近 N 天的告警")
	command.Flags().StringVarP(&severity, "severity", "s", "", "按级别过滤：info/warning/critical")
	return command
}
