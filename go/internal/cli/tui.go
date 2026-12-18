package cli

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"agentnexus/internal/app"
	"agentnexus/internal/config"
)

func newTUICommand() *cobra.Command {
	return &cobra.Command{
		Use:   "tui",
		Short: "启动终端聊天界面。",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTUI("")
		},
	}
}

func runTUI(sessionID string) error {
	if interactiveTerminal() {
		return runBubbleTUI(sessionID)
	}
	return runLineTUI(sessionID)
}

func runLineTUI(sessionID string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	workspace, err := os.Getwd()
	if err != nil {
		return err
	}
	runtime, err := app.NewRuntime(cfg)
	if err != nil {
		return err
	}
	defer runtime.Close()
	if runtime.MCP != nil {
		runtime.MCP.Start()
	}
	var session *app.Session
	if sessionID == "" {
		session, err = runtime.CreateSession("", "", workspace)
	} else {
		session, err = runtime.RestoreSession(sessionID, workspace)
	}
	if err != nil {
		return err
	}
	if session.Agent == nil || !session.Agent.Client.IsConfigured() {
		fmt.Println("LLM is not configured. Run `nexus init` first.")
		return nil
	}
	reader := bufio.NewReader(os.Stdin)
	fmt.Printf("AgentNexus session %s. Type /help for commands, /exit to quit.\n", session.ID)
	for {
		fmt.Print("You: ")
		line, readErr := reader.ReadString('\n')
		question := strings.TrimSpace(line)
		if readErr != nil && question == "" {
			fmt.Println()
			return nil
		}
		if question == "" {
			continue
		}
		if question == "/exit" || question == "/quit" {
			return nil
		}
		if strings.HasPrefix(question, "/") {
			next, handled := lineCommand(runtime, session, strings.Fields(question))
			if handled {
				session = next
				continue
			}
		}
		runLineTurn(reader, runtime, session, question)
	}
}

func lineCommand(runtime *app.Runtime, session *app.Session, fields []string) (*app.Session, bool) {
	cmd, args := fields[0], fields[1:]
	if output, handled := sessionCommand(runtime, session, cmd, args); handled {
		fmt.Println(output)
		return session, true
	}
	switch cmd {
	case "/help":
		printTUIHelp()
	case "/session":
		fmt.Printf("%s  workspace=%s\n", session.ID, session.Workspace)
	case "/status":
		fmt.Printf("session=%s plan_mode=%v skill=%s steps=%d input=%d output=%d\n",
			session.ID, session.PlanModeEnabled(), session.SelectedSkill,
			session.Agent.StepCount, session.Agent.TotalUsage.InputTokens, session.Agent.TotalUsage.OutputTokens)
	case "/config":
		cfg := runtime.Settings()
		fmt.Printf("model=%s base_url=%s memory_db=%s traces=%s\n",
			cfg.LLMModelID, cfg.LLMBaseURL, cfg.MemoryDBPath, cfg.TracesDir)
	case "/sessions":
		sessions, _ := runtime.MemoryStore.FindRecentSessions(session.Workspace, 10, "", 0)
		for _, item := range sessions {
			fmt.Printf("%s  %s\n", item.SessionID, item.Preview)
		}
	case "/new", "/resume":
		next, output := switchTUISession(runtime, session, cmd, args)
		fmt.Println(output)
		if next != nil {
			return next, true
		}
	case "/history":
		printLineHistory(session, args)
	case "/clear":
		session.Agent.ConversationContext = ""
		fmt.Println("Conversation context cleared.")
	case "/skills":
		for _, entry := range runtime.Skills.Registry.List() {
			fmt.Printf("%s  %s\n", entry.QualifiedID(), entry.DisplayName)
		}
	case "/todos", "/todo":
		if session.Todo != nil {
			fmt.Println(session.Todo.Format())
		}
	default:
		for _, entry := range commandCatalog {
			if entry.name == cmd {
				fmt.Println("Command unavailable in line mode. /help for commands.")
				return session, true
			}
		}
		return session, false
	}
	return session, true
}

func printLineHistory(session *app.Session, args []string) {
	limit := 10
	if len(args) > 0 {
		value, err := strconv.Atoi(args[0])
		if len(args) != 1 || err != nil || value < 1 {
			fmt.Println("usage: /history [N]")
			return
		}
		limit = value
	}
	messages, err := session.Version.GetMessages(limit)
	if err != nil {
		fmt.Println("错误:", err)
		return
	}
	for _, message := range messages {
		content, _ := message["content"].(string)
		if runes := []rune(content); len(runes) > 300 {
			content = string(runes[:300]) + "..."
		}
		fmt.Printf("%s: %s\n", message["role"], content)
	}
}

func runLineTurn(reader *bufio.Reader, runtime *app.Runtime, session *app.Session, question string) {
	streamed := false
	emitter := func(eventType string, payload map[string]any) {
		switch eventType {
		case "token":
			if content, ok := payload["content"].(string); ok {
				fmt.Print(content)
				streamed = true
			}
		case "confirm_request":
			summary, _ := payload["summary"].(string)
			fmt.Printf("\n%s\n确认执行? [y/N] ", summary)
			reply, _ := reader.ReadString('\n')
			approved := strings.EqualFold(strings.TrimSpace(reply), "y")
			confirmationID, _ := payload["confirmation_id"].(string)
			runID, _ := payload["run_id"].(string)
			runtime.ResolveConfirmation(confirmationID, runID, approved)
		}
	}
	result := session.RunTurn(context.Background(), question, "", "", nil, emitter)
	if streamed {
		fmt.Println()
	}
	if result.Error != "" {
		fmt.Println("错误:", result.Error)
	} else if !streamed && result.Answer != "" {
		fmt.Println(result.Answer)
	}
}

func printTUIHelp() {
	fmt.Println(`/help                 显示帮助
/session              显示当前会话
/clear                清空对话上下文
/plan [on|off]        查看或切换计划模式
/skills               列出技能
/skill ID             使用技能
/todos                显示任务清单
/memory               ` + memoryCommandHelp + `
/audit                显示当前会话最近的工具审计
/history [N]          显示最近消息
/status               显示当前会话状态
/config               显示关键配置
/sessions             列出当前目录最近会话
/new                  新建会话
/resume ID            恢复会话
/effort [LEVEL]       查看或设置思考强度，也可用 /think
/exit                 退出`)
}
