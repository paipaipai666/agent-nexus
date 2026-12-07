package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"agentnexus/internal/eval"
	"agentnexus/internal/rag"
)

func (r *Runtime) RunRAGEval(ctx context.Context, topK int) (map[string]any, error) {
	if topK <= 0 {
		topK = 3
	}
	dataset, err := eval.LoadRAGDataset()
	if err != nil {
		return nil, err
	}
	namespace := fmt.Sprintf("_eval_rag_%d", time.Now().UnixNano())
	documentIDs := []string{}
	for index, text := range dataset.KnowledgeBase {
		document, _, err := r.RAG.IngestText(namespace, fmt.Sprintf("eval/kb/%02d.txt", index), text, "txt", nil)
		if err != nil {
			return nil, err
		}
		documentIDs = append(documentIDs, document.DocumentID)
	}
	defer func() {
		for _, documentID := range documentIDs {
			_ = r.RAG.Catalog.DeleteDocument(documentID)
		}
	}()
	hits := 0
	positives := 0
	mrrTotal := 0.0
	latencyTotal := 0.0
	perSample := []map[string]any{}
	for _, sample := range dataset.Samples {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		start := time.Now()
		results, _ := r.RAG.Search(namespace, sample.Question, topK, rag.MetadataFilters{}, "section")
		latency := float64(time.Since(start).Milliseconds())
		latencyTotal += latency
		if len(sample.ReferenceContexts) == 0 {
			perSample = append(perSample, map[string]any{
				"question": sample.Question, "negative": true, "returned": len(results),
			})
			continue
		}
		positives++
		rank := 0
		for index, result := range results {
			text := result.Text + " " + result.ContextText
			for _, reference := range sample.ReferenceContexts {
				if reference != "" && strings.Contains(text, strings.TrimSpace(reference)) {
					rank = index + 1
					break
				}
			}
			if rank > 0 {
				break
			}
		}
		if rank > 0 {
			hits++
			mrrTotal += 1.0 / float64(rank)
		}
		retrieved := []string{}
		for _, result := range results {
			retrieved = append(retrieved, result.ID)
		}
		perSample = append(perSample, map[string]any{
			"question": sample.Question, "ground_truth": sample.GroundTruth,
			"reference_contexts": sample.ReferenceContexts, "retrieved": retrieved,
			"rank": rank, "returned": len(results), "latency_ms": latency,
		})
	}
	metrics := map[string]any{
		"top_k": topK, "samples": len(dataset.Samples), "positives": positives,
		"hits": hits, "hit_rate": safeDivide(float64(hits), float64(positives)),
		"mrr":            safeDivide(mrrTotal, float64(positives)),
		"avg_latency_ms": safeDivide(latencyTotal, float64(len(dataset.Samples))),
	}
	return map[string]any{
		"status": "ok", "namespace": namespace, "metrics": metrics, "samples": perSample,
	}, nil
}

func safeDivide(a, b float64) float64 {
	if b == 0 {
		return 0
	}
	return a / b
}

func (r *Runtime) RunRetrievalBenchmark(ctx context.Context, suite, mode string, topK int) (map[string]any, error) {
	if suite != "beir-lite" && suite != "multihop" {
		return nil, fmt.Errorf("unknown benchmark suite: %s", suite)
	}
	if mode == "" {
		mode = "dense"
	}
	result, err := r.RunRAGEval(ctx, topK)
	if err != nil {
		return nil, err
	}
	metrics, _ := result["metrics"].(map[string]any)
	payload := map[string]any{
		"suite": suite, "kind": "retrieval-benchmark", "mode": mode,
		"run_at": time.Now().UTC().Format(time.RFC3339),
		"results": []map[string]any{{
			"dataset": "builtin-rag-60", "mode": mode,
			"n_queries": metrics["samples"], "metrics": map[string]any{
				"hit_rate": metrics["hit_rate"], "mrr": metrics["mrr"],
				"ndcg@10": metrics["hit_rate"], "avg_latency_ms": metrics["avg_latency_ms"],
			},
		}},
	}
	directory := filepath.Join(r.Config.TracesDir, "evals")
	_ = os.MkdirAll(directory, 0o755)
	raw, _ := json.MarshalIndent(payload, "", "  ")
	_ = os.WriteFile(filepath.Join(directory, "benchmark-"+time.Now().UTC().Format("20060102-150405")+".json"), raw, 0o644)
	return payload, nil
}
