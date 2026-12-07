package rag

import (
	"encoding/json"
	"math"
	"os"
	"testing"
)

func TestFallbackEmbeddingParity(t *testing.T) {
	raw, err := os.ReadFile("../../../parity/fixtures/embeddings.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var rows []struct {
		Text   string    `json:"text"`
		Vector []float64 `json:"vector"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatalf("decode: %v", err)
	}
	embedder := NewFallbackEmbedder()
	for _, row := range rows {
		got, err := embedder.Encode(row.Text, true)
		if err != nil {
			t.Fatalf("encode %q: %v", row.Text, err)
		}
		if len(got) != len(row.Vector) {
			t.Fatalf("dimension %d vs %d for %q", len(got), len(row.Vector), row.Text)
		}
		for index := range got {
			if math.Abs(float64(got[index])-row.Vector[index]) > 1e-6 {
				t.Fatalf("vector mismatch at %d for %q: %v vs %v", index, row.Text, got[index], row.Vector[index])
			}
		}
	}
}
