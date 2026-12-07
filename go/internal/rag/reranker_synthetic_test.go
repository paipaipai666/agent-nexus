package rag

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestRerankerSyntheticForwardPort(t *testing.T) {
	home := t.TempDir()
	t.Setenv("AGENTNEXUS_HOME", home)
	directory := filepath.Join(home, "models", "tiny-reranker")
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"config.json", "model.safetensors", "sentencepiece.bpe.model"} {
		raw, err := os.ReadFile(filepath.Join("testdata", "reranker_tiny", name))
		if err != nil {
			t.Fatalf("fixture %s: %v", name, err)
		}
		if err := os.WriteFile(filepath.Join(directory, name), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	reranker := NewReranker("tiny-reranker")
	if reranker == nil {
		t.Fatal("cached reranker not created")
	}
	score, err := reranker.Score("hello world", "hello passage about world")
	if err != nil {
		t.Fatalf("score: %v", err)
	}
	if math.IsNaN(float64(score)) || score < 0 || score > 1 {
		t.Fatalf("score = %v", score)
	}
	batch, err := reranker.(BatchReranker).ScoreBatch("hello", []string{"hello world", "unrelated"})
	if err != nil || len(batch) != 2 {
		t.Fatalf("batch = %v err=%v", batch, err)
	}
	for _, value := range batch {
		if math.IsNaN(float64(value)) || value < 0 || value > 1 {
			t.Fatalf("batch score = %v", value)
		}
	}
}
