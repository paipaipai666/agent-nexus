package integration

import (
	"agentnexus/internal/server"
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func TestHistoryCursorStaysOnVisibleBranchAndSession(t *testing.T) {
	r, w, _, _ := newRuntime(t)
	s, err := r.CreateSession("", "", w)
	if err != nil {
		t.Fatal(err)
	}
	other, err := r.CreateSession("", "", w)
	if err != nil {
		t.Fatal(err)
	}
	for i, v := range []string{"a", "b", "c", "hidden"} {
		integrationCommitTurn(t, s.Version, v, v+"!", 2*i+2)
		integrationCommitTurn(t, other.Version, "other", "other!", 2*i+2)
	}
	if _, err := s.Version.Undo(); err != nil {
		t.Fatal(err)
	}
	h := server.New(r, "127.0.0.1", 0, "").Handler()
	type page struct {
		Messages []struct {
			ID      string
			Content string
		}
		Before string `json:"before_id"`
		More   bool   `json:"has_more"`
	}
	read := func(query string, status int) page {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/api/memory/short/history?session_id="+s.ID+"&"+query, nil))
		if w.Code != status {
			t.Fatalf("history status %d, want %d", w.Code, status)
		}
		var p page
		if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	p := read("limit=3", 200)
	if !p.More || p.Before == "" || len(p.Messages) != 3 || p.Before != p.Messages[0].ID || p.Messages[0].Content != "b!" || p.Messages[2].Content != "c!" {
		t.Fatalf("first page %+v", p)
	}
	integrationCommitTurn(t, s.Version, "d", "d!", 8)
	q := read("limit=3&before_id="+p.Before, 200)
	if q.More || q.Before != "" || len(q.Messages) != 3 || q.Messages[0].Content != "a" || q.Messages[2].Content != "b" {
		t.Fatalf("older page %+v", q)
	}
	if all := read("limit=0", 200); len(all.Messages) != 8 || all.More {
		t.Fatalf("legacy %+v", all)
	}
	read("limit=3&before_id=-1", 400)
	read("limit=3&before_id=garbage", 400)
}
