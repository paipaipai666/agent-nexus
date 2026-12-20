package cli

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"

	"github.com/spf13/cobra"

	"agentnexus/internal/app"
	"agentnexus/internal/config"
	"agentnexus/internal/server"
)

func listenBackend(host string, port int) (net.Listener, int, error) {
	listener, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return nil, 0, err
	}
	return listener, listener.Addr().(*net.TCPAddr).Port, nil
}

func shutdownOnEOF(parent io.Reader, server *http.Server) {
	_, _ = io.Copy(io.Discard, parent)
	_ = server.Shutdown(context.Background())
}

func newServeCommand() *cobra.Command {
	var port int
	var host string
	var noAuth, exitOnEOF bool
	command := &cobra.Command{
		Use:   "serve",
		Short: "启动桌面 GUI 的 HTTP/WebSocket API 服务。",
		RunE: func(cmd *cobra.Command, args []string) error {
			listener, boundPort, err := listenBackend(host, port)
			if err != nil {
				return err
			}
			defer listener.Close()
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
			if runtime.MCP != nil {
				runtime.MCP.Start()
			}
			handler := server.New(runtime, host, boundPort, token)
			httpServer := &http.Server{Addr: listener.Addr().String(), Handler: handler.Handler()}
			if exitOnEOF {
				go shutdownOnEOF(cmd.InOrStdin(), httpServer)
			}
			handler.SetShutdown(func() {
				_ = httpServer.Shutdown(context.Background())
			})
			ready := map[string]any{"status": "ready", "port": boundPort, "auth_token": nil}
			if token != "" {
				ready["auth_token"] = token
			}
			raw, _ := json.Marshal(ready)
			fmt.Println(string(raw))
			if err := httpServer.Serve(listener); err != nil && err != http.ErrServerClosed {
				runtime.Close()
				return err
			}
			runtime.Close()
			return nil
		},
	}
	command.Flags().BoolVar(&exitOnEOF, "exit-on-stdin-close", false, "父进程关闭输入管道后退出")
	command.Flags().IntVar(&port, "port", 18765, "监听端口")
	command.Flags().StringVar(&host, "host", "127.0.0.1", "监听地址")
	command.Flags().BoolVar(&noAuth, "no-auth", false, "关闭 WebSocket 鉴权")
	return command
}
