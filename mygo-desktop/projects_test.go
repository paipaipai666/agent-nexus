package main

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestProjectsSurviveRestartAndRemoval(t *testing.T) {
	file := filepath.Join(t.TempDir(), "workspace.json")
	first, second := t.TempDir(), t.TempDir()
	store := &Projects{file: file}
	for _, path := range []string{first, second, first} {
		if _, err := store.Add(path); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.Select(second); err != nil {
		t.Fatal(err)
	}
	store = &Projects{file: file}
	state, err := store.List()
	if err != nil || !slices.Equal(state.Projects, []string{first, second}) || state.LastProject != second {
		t.Fatalf("restored %+v, %v", state, err)
	}
	state, err = store.Remove(second)
	if err != nil || !slices.Equal(state.Projects, []string{first}) || state.LastProject != first {
		t.Fatalf("removed %+v, %v", state, err)
	}
}
