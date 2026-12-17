package server

import (
	"fmt"
	"strings"
	"testing"
)

func TestMemoryRoutesRequireMatchingSession(t *testing.T) {
	r := newTestRuntime(t, nil)
	a, err := r.CreateSession("", "", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b, err := r.CreateSession("", "", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Toolkit.MemorySave(map[string]any{"category": "preference", "content": "用中文", "key": "language"}); err != nil {
		t.Fatal(err)
	}
	srv := newTestServer(t, r)
	for _, path := range []string{"short", "pending"} {
		if status, _ := doJSON(t, "GET", srv.URL+"/api/memory/"+path+"?session_id=missing", nil); status != 404 {
			t.Errorf("%s accepted an unknown session", path)
		}
	}
	for s, count := range map[string]int{a.ID: 1, b.ID: 0} {
		status, result := doJSON(t, "GET", srv.URL+"/api/memory/pending?session_id="+s, nil)
		if status != 200 || result["count"] != float64(count) {
			t.Errorf("pending: %v", result)
		}
	}
}

func TestPreferenceRoutesAndPause(t *testing.T) {
	r := newTestRuntime(t, nil)
	s, err := r.CreateSession("", "", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := newTestServer(t, r)
	url := srv.URL + "/api/memory/preferences?session_id=" + s.ID
	put := map[string]any{"scope": "workspace", "key": "reply.language", "body": "默认使用中文"}
	status, item := doJSON(t, "PUT", url, put)
	if status != 200 || item["revision"] == nil {
		t.Fatalf("set %d %v", status, item)
	}
	if status, _ := doJSON(t, "PUT", url, put); status != 409 {
		t.Fatalf("blind overwrite %d", status)
	}
	result, err := s.Toolkit.MemorySave(map[string]any{"category": "preference", "scope": "workspace", "key": "reply.language", "content": "默认使用英语"})
	if err != nil || !strings.Contains(fmt.Sprint(result), "待用户确认") {
		t.Fatal(result, err)
	}
	status, page := doJSON(t, "GET", url, nil)
	if status != 200 || len(page["preferences"].([]any)) != 1 || len(page["pending"].([]any)) != 1 {
		t.Fatalf("list %v", page)
	}
	id := page["pending"].([]any)[0].(map[string]any)["id"]
	approve := fmt.Sprintf("%s/api/memory/pending/%.0f/approve?session_id=%s", srv.URL, id, s.ID)
	if status, v := doJSON(t, "POST", approve, nil); status != 200 {
		t.Fatalf("approve %d %v", status, v)
	}
	_, page = doJSON(t, "GET", url, nil)
	active := page["preferences"].([]any)[0].(map[string]any)
	if active["body"] != "默认使用英语" {
		t.Fatal(page)
	}
	if status, _ := doJSON(t, "DELETE", url, active); status != 200 {
		t.Fatalf("delete %d", status)
	}
	if status, _ := doJSON(t, "PATCH", url, map[string]bool{"read": false, "write": false}); status != 200 {
		t.Fatalf("pause %d", status)
	}
	for _, scope := range []string{"user", "project"} {
		result, _ = s.Toolkit.MemorySave(map[string]any{"content": "forbidden write", "scope": scope})
		if !strings.Contains(fmt.Sprint(result), "暂停") {
			t.Fatal(result)
		}
	}
	if status, _ := doJSON(t, "GET", srv.URL+"/api/memory/preferences?session_id=unknown", nil); status != 404 {
		t.Fatalf("unknown session %d", status)
	}
}
