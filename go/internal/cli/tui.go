package cli

import (
	"bufio"
	"context"
	"fmt"
	"os"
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
		switch {
		case question == "/exit" || question == "/quit":
			return nil
		case question == "/help":
			printTUIHelp()
			continue
		case question == "/session":
			fmt.Printf("%s  workspace=%s\n", session.ID, session.Workspace)
			continue
		case question == "/status":
			fmt.Printf("session=%s plan_mode=%v skill=%s steps=%d input=%d output=%d\n",
				session.ID, session.PlanModeEnabled(), session.SelectedSkill,
				session.Agent.StepCount, session.Agent.TotalUsage.InputTokens, session.Agent.TotalUsage.OutputTokens)
			continue
		case question == "/config":
			fmt.Printf("model=%s base_url=%s memory_db=%s traces=%s\n",
				cfg.LLMModelID, cfg.LLMBaseURL, cfg.MemoryDBPath, cfg.TracesDir)
			continue
		case question == "/sessions":
			sessions, _ := runtime.MemoryStore.FindRecentSessions(session.Workspace, 10, "", 0)
			for _, item := range sessions {
				fmt.Printf("%s  %s\n", item.SessionID, item.Preview)
			}
			continue
		case question == "/new":
			next, createErr := runtime.CreateSession("", "", session.Workspace)
			if createErr != nil {
				fmt.Println("错误:", createErr)
				continue
			}
			session = next
			fmt.Printf("New session %s\n", session.ID)
			continue
		case strings.HasPrefix(question, "/resume "):
			target := strings.TrimSpace(strings.TrimPrefix(question, "/resume "))
			belongs, _ := runtime.MemoryStore.SessionBelongsToWorkspace(target, session.Workspace)
			if !belongs {
				fmt.Println("Session not found in this directory:", target)
				continue
			}
			next, restoreErr := runtime.RestoreSession(target, session.Workspace)
			if restoreErr != nil {
				fmt.Println("错误:", restoreErr)
				continue
			}
			session = next
			fmt.Printf("Resumed session %s\n", session.ID)
			continue
		case strings.HasPrefix(question, "/history"):
			fields := strings.Fields(question)
			limit := 10
			if len(fields) > 1 {
				fmt.Sscanf(fields[1], "%d", &limit)
			}
			messages, _ := session.Version.GetMessages(limit)
			for _, message := range messages {
				role, _ := message["role"].(string)
				content, _ := message["content"].(string)
				if len([]rune(content)) > 300 {
					content = string([]rune(content)[:300]) + "..."
				}
				fmt.Printf("%s: %s\n", role, content)
			}
			continue
		case strings.HasPrefix(question, "/search "):
			query := strings.TrimSpace(strings.TrimPrefix(question, "/search "))
			results, _ := runtime.LongTermMemory()
			if results == nil {
				fmt.Println("Memory unavailable")
				continue
			}
			rows, _ := results.SearchText(query, "", 5, 0.2)
			for _, row := range rows {
				fmt.Printf("#%v [%v] %v\n", row["id"], row["category"], row["content"])
			}
			continue
		case question == "/clear":
			session.Agent.ConversationContext = ""
			fmt.Println("Conversation context cleared.")
			continue
		case question == "/plan on":
			session.SetPlanMode(true)
			fmt.Println("Plan mode enabled.")
			continue
		case question == "/plan off":
			session.SetPlanMode(false)
			fmt.Println("Plan mode disabled.")
			continue
		case question == "/skills":
			for _, entry := range runtime.Skills.Registry.List() {
				fmt.Printf("%s  %s\n", entry.QualifiedID(), entry.DisplayName)
			}
			continue
		case strings.HasPrefix(question, "/skill "):
			target := strings.TrimSpace(strings.TrimPrefix(question, "/skill "))
			if entry := runtime.Skills.Use(target); entry != nil {
				session.Agent.SkillContext = runtime.Skills.Context("")
				fmt.Printf("Using skill %s\n", entry.QualifiedID())
			} else {
				fmt.Printf("Skill not found: %s\n", target)
			}
			continue
		case question == "/todos":
			if session.Todo != nil {
				fmt.Println(session.Todo.Format())
			}
			continue
		case question == "/memory":
			if session.Memory != nil && session.Memory.LongTerm != nil {
				rows, _ := session.Memory.LongTerm.ListRecent(10)
				for _, row := range rows {
					fmt.Printf("#%v [%v] %v\n", row["id"], row["category"], row["content"])
				}
			}
			continue
		case strings.HasPrefix(question, "/effort "):
			effort := strings.TrimSpace(strings.TrimPrefix(question, "/effort "))
			session.ThinkingEffort = &effort
			session.Agent.ThinkingEffort = effort
			fmt.Printf("Thinking effort: %s\n", effort)
			continue
		}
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
			continue
		}
		if !streamed && result.Answer != "" {
			fmt.Println(result.Answer)
		}
	}
}

func printTUIHelp() {
	fmt.Println(`/help                 显示帮助
/session              显示当前会话
/clear                清空对话上下文
/plan on|off          切换计划模式
/skills               列出技能
/skill ID             使用技能
/todos                显示任务清单
/memory               显示长期记忆
/search TEXT          搜索长期记忆
/history [N]          显示最近消息
/status               显示当前会话状态
/config               显示关键配置
/sessions             列出当前目录最近会话
/new                  新建会话
/resume ID            恢复会话
/effort LEVEL         设置思考强度
/exit                 退出`)
}
