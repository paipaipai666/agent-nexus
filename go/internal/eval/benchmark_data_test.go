package eval

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeBenchmarkFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadBEIRDatasetPort(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("AGENTNEXUS_BENCHMARK_CACHE", cache)
	directory := filepath.Join(cache, "beir", "nfcorpus")
	writeBenchmarkFile(t, filepath.Join(directory, ".complete"), "")
	writeBenchmarkFile(t, filepath.Join(directory, "corpus.jsonl"),
		"{\"_id\":\"d1\",\"title\":\"Doc One\",\"text\":\"alpha\"}\n{\"_id\":\"d2\",\"title\":\"\",\"text\":\"beta\"}\n")
	writeBenchmarkFile(t, filepath.Join(directory, "queries.jsonl"),
		"{\"_id\":\"q1\",\"text\":\"alpha query\"}\n{\"_id\":\"q2\",\"text\":\"unused\"}\n")
	writeBenchmarkFile(t, filepath.Join(directory, "qrels", "test.tsv"),
		"query-id\tcorpus-id\tscore\nq1\td1\t2\nq1\td2\t0\n")
	data, err := LoadBEIRDataset(BEIRDatasetSpec{Name: "nfcorpus", Display: "NFCorpus"}, true)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(data.Docs) != 2 || data.Docs[0].IndexedText() != "Doc One alpha" || data.Docs[1].IndexedText() != "beta" {
		t.Fatalf("docs = %+v", data.Docs)
	}
	if len(data.Queries) != 1 || data.Queries[0].QueryID != "q1" {
		t.Fatalf("queries = %+v", data.Queries)
	}
	if data.Qrels["q1"]["d1"] != 2 || data.Qrels["q1"]["d2"] != 0 {
		t.Fatalf("qrels = %+v", data.Qrels)
	}
	if counts := data.RelevantCounts(); counts["q1"] != 1 {
		t.Fatalf("counts = %v", counts)
	}
	if _, err := LoadBEIRDataset(BEIRDatasetSpec{Name: "missing"}, true); err == nil || !strings.Contains(err.Error(), "not cached") {
		t.Fatalf("missing error = %v", err)
	}
}

func TestLoadRGBQueriesPort(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("AGENTNEXUS_BENCHMARK_CACHE", cache)
	writeBenchmarkFile(t, filepath.Join(cache, "rgb", "zh.json"),
		`[{"id":1,"query":"问题","answer":[["答案一"],["答案二"]],"positive":["p1","p2","p3"],"negative":["n1","n2"]}]`)
	queries, err := LoadRGBQueries("zh", "noise", true)
	if err != nil || len(queries) != 1 {
		t.Fatalf("queries = %+v err=%v", queries, err)
	}
	query := &queries[0]
	if query.NoiseRate() != 0.4 || query.GroundTruthText() != "答案一 ; 答案二" {
		t.Fatalf("query = %+v", query)
	}
	docs := query.BuildCorpus(5, 13)
	if len(docs) != 5 || len(query.SampledLabels) != 5 {
		t.Fatalf("docs = %v labels=%v", docs, query.SampledLabels)
	}
	system, user := RGBGenerationPrompt(*query, docs, true)
	if !strings.Contains(system, "再次强调") || !strings.Contains(user, "问题") || !strings.Contains(user, "Document 1") {
		t.Fatalf("prompt = %q %q", system, user)
	}
	if !IsRGBRejection("文档信息不足，因此我无法基于提供的文档回答该问题。", "zh") {
		t.Fatal("rejection not detected")
	}
	if IsRGBRejection("答案一", "zh") {
		t.Fatal("false rejection")
	}
}

func TestLoadMultiHopPort(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("AGENTNEXUS_BENCHMARK_CACHE", cache)
	root := filepath.Join(cache, "multihop")
	writeBenchmarkFile(t, filepath.Join(root, "corpus.json"),
		`[{"url":"u1","title":"T1","body":"body one"},{"url":"u2","title":"T2","body":"body two"}]`+strings.Repeat(" ", 100001))
	writeBenchmarkFile(t, filepath.Join(root, "MultiHopRAG.json"),
		`[{"query":"q1","answer":"a1","question_type":"inference_query","evidence_list":[{"url":"u1"},{"url":"u2"}]},{"query":"null","answer":"","question_type":"null_query","evidence_list":[]}]`+strings.Repeat(" ", 100001))
	data, err := LoadMultiHop(true)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(data.Docs) != 2 || len(data.Queries) != 2 || len(data.Qrels["0"]) != 2 || !data.NullQueryIDs["1"] {
		t.Fatalf("data = %+v", data)
	}
	if data.Answers["0"] != "a1" {
		t.Fatalf("answers = %v", data.Answers)
	}
}

func TestBenchmarkSuiteRegistryPort(t *testing.T) {
	suites := BenchmarkSuites()
	if len(suites) != 2 || len(suites["beir-lite"].Datasets) != 3 {
		t.Fatalf("suites = %+v", suites)
	}
	if _, err := LoadSuiteDatasets(suites["multihop"], []string{"unknown"}, true); err == nil {
		t.Fatal("unknown dataset matched")
	}
}
