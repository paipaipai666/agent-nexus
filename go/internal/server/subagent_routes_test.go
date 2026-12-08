package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"agentnexus/internal/app"
	"agentnexus/internal/config"
)

func TestSubagentMessagePostRejectedWhenCollaborationDisabled(t *testing.T) {
	server := &Server{Runtime: &app.Runtime{Config: &config.Config{SubagentCollaborationEnabled: false}}}
	request := httptest.NewRequest(http.MethodPost, "/api/sessions/s/subagents/sub_1/messages", strings.NewReader(`{"content":"hello"}`))
	request.SetPathValue("sid", "s")
	request.SetPathValue("subagentID", "sub_1")
	recorder := httptest.NewRecorder()
	server.handleSubagentMessages(recorder, request)
	if recorder.Code != http.StatusConflict {
		t.Fatalf("status = %d body = %s", recorder.Code, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), "collaboration_disabled") {
		t.Fatalf("body = %s", recorder.Body.String())
	}
}
