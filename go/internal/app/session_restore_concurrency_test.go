package app

import (
	"sync"
	"testing"
)

func TestConcurrentRestoreSharesOneSessionAndRetriesErrors(t *testing.T) {
	cfg := portRuntimeConfig(t, nil)
	r, err := NewRuntime(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if _, err = r.RestoreSession("restore", ""); err == nil {
		t.Fatal("missing session")
	}
	if err = r.MemoryStore.InsertSession("restore", t.TempDir(), ""); err != nil {
		t.Fatal(err)
	}
	var start sync.WaitGroup
	start.Add(1)
	const n = 16
	results := make(chan *Session, n)
	for i := 0; i < n; i++ {
		go func() {
			start.Wait()
			s, e := r.RestoreSession("restore", "")
			if e != nil {
				t.Error(e)
			}
			results <- s
		}()
	}
	start.Done()
	unique := map[*Session]bool{}
	for i := 0; i < n; i++ {
		unique[<-results] = true
	}
	for s := range unique {
		if s != nil {
			defer s.Memory.Close()
		}
	}
	active, ok := r.GetSession("restore")
	if !ok || !unique[active] || len(unique) != 1 {
		t.Fatalf("published=%t instances=%d", ok, len(unique))
	}
	r.Close()
	if _, err = r.RestoreSession("restore", ""); err == nil {
		t.Fatal("restored a session after shutdown")
	}
}
