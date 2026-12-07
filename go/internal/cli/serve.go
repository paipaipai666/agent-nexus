package cli

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strconv"

	"github.com/spf13/cobra"

	"agentnexus/internal/app"
	"agentnexus/internal/config"
	"agentnexus/internal/server"
)

func newServeCommand() *cobra.Command {
	var port int
	var host string
	var noAuth bool
	command := &cobra.Command{
		Use:   "serve",
		Short: "启动桌面 GUI 的 HTTP/WebSocket API 服务。",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			runtime, err := app.NewRuntime(cfg)
			if err != nil {
				return err
			}
			token := ""
			if !noAuth {
				raw := make([]byte, 32)
				if _, err := rand.Read(raw); err != nil {
					return err
				}
				token = base64.RawURLEncoding.EncodeToString(raw)
			}
			_, _ = runtime.RAG.Catalog.MarkStaleIngestionRuns()
			if runtime.MCP != nil {
				runtime.MCP.Start()
			}
			handler := server.New(runtime, host, port, token)
			httpServer := &http.Server{Addr: net.JoinHostPort(host, strconv.Itoa(port)), Handler: handler.Handler()}
			handler.SetShutdown(func() {
				_ = httpServer.Shutdown(context.Background())
			})
			ready := map[string]any{"status": "ready", "port": port, "auth_token": nil}
			if token != "" {
				ready["auth_token"] = token
			}
			raw, _ := json.Marshal(ready)
			fmt.Println(string(raw))
			if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				runtime.Close()
				return err
			}
			runtime.Close()
			return nil
		},
	}
	command.Flags().IntVar(&port, "port", 18765, "监听端口")
	command.Flags().StringVar(&host, "host", "127.0.0.1", "监听地址")
	command.Flags().BoolVar(&noAuth, "no-auth", false, "关闭 WebSocket 鉴权")
	return command
}
