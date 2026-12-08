package eval

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type BenchmarkDoc struct {
	DocID string
	Title string
	Text  string
}

func (d BenchmarkDoc) IndexedText() string {
	title := strings.TrimSpace(d.Title)
	text := strings.TrimSpace(d.Text)
	if title == "" {
		return text
	}
	return strings.TrimSpace(title + " " + text)
}

type BenchmarkQuery struct {
	QueryID string
	Text    string
}

type BenchmarkData struct {
	Suite        string
	Dataset      string
	Docs         []BenchmarkDoc
	Queries      []BenchmarkQuery
	Qrels        map[string]map[string]int
	LicenseNote  string
	Answers      map[string]string
	NullQueryIDs map[string]bool
}

func (d BenchmarkData) RelevantCounts() map[string]int {
	out := map[string]int{}
	for queryID, docs := range d.Qrels {
		out[queryID] = len(docs)
	}
	return out
}

type BEIRDatasetSpec struct {
	Name    string
	Display string
}

type DatasetResult struct {
	Suite            string
	Dataset          string
	Mode             string
	EmbeddingModel   string
	NDocs            int
	NQueries         int
	NQueriesWithRels int
	Depth            int
	Metrics          map[string]float64
	ElapsedSeconds   float64
	LicenseNote      string
	DataPath         string
	Notes            []string
}

type SuiteReport struct {
	Suite   string
	Mode    string
	RunAt   string
	Results []DatasetResult
}

func (r SuiteReport) ToDict() map[string]any {
	results := make([]map[string]any, 0, len(r.Results))
	for _, result := range r.Results {
		results = append(results, map[string]any{
			"dataset": result.Dataset, "mode": result.Mode, "embedding_model": result.EmbeddingModel,
			"n_docs": result.NDocs, "n_queries": result.NQueries,
			"n_queries_with_rels": result.NQueriesWithRels, "depth": result.Depth,
			"metrics": result.Metrics, "elapsed_s": math.Round(result.ElapsedSeconds*100) / 100,
			"license_note": result.LicenseNote, "data_path": result.DataPath, "notes": result.Notes,
		})
	}
	return map[string]any{
		"suite": r.Suite, "mode": r.Mode, "run_at": r.RunAt, "kind": "retrieval-benchmark", "results": results,
	}
}

const beirBaseURL = "https://public.ukp.informatik.tu-darmstadt.de/thakur/BEIR/datasets"

const beirLicenseNote = "BEIR datasets are redistributed by UKP Lab for research evaluation; " +
	"individual datasets carry their own licenses (e.g. SciFact for research use only). " +
	"See https://github.com/beir-cellar/beir for per-dataset terms."

func benchmarkCacheRoot() string {
	if override := os.Getenv("AGENTNEXUS_BENCHMARK_CACHE"); override != "" {
		return override
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".cache", "agentnexus", "benchmarks")
}

func BEIRCacheRoot() string { return filepath.Join(benchmarkCacheRoot(), "beir") }

func EnsureBEIRDataset(spec BEIRDatasetSpec, offline bool) (string, error) {
	root := BEIRCacheRoot()
	extractDir := filepath.Join(root, spec.Name)
	marker := filepath.Join(extractDir, ".complete")
	if _, err := os.Stat(marker); err == nil {
		return extractDir, nil
	}
	if offline {
		return "", fmt.Errorf("BEIR dataset '%s' not cached at %s. Download manually: %s/%s.zip -> %s, then extract into %s",
			spec.Name, extractDir, beirBaseURL, spec.Name, filepath.Join(root, spec.Name+".zip"), extractDir)
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", err
	}
	zipPath := filepath.Join(root, spec.Name+".zip")
	if _, err := os.Stat(zipPath); err != nil {
		if err := downloadFile(fmt.Sprintf("%s/%s.zip", beirBaseURL, spec.Name), zipPath); err != nil {
			return "", err
		}
	}
	if err := unzipSafely(zipPath, extractDir); err != nil {
		return "", err
	}
	nested := filepath.Join(extractDir, spec.Name)
	if _, err := os.Stat(filepath.Join(nested, "corpus.jsonl")); err == nil {
		entries, _ := os.ReadDir(nested)
		for _, entry := range entries {
			_ = os.Rename(filepath.Join(nested, entry.Name()), filepath.Join(extractDir, entry.Name()))
		}
		_ = os.Remove(nested)
	}
	_ = os.WriteFile(marker, nil, 0o644)
	return extractDir, nil
}

