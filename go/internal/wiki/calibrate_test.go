package wiki

import (
	"testing"

	"agentnexus/internal/config"
	"agentnexus/internal/rag"
)

func TestCalibrateSelectsThresholds(t *testing.T) {
	service := &Service{Settings: &config.Config{}, Embedder: rag.NewFallbackEmbedder()}
	samples := []CalibrationSample{
		{StatementID: "1", Text: "Qdrant uses HNSW indexing for vector search", SourceTexts: []string{"Qdrant uses HNSW indexing for vector search"}, HumanLabel: "direct_quote"},
		{StatementID: "2", Text: "Completely unrelated synthesis claim", SourceTexts: []string{"Qdrant uses HNSW indexing for vector search"}, HumanLabel: "synthesis"},
		{StatementID: "3", Text: "Hybrid retrieval fuses dense and sparse results", SourceTexts: []string{"Hybrid retrieval combines dense vectors and keyword search"}, HumanLabel: "paraphrase"},
	}
	result := service.Calibrate(samples)
	if result.Samples != 3 || result.Rounds == 0 {
		t.Fatalf("result: %+v", result)
	}
	if result.Thresholds.JaccardDirectQuote <= 0 || result.Thresholds.CosineSource <= 0 {
		t.Fatalf("thresholds: %+v", result.Thresholds)
	}
}
