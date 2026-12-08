package rag

import (
	"testing"
	"time"
)

func TestRealRerankerCached(t *testing.T) {
	name := "BAAI/bge-reranker-v2-m3"
	if !RerankerCached(name) {
		t.Skip("real reranker weights are not cached")
	}
	reranker := NewReranker(name)
	if reranker == nil {
		t.Fatal("cached reranker was not created")
	}
	started := time.Now()
	positive, err := reranker.Score("What is the capital of France?", "Paris is the capital of France.")
	if err != nil {
		t.Fatalf("positive score: %v", err)
	}
	negative, err := reranker.Score("What is the capital of France?", "Berlin is the capital of Germany.")
	if err != nil {
		t.Fatalf("negative score: %v", err)
	}
	if positive <= negative {
		t.Fatalf("positive score %.6f <= negative %.6f", positive, negative)
	}
	batch, ok := reranker.(BatchReranker)
	if !ok {
		t.Fatal("reranker does not implement ScoreBatch")
	}
	scores, err := batch.ScoreBatch("capital of France", []string{
		"Paris is the capital of France.",
		"Berlin is the capital of Germany.",
	})
	if err != nil {
		t.Fatalf("batch: %v", err)
	}
	if len(scores) != 2 || scores[0] <= scores[1] {
		t.Fatalf("batch scores = %v", scores)
	}
	t.Logf("positive=%.6f negative=%.6f batch=%v elapsed=%s", positive, negative, scores, time.Since(started))
}
