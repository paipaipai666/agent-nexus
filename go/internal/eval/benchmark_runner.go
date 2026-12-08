package eval

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
	"unicode"
)

type BenchmarkEncoder interface {
	Encode(text string, normalize bool) ([]float32, error)
}

type ConcurrentBenchmarkEncoder interface {
	EncodeConcurrent(texts []string, normalize bool) ([][]float32, error)
}

type BenchmarkIndex struct {
	Data      BenchmarkData
	Encoder   BenchmarkEncoder
	texts     map[string]string
	docOrder  []string
	vectors   map[string][]float32
	tf        map[string]map[string]float64
	postings  map[string][]string
	docLength map[string]int
	avgLength float64
	idf       map[string]float64
}

func NewBenchmarkIndex(data BenchmarkData, encoder BenchmarkEncoder) *BenchmarkIndex {
	return &BenchmarkIndex{Data: data, Encoder: encoder, texts: map[string]string{}, vectors: map[string][]float32{}}
}

func (i *BenchmarkIndex) Build() error {
	i.texts = map[string]string{}
	i.docOrder = make([]string, 0, len(i.Data.Docs))
	i.tf = map[string]map[string]float64{}
	i.postings = map[string][]string{}
	i.docLength = map[string]int{}
	totalLength := 0
	docTexts := make([]string, 0, len(i.Data.Docs))
	for _, doc := range i.Data.Docs {
		text := doc.IndexedText()
		i.texts[doc.DocID] = text
		i.docOrder = append(i.docOrder, doc.DocID)
		docTexts = append(docTexts, text)
		frequencies := map[string]float64{}
		tokens := benchmarkTokens(text)
		for _, token := range tokens {
			frequencies[token]++
		}
		i.tf[doc.DocID] = frequencies
		for token := range frequencies {
			i.postings[token] = append(i.postings[token], doc.DocID)
		}
		i.docLength[doc.DocID] = len(tokens)
		totalLength += len(tokens)
	}
	if i.Encoder != nil {
		if concurrent, ok := i.Encoder.(ConcurrentBenchmarkEncoder); ok {
			vectors, err := concurrent.EncodeConcurrent(docTexts, true)
			if err != nil {
				return err
			}
			for index, docID := range i.docOrder {
				i.vectors[docID] = vectors[index]
			}
		} else {
			for index, docID := range i.docOrder {
				vector, err := i.Encoder.Encode(docTexts[index], true)
				if err != nil {
					return err
				}
				i.vectors[docID] = vector
			}
		}
	}
	if len(i.docOrder) > 0 {
		i.avgLength = float64(totalLength) / float64(len(i.docOrder))
	}
	documentFrequency := map[string]int{}
	for _, frequencies := range i.tf {
		for token := range frequencies {
			documentFrequency[token]++
		}
	}
	i.idf = map[string]float64{}
	totalDocs := float64(len(i.docOrder))
	for token, frequency := range documentFrequency {
		i.idf[token] = math.Log(1 + (totalDocs-float64(frequency)+0.5)/(float64(frequency)+0.5))
	}
	return nil
}

func benchmarkTokens(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(char rune) bool {
		return !unicode.IsLetter(char) && !unicode.IsDigit(char)
	})
}

func (i *BenchmarkIndex) ContextsFor(docIDs []string) []string {
	out := []string{}
	for _, id := range docIDs {
		if text, ok := i.texts[id]; ok {
			out = append(out, text)
		}
	}
	return out
}

func (i *BenchmarkIndex) bm25(query string, topK int) []string {
	tokens := benchmarkTokens(query)
	scores := map[string]float64{}
	for _, token := range tokens {
		idf := i.idf[token]
		if idf == 0 {
			continue
		}
		for _, docID := range i.postings[token] {
			frequency := i.tf[docID][token]
			if frequency == 0 {
				continue
			}
			length := float64(i.docLength[docID])
			numerator := frequency * 2.2
			denominator := frequency + 1.2*(0.25+0.75*length/math.Max(i.avgLength, 1))
			scores[docID] += idf * numerator / denominator
		}
	}
	ranked := make([]string, 0, len(scores))
	for docID := range scores {
		ranked = append(ranked, docID)
	}
	sort.Slice(ranked, func(a, b int) bool {
		left, right := scores[ranked[a]], scores[ranked[b]]
		if left == right {
			return ranked[a] < ranked[b]
		}
		return left > right
	})
	if topK > 0 && len(ranked) > topK {
		ranked = ranked[:topK]
	}
	return ranked
}

