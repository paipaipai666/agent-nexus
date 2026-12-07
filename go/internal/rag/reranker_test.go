package rag

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRerankerUnavailableWithoutCache(t *testing.T) {
	t.Setenv("AGENTNEXUS_HOME", t.TempDir())
	if RerankerCached("BAAI/bge-reranker-v2-m3") {
		t.Fatal("unexpected cached reranker")
	}
	if reranker := NewReranker("BAAI/bge-reranker-v2-m3"); reranker != nil {
		t.Fatalf("expected nil reranker: %v", reranker)
	}
}

func TestMalformedSentencePieceDoesNotPanic(t *testing.T) {
	home := t.TempDir()
	t.Setenv("AGENTNEXUS_HOME", home)
	directory := filepath.Join(home, "models", "broken-reranker")
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "config.json"), []byte(`{"hidden_size":8,"num_hidden_layers":1,"num_attention_heads":2,"intermediate_size":16,"max_position_embeddings":32,"type_vocab_size":1,"layer_norm_eps":1e-5,"model_type":"xlm-roberta"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "sentencepiece.bpe.model"), []byte("not a protobuf"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "model.safetensors"), []byte("dummy"), 0o644); err != nil {
		t.Fatal(err)
	}
	reranker := NewReranker("broken-reranker")
	if reranker == nil {
		t.Fatal("cached broken reranker not created")
	}
	if _, err := reranker.Score("a", "b"); err == nil {
		t.Fatal("malformed model should return an error")
	}
}