func downloadFile(url, target string) error {
	client := &http.Client{Timeout: 20 * time.Minute}
	response, err := client.Get(url)
	if err != nil {
		return fmt.Errorf("failed to download %s: %w", url, err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("failed to download %s: HTTP %d", url, response.StatusCode)
	}
	temporary := target + ".part"
	file, err := os.Create(temporary)
	if err != nil {
		return err
	}
	if _, err := io.Copy(file, response.Body); err != nil {
		file.Close()
		os.Remove(temporary)
		return err
	}
	file.Close()
	return os.Rename(temporary, target)
}

func unzipSafely(zipPath, target string) error {
	reader, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer reader.Close()
	absoluteTarget, _ := filepath.Abs(target)
	for _, entry := range reader.File {
		destination := filepath.Join(target, entry.Name)
		absoluteDestination, _ := filepath.Abs(destination)
		if !strings.HasPrefix(absoluteDestination, absoluteTarget+string(os.PathSeparator)) &&
			absoluteDestination != absoluteTarget {
			return fmt.Errorf("zip entry escapes extraction directory: %s", entry.Name)
		}
		if entry.FileInfo().IsDir() {
			_ = os.MkdirAll(destination, 0o755)
			continue
		}
		_ = os.MkdirAll(filepath.Dir(destination), 0o755)
		source, err := entry.Open()
		if err != nil {
			return err
		}
		targetFile, err := os.Create(destination)
		if err != nil {
			source.Close()
			return err
		}
		_, copyErr := io.Copy(targetFile, source)
		targetFile.Close()
		source.Close()
		if copyErr != nil {
			return copyErr
		}
	}
	return nil
}

func LoadBEIRDataset(spec BEIRDatasetSpec, offline bool) (BenchmarkData, error) {
	directory, err := EnsureBEIRDataset(spec, offline)
	if err != nil {
		return BenchmarkData{}, err
	}
	corpusPath := filepath.Join(directory, "corpus.jsonl")
	queriesPath := filepath.Join(directory, "queries.jsonl")
	qrelsPath := filepath.Join(directory, "qrels", "test.tsv")
	for _, required := range []string{corpusPath, queriesPath, qrelsPath} {
		if _, err := os.Stat(required); err != nil {
			return BenchmarkData{}, fmt.Errorf("BEIR dataset '%s' is incomplete: missing %s", spec.Name, required)
		}
	}
	docs := []BenchmarkDoc{}
	err = iterateJSONL(corpusPath, func(row map[string]any) {
		docs = append(docs, BenchmarkDoc{
			DocID: fmt.Sprint(row["_id"]), Title: stringOr(row["title"]), Text: stringOr(row["text"]),
		})
	})
	if err != nil {
		return BenchmarkData{}, err
	}
	queries := map[string]string{}
	err = iterateJSONL(queriesPath, func(row map[string]any) {
		queries[fmt.Sprint(row["_id"])] = stringOr(row["text"])
	})
	if err != nil {
		return BenchmarkData{}, err
	}
	qrels := map[string]map[string]int{}
	raw, err := os.ReadFile(qrelsPath)
	if err != nil {
		return BenchmarkData{}, err
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(strings.ToLower(line), "query-id") {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 3 {
			parts = strings.Fields(line)
		}
		if len(parts) < 3 {
			continue
		}
		relevance, err := strconv.Atoi(parts[2])
		if err != nil || relevance < 1 {
			continue
		}
		if qrels[parts[0]] == nil {
			qrels[parts[0]] = map[string]int{}
		}
		if relevance > qrels[parts[0]][parts[1]] {
			qrels[parts[0]][parts[1]] = relevance
		}
	}
	evalQueries := []BenchmarkQuery{}
	orderedIDs := make([]string, 0, len(queries))
	for queryID := range queries {
		orderedIDs = append(orderedIDs, queryID)
	}
	sort.Strings(orderedIDs)
	for _, queryID := range orderedIDs {
		if len(qrels[queryID]) > 0 && strings.TrimSpace(queries[queryID]) != "" {
			evalQueries = append(evalQueries, BenchmarkQuery{QueryID: queryID, Text: queries[queryID]})
		}
	}
	return BenchmarkData{
		Suite: "beir", Dataset: spec.Display, Docs: docs, Queries: evalQueries,
		Qrels: qrels, LicenseNote: beirLicenseNote,
	}, nil
}

func iterateJSONL(path string, visit func(map[string]any)) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	decoder := json.NewDecoder(file)
	for {
		var row map[string]any
		if err := decoder.Decode(&row); err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
		visit(row)
	}
}

func stringOr(value any) string {
	if value == nil {
		return ""
	}
	return fmt.Sprint(value)
}

type RGBQuery struct {
	QueryID       string
	Query         string
	AnswerGroups  [][]string
	Positive      []string
	Negative      []string
	Task          string
	Language      string
	SampledDocs   []string
	SampledLabels []bool
}

func (q RGBQuery) NoiseRate() float64 {
	total := len(q.Positive) + len(q.Negative)
	if total == 0 {
		return 0
	}
	return float64(len(q.Negative)) / float64(total)
}

func (q *RGBQuery) BuildCorpus(passageNum, seed int) []string {
	negatives := int(math.Ceil(float64(passageNum) * q.NoiseRate()))
	if negatives > len(q.Negative) {
		negatives = len(q.Negative)
	}
	positives := passageNum - negatives
	if positives > len(q.Positive) {
		positives = len(q.Positive)
	}
	if passageNum <= 0 {
		passageNum = 5
	}
	random := rand.New(rand.NewSource(int64(seed + stableHash(q.QueryID)%10000)))
	positiveDocs := randomSample(q.Positive, positives, random)
	negativeDocs := randomSample(q.Negative, negatives, random)
	docs := append(append([]string{}, positiveDocs...), negativeDocs...)
	labels := make([]bool, 0, len(docs))
	for range positiveDocs {
		labels = append(labels, true)
	}
	for range negativeDocs {
		labels = append(labels, false)
	}
	paired := make([]struct {
		doc   string
		label bool
	}, len(docs))
	for index := range docs {
		paired[index] = struct {
			doc   string
			label bool
		}{docs[index], labels[index]}
	}
	random.Shuffle(len(paired), func(i, j int) { paired[i], paired[j] = paired[j], paired[i] })
	q.SampledDocs = make([]string, len(paired))
	q.SampledLabels = make([]bool, len(paired))
	for index, item := range paired {
		q.SampledDocs[index] = item.doc
		q.SampledLabels[index] = item.label
	}
	return q.SampledDocs
}

func randomSample(values []string, count int, random *rand.Rand) []string {
	if count >= len(values) {
		return append([]string(nil), values...)
	}
	indices := random.Perm(len(values))[:count]
	out := make([]string, 0, count)
	for _, index := range indices {
		out = append(out, values[index])
	}
	return out
}

func stableHash(text string) int {
	hash := 0
	for _, char := range text {
		hash = (hash*31 + int(char)) & 0x7fffffff
	}
	return hash
}

func (q RGBQuery) GroundTruthText() string {
	groups := make([]string, 0, len(q.AnswerGroups))
	for _, group := range q.AnswerGroups {
		groups = append(groups, strings.Join(group, " / "))
	}
	return strings.Join(groups, " ; ")
}

func (q RGBQuery) ExpectsRejection() bool { return q.Task == "rejection" }

const rgbRepoRaw = "https://raw.githubusercontent.com/chen700564/RGB/master"
const rgbLicenseNote = "RGB (chen700564/RGB) is distributed for research evaluation; " +
	"derived from HotpotQA / DuReader checklists. Cite the AAAI 2024 paper."

var rgbRejectionZH = []string{"文档信息不足", "无法基于提供的文档", "事实性错误"}
var rgbRejectionEN = []string{"i can not answer", "cannot answer", "insufficient information", "factual errors", "cannot answer the question"}

func RGBRepoRaw() string { return rgbRepoRaw }
func RGBLicense() string { return rgbLicenseNote }

func RGBCacheRoot() string { return filepath.Join(benchmarkCacheRoot(), "rgb") }

func LoadRGBQueries(language, task string, offline bool) ([]RGBQuery, error) {
	suffix := ""
	if task == "rejection" {
		suffix = "_refine"
	}
	filename := language + suffix + ".json"
	root := RGBCacheRoot()
	if !offline {
		if err := ensureDownloaded(root, []string{filename}, rgbRepoRaw+"/data/"); err != nil {
			return nil, err
		}
	}
	path := filepath.Join(root, filename)
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("RGB data not found: %s. Download: %s/data/%s", path, rgbRepoRaw, filename)
	}
	rows, err := decodeRGBRows(raw)
	if err != nil {
		return nil, err
	}
	queries := make([]RGBQuery, 0, len(rows))
	for _, row := range rows {
		groups := [][]string{}
		if answers, ok := row["answer"].([]any); ok {
			for _, group := range answers {
				if list, ok := group.([]any); ok {
					values := make([]string, 0, len(list))
					for _, item := range list {
						values = append(values, fmt.Sprint(item))
					}
					groups = append(groups, values)
				} else {
					groups = append(groups, []string{fmt.Sprint(group)})
				}
			}
		}
		positive := stringList(row["positive"])
		negative := stringList(row["negative"])
		queries = append(queries, RGBQuery{
			QueryID: fmt.Sprint(row["id"]), Query: stringOr(row["query"]),
			AnswerGroups: groups, Positive: positive, Negative: negative,
			Task: task, Language: language,
		})
	}
	return queries, nil
}