func (i *BenchmarkIndex) dense(query string, depth int) ([]string, error) {
	if i.Encoder == nil {
		return nil, fmt.Errorf("dense mode requires an embedding encoder")
	}
	vector, err := i.Encoder.Encode(query, true)
	if err != nil {
		return nil, err
	}
	return i.denseVector(vector, depth), nil
}

func (i *BenchmarkIndex) denseVector(vector []float32, depth int) []string {
	type scored struct {
		id    string
		score float32
	}
	values := make([]scored, 0, len(i.docOrder))
	for _, docID := range i.docOrder {
		values = append(values, scored{id: docID, score: cosineFloat32(vector, i.vectors[docID])})
	}
	sort.Slice(values, func(a, b int) bool {
		if values[a].score == values[b].score {
			return values[a].id < values[b].id
		}
		return values[a].score > values[b].score
	})
	if depth > 0 && len(values) > depth {
		values = values[:depth]
	}
	out := make([]string, len(values))
	for index, value := range values {
		out[index] = value.id
	}
	return out
}

func cosineFloat32(first, second []float32) float32 {
	limit := len(first)
	if len(second) < limit {
		limit = len(second)
	}
	total := float32(0)
	for index := 0; index < limit; index++ {
		total += first[index] * second[index]
	}
	return total
}

func (i *BenchmarkIndex) RetrieveAll(queries []string, mode string, depth int) ([][]string, error) {
	if mode != "dense" && mode != "hybrid" && mode != "sparse" {
		return nil, fmt.Errorf("unknown retrieval mode '%s'. Choose from dense, hybrid, sparse", mode)
	}
	ranked := make([][]string, 0, len(queries))
	if mode == "sparse" {
		for _, query := range queries {
			ranked = append(ranked, i.bm25(query, depth))
		}
		return ranked, nil
	}
	var queryVectors [][]float32
	if concurrent, ok := i.Encoder.(ConcurrentBenchmarkEncoder); ok {
		vectors, err := concurrent.EncodeConcurrent(queries, true)
		if err != nil {
			return nil, err
		}
		queryVectors = vectors
	}
	for index, query := range queries {
		var denseRanking []string
		var err error
		if queryVectors != nil {
			denseRanking = i.denseVector(queryVectors[index], depth)
		} else {
			denseRanking, err = i.dense(query, depth)
		}
		if err != nil {
			return nil, err
		}
		if mode == "dense" {
			ranked = append(ranked, denseRanking)
			continue
		}
		sparse := i.bm25(query, depth)
		fused := reciprocalRankFusion(denseRanking, sparse, 60)
		ranked = append(ranked, fused)
	}
	return ranked, nil
}

func reciprocalRankFusion(dense, sparse []string, k int) []string {
	scores := map[string]float64{}
	for rank, id := range dense {
		scores[id] += 1 / float64(k+rank+1)
	}
	for rank, id := range sparse {
		scores[id] += 1 / float64(k+rank+1)
	}
	ids := make([]string, 0, len(scores))
	for id := range scores {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(a, b int) bool {
		if scores[ids[a]] == scores[ids[b]] {
			return ids[a] < ids[b]
		}
		return scores[ids[a]] > scores[ids[b]]
	})
	return ids
}

func RunBenchmarkRetrieval(data BenchmarkData, encoder BenchmarkEncoder, mode string, depth, k int, embeddingModel string) (DatasetResult, error) {
	started := time.Now()
	index := NewBenchmarkIndex(data, encoder)
	if err := index.Build(); err != nil {
		return DatasetResult{}, err
	}
	queries := make([]string, len(data.Queries))
	for position, query := range data.Queries {
		queries[position] = query.Text
	}
	ranked, err := index.RetrieveAll(queries, mode, depth)
	if err != nil {
		return DatasetResult{}, err
	}
	rankings := map[string][]string{}
	for position, query := range data.Queries {
		if position < len(ranked) {
			rankings[query.QueryID] = ranked[position]
		}
	}
	metrics, withRels := ScoreRankings(rankings, data.Qrels, k, 100)
	return DatasetResult{
		Suite: data.Suite, Dataset: data.Dataset, Mode: mode, EmbeddingModel: embeddingModel,
		NDocs: len(data.Docs), NQueries: len(data.Queries), NQueriesWithRels: withRels,
		Depth: depth, Metrics: metrics, ElapsedSeconds: time.Since(started).Seconds(),
		LicenseNote: data.LicenseNote,
	}, nil
}
