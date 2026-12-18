package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"agentnexus/internal/tools"
)

func TestPlanReviewToolLifecycle(t *testing.T) {
	for _, mode := range []string{"accepted", "rejected", "save_failure", "empty"} {
		t.Run(mode, func(t *testing.T) {
			plan := strings.Repeat("验证完整计划", 100)
			if mode == "empty" {
				plan = "  "
			}
			var requests atomic.Int32
			provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				if requests.Add(1) != 1 {
					portSSEContent(w, "finished")
					return
				}
				args, _ := json.Marshal(map[string]string{"plan": plan})
				fmt.Fprintf(w, `data: {"choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"review","type":"function","function":{"name":"exit_plan_mode","arguments":%q}},{"index":1,"id":"follow-up","type":"function","function":{"name":"write_probe","arguments":"{}"}}]}}]}`+"\n\n", string(args))
				fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n")
			}))
			defer provider.Close()
			runtime := portAppRuntime(t, provider.URL, "plan-test")
			session := portSession(t, runtime, t.TempDir())
			session.SetPlanMode(true)
			var writes int
			if err := session.Agent.Registry.Register(tools.ToolMeta{Name: "write_probe", Enabled: true}, func(map[string]any) (any, error) {
				writes++
				return "written", nil
			}); err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(session.Workspace, ".agentnexus", "plans")
			if mode == "save_failure" {
				if err := os.WriteFile(dir, []byte("occupied"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			var approvals, results int
			accepted := mode == "accepted"
			result := session.RunTurn(t.Context(), "review", "", "", nil, func(event string, data map[string]any) {
				switch event {
				case "confirm_request":
					approvals++
					if data["summary"] != "[PLAN_REVIEW]\n"+plan {
						t.Error("approval omitted part of the plan")
					}
					runtime.ResolveConfirmation(data["confirmation_id"].(string), data["run_id"].(string), mode != "rejected")
				case "tool_result":
					results++
					if data["tool_call_id"] == "follow-up" {
						if data["error"] != !accepted || !accepted && !strings.Contains(fmt.Sprint(data["result"]), "PLAN_MODE_BLOCKED") {
							t.Errorf("unexpected follow-up: %v", data)
						}
						return
					}
					if data["tool_call_id"] != "review" || data["error"] != !accepted || strings.Contains(fmt.Sprint(data["result"]), "计划模式已退出") != accepted {
						t.Errorf("error=%v, result=%v", data["error"], data["result"])
					}
				}
			})
			wantApprovals, wantWrites := 1, 0
			if mode == "empty" {
				wantApprovals = 0
			}
			if accepted {
				wantWrites = 1
			}
			if result.Error != "" || results != 2 || session.PlanModeEnabled() == accepted || approvals != wantApprovals || writes != wantWrites {
				t.Fatalf("error=%s results=%d approvals=%d writes=%d planMode=%t", result.Error, results, approvals, writes, session.PlanModeEnabled())
			}
			audit := session.Agent.Registry.AuditLog()
			if len(audit) != 1 || audit[0].ToolName != "exit_plan_mode" || (audit[0].Status == "ok") != accepted || strings.Contains(audit[0].Params, "验证完整计划") {
				t.Fatalf("unexpected plan audit: %+v", audit)
			}
			paths, _ := filepath.Glob(filepath.Join(dir, "*.md"))
			if !accepted && len(paths) != 0 {
				t.Fatalf("unexpected plan: %v", paths)
			}
			if accepted {
				if len(paths) != 1 {
					t.Fatalf("saved plans: %v", paths)
				}
				raw, err := os.ReadFile(paths[0])
				if err != nil || string(raw) != plan+"\n" {
					t.Fatalf("saved plan mismatch: %v", err)
				}
			}
		})
	}
}