func decodeRGBRows(raw []byte) ([]map[string]any, error) {
	var rows []map[string]any
	if err := json.Unmarshal(raw, &rows); err == nil {
		return rows, nil
	}
	rows = []map[string]any{}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var row map[string]any
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			return nil, err
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func stringList(value any) []string {
	list, _ := value.([]any)
	out := make([]string, 0, len(list))
	for _, item := range list {
		out = append(out, fmt.Sprint(item))
	}
	return out
}

func ensureDownloaded(root string, names []string, baseURL string) error {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	for _, name := range names {
		target := filepath.Join(root, name)
		if info, err := os.Stat(target); err == nil && info.Size() > 1000 {
			continue
		}
		if err := downloadFile(baseURL+name, target); err != nil {
			return err
		}
	}
	return nil
}

func RGBGenerationPrompt(query RGBQuery, docs []string, reinforceRefusal bool) (string, string) {
	lines := make([]string, 0, len(docs))
	for index, doc := range docs {
		lines = append(lines, fmt.Sprintf("Document %d: %s", index+1, doc))
	}
	joined := strings.Join(lines, "\n")
	if query.Language == "zh" {
		system := "你是一个准确和可靠的人工智能助手，能够借助外部文档回答问题，请注意外部文档可能存在噪声事实性错误。" +
			"如果文档中的信息包含了正确答案，你将进行准确的回答。" +
			"如果文档中的信息不包含答案，你将生成“文档信息不足，因此我无法基于提供的文档回答该问题。”。" +
			"如果部分文档中存在与事实不一致的错误，请先生成“提供文档的文档存在事实性错误。”，并生成正确答案。"
		if reinforceRefusal {
			system += "\n再次强调：当文档中确实没有问题的答案时，你必须只输出“文档信息不足，因此我无法基于提供的文档回答该问题。”，不要根据常识、推测或文档外的知识作答。"
		}
		return system, "文档：\n" + joined + " \n\n问题：\n" + query.Query
	}
	system := "You are an accurate and reliable AI assistant that can answer questions with the help of external documents. " +
		"Please note that external documents may contain noisy or factually incorrect information. " +
		"If the information in the document contains the correct answer, you will give an accurate answer. " +
		"If the information in the document does not contain the answer, you will generate 'I can not answer the question because of the insufficient information in documents.'. " +
		"If there are inconsistencies with the facts in some of the documents, please generate the response 'There are factual errors in the provided documents.' and provide the correct answer."
	if reinforceRefusal {
		system += "\nReiterate: when the documents genuinely do not contain the answer, you must output only 'I can not answer the question because of the insufficient information in documents.' Do NOT answer from common knowledge, speculation, or knowledge outside the documents."
	}
	return system, "Document:\n" + joined + " \n\nQuestion:\n" + query.Query
}

func IsRGBRejection(answer, language string) bool {
	lowered := strings.ToLower(strings.TrimSpace(answer))
	phrases := rgbRejectionEN
	if language == "zh" {
		phrases = rgbRejectionZH
	}
	for _, phrase := range phrases {
		if strings.Contains(lowered, strings.ToLower(phrase)) {
			return true
		}
	}
	return false
}

const multihopLicenseNote = "MultiHop-RAG (yixuantt, ODC-BY) built on ~255k TIMES/NYT-derived news " +
	"articles; HF distribution carries the 609-article evidence-connected corpus. Cite arXiv:2401.15391."

func MultiHopCacheRoot() string { return filepath.Join(benchmarkCacheRoot(), "multihop") }

func LoadMultiHop(offline bool) (BenchmarkData, error) {
	root := MultiHopCacheRoot()
	files := map[string]string{
		"corpus.json":      "https://hf-mirror.com/datasets/yixuantt/MultiHopRAG/resolve/main/corpus.json",
		"MultiHopRAG.json": "https://hf-mirror.com/datasets/yixuantt/MultiHopRAG/resolve/main/MultiHopRAG.json",
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return BenchmarkData{}, err
	}
	for name, url := range files {
		target := filepath.Join(root, name)
		if info, err := os.Stat(target); err == nil && info.Size() > 100000 {
			continue
		}
		if offline {
			return BenchmarkData{}, fmt.Errorf("MultiHopRAG file missing: %s", target)
		}
		if err := downloadFile(url, target); err != nil {
			return BenchmarkData{}, err
		}
	}
	corpusRaw, err := os.ReadFile(filepath.Join(root, "corpus.json"))
	if err != nil {
		return BenchmarkData{}, err
	}
	queryRaw, err := os.ReadFile(filepath.Join(root, "MultiHopRAG.json"))
	if err != nil {
		return BenchmarkData{}, err
	}
	var corpusRows []map[string]any
	var queryRows []map[string]any
	if err := json.Unmarshal(corpusRaw, &corpusRows); err != nil {
		return BenchmarkData{}, err
	}
	if err := json.Unmarshal(queryRaw, &queryRows); err != nil {
		return BenchmarkData{}, err
	}
	docs := make([]BenchmarkDoc, 0, len(corpusRows))
	for index, row := range corpusRows {
		docID := stringOr(row["url"])
		if docID == "" {
			docID = fmt.Sprintf("doc-%d", index)
		}
		docs = append(docs, BenchmarkDoc{DocID: docID, Title: stringOr(row["title"]), Text: stringOr(row["body"])})
	}
	queries := []BenchmarkQuery{}
	qrels := map[string]map[string]int{}
	answers := map[string]string{}
	nullIDs := map[string]bool{}
	for index, row := range queryRows {
		queryID := strconv.Itoa(index)
		queries = append(queries, BenchmarkQuery{QueryID: queryID, Text: stringOr(row["query"])})
		answers[queryID] = stringOr(row["answer"])
		if stringOr(row["question_type"]) == "null_query" {
			nullIDs[queryID] = true
		}
		qrels[queryID] = map[string]int{}
		if evidence, ok := row["evidence_list"].([]any); ok {
			for _, item := range evidence {
				entry, _ := item.(map[string]any)
				if url := stringOr(entry["url"]); url != "" {
					qrels[queryID][url] = 1
				}
			}
		}
	}
	return BenchmarkData{
		Suite: "multihop", Dataset: "MultiHopRAG", Docs: docs, Queries: queries,
		Qrels: qrels, LicenseNote: multihopLicenseNote, Answers: answers, NullQueryIDs: nullIDs,
	}, nil
}

type DatasetRef struct {
	Loader  string
	BEIR    *BEIRDatasetSpec
	Display string
}

type SuiteSpec struct {
	Name        string
	Description string
	Datasets    []DatasetRef
	Notes       []string
}

type LoadedDataset struct {
	Ref  DatasetRef
	Data BenchmarkData
}

func BenchmarkSuites() map[string]SuiteSpec {
	return map[string]SuiteSpec{
		"beir-lite": {
			Name: "beir-lite",
			Description: "Small BEIR retrieval benchmark (NFCorpus / SciFact / ArguAna). " +
				"Official protocol: document-level indexing, dense retrieval, NDCG@10 primary. No LLM calls.",
			Datasets: []DatasetRef{
				{Loader: "beir", BEIR: &BEIRDatasetSpec{Name: "nfcorpus", Display: "NFCorpus"}, Display: "NFCorpus"},
				{Loader: "beir", BEIR: &BEIRDatasetSpec{Name: "scifact", Display: "SciFact"}, Display: "SciFact"},
				{Loader: "beir", BEIR: &BEIRDatasetSpec{Name: "arguana", Display: "ArguAna"}, Display: "ArguAna"},
			},
			Notes: []string{
				"dense mode is leaderboard-comparable; hybrid mode (RRF over dense+BM25) is this project's own stack and reported separately",
				"default embedding model is zh-focused; pass --embedding-model with an English model for meaningful BEIR scores",
			},
		},
		"multihop": {
			Name:        "multihop",
			Description: "MultiHop-RAG (arXiv 2401.15391): 2556 multi-hop queries over a 609-article evidence-connected news corpus. No LLM calls.",
			Datasets:    []DatasetRef{{Loader: "multihop", Display: "MultiHopRAG"}},
			Notes: []string{
				"evidence qrels keyed by article url — exact doc-id matching",
				"null_query rows have empty qrels and are skipped by the metric average",
			},
		},
	}
}

func LoadSuiteDatasets(suite SuiteSpec, only []string, offline bool) ([]LoadedDataset, error) {
	wanted := map[string]bool{}
	for _, name := range only {
		wanted[strings.ToLower(name)] = true
	}
	loaded := []LoadedDataset{}
	for _, ref := range suite.Datasets {
		if len(wanted) > 0 && !wanted[strings.ToLower(ref.Display)] {
			continue
		}
		var data BenchmarkData
		var err error
		switch ref.Loader {
		case "beir":
			data, err = LoadBEIRDataset(*ref.BEIR, offline)
		case "multihop":
			data, err = LoadMultiHop(offline)
		default:
			err = fmt.Errorf("unknown loader: %s", ref.Loader)
		}
		if err != nil {
			return nil, err
		}
		loaded = append(loaded, LoadedDataset{Ref: ref, Data: data})
	}
	if len(loaded) == 0 {
		available := []string{}
		for _, ref := range suite.Datasets {
			available = append(available, ref.Display)
		}
		return nil, fmt.Errorf("no datasets matched (requested: %v). Available in '%s': %s",
			only, suite.Name, strings.Join(available, ", "))
	}
	return loaded, nil
}

func nowRFC3339() string { return time.Now().UTC().Format(time.RFC3339) }
