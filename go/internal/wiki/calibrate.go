package wiki

import (
	"encoding/json"
	"math"
	"sort"
)

type CalibrationSample struct {
	StatementID string   `json:"statement_id"`
	Text        string   `json:"text"`
	SourceTexts []string `json:"source_texts"`
	HumanLabel  string   `json:"human_label"`
}

type CalibrationThresholds struct {
	JaccardDirectQuote float64 `json:"jaccard_direct_quote"`
	JaccardParaphrase  float64 `json:"jaccard_paraphrase"`
	CosineParaphrase   float64 `json:"cosine_paraphrase"`
	CosineSource       float64 `json:"cosine_source"`
}

type CalibrationResult struct {
	Thresholds      CalibrationThresholds `json:"thresholds"`
	ConfusionMatrix map[string]any        `json:"confusion_matrix"`
	Rounds          int                   `json:"rounds"`
	Samples         int                   `json:"samples"`
}

var trustRanks = map[string]int{
	"direct_quote": 3, "paraphrase": 2, "cross_reference": 1, "synthesis": 0,
}

func (s *Service) Calibrate(samples []CalibrationSample) CalibrationResult {
	if len(samples) == 0 {
		return CalibrationResult{
			Thresholds:      CalibrationThresholds{0.6, 0.4, 0.7, 0.35},
			ConfusionMatrix: map[string]any{"false_degradation_rate": 0.0, "miss_rate": 0.0},
			Rounds:          0, Samples: 0,
		}
	}
	directValues := []float64{0.5, 0.55, 0.6, 0.65, 0.7, 0.75, 0.8}
	paraphraseValues := []float64{0.3, 0.35, 0.4, 0.45, 0.5, 0.55}
	cosineValues := []float64{0.5, 0.6, 0.7, 0.8, 0.85}
	best := CalibrationThresholds{0.6, 0.4, 0.7, 0.35}
	bestScore := math.MaxInt
	misclassified := 0
	for _, direct := range directValues {
		for _, paraphrase := range paraphraseValues {
			if paraphrase >= direct {
				continue
			}
			for _, cosine := range cosineValues {
				thresholds := CalibrationThresholds{direct, paraphrase, cosine, 0.35}
				score, mistakes := evaluateThresholds(samples, thresholds, s.Embedder)
				if score < bestScore {
					bestScore = score
					best = thresholds
					misclassified = mistakes
				}
			}
		}
	}
	falseDegradation := 0
	miss := 0
	for _, sample := range samples {
		predicted := predictLevel(sample, best, s.Embedder)
		humanRank := trustRanks[sample.HumanLabel]
		predictedRank := trustRanks[predicted]
		if predictedRank < humanRank {
			falseDegradation++
		}
		if predictedRank > humanRank {
			miss++
		}
	}
	total := float64(len(samples))
	result := CalibrationResult{
		Thresholds: best,
		ConfusionMatrix: map[string]any{
			"false_degradation_rate": float64(falseDegradation) / total,
			"miss_rate":              float64(miss) / total,
			"misclassified":          misclassified,
		},
		Rounds:  len(directValues) * len(paraphraseValues) * len(cosineValues),
		Samples: len(samples),
	}
	if s.Store != nil {
		_ = s.Store.SaveCalibration(
			map[string]any{
				"jaccard_direct_quote": result.Thresholds.JaccardDirectQuote,
				"jaccard_paraphrase":   result.Thresholds.JaccardParaphrase,
				"cosine_paraphrase":    result.Thresholds.CosineParaphrase,
				"cosine_source":        result.Thresholds.CosineSource,
			}, result.ConfusionMatrix, len(samples))
	}
	return result
}

func evaluateThresholds(samples []CalibrationSample, thresholds CalibrationThresholds, embedder interface {
	Encode(string, bool) ([]float32, error)
}) (int, int) {
	mistakes := 0
	errorTotal := 0
	for _, sample := range samples {
		predicted := predictLevelWith(sample, thresholds, embedder)
		humanRank := trustRanks[sample.HumanLabel]
		predictedRank := trustRanks[predicted]
		if predictedRank != humanRank {
			mistakes++
			errorTotal += absInt(predictedRank - humanRank)
		}
	}
	return errorTotal*100 + mistakes, mistakes
}

func predictLevel(sample CalibrationSample, thresholds CalibrationThresholds, embedder interface {
	Encode(string, bool) ([]float32, error)
}) string {
	return predictLevelWith(sample, thresholds, embedder)
}

func predictLevelWith(sample CalibrationSample, thresholds CalibrationThresholds, embedder interface {
	Encode(string, bool) ([]float32, error)
}) string {
	if len(sample.SourceTexts) == 0 {
		return "synthesis"
	}
	primary := sample.SourceTexts[0]
	jaccard := jaccardSimilarity(sample.Text, primary)
	if jaccard >= thresholds.JaccardDirectQuote {
		return "direct_quote"
	}
	cosine := cosineSimilarityWith(sample.Text, primary, embedder)
	if jaccard >= thresholds.JaccardParaphrase && cosine >= thresholds.CosineParaphrase {
		return "paraphrase"
	}
	if cosine >= thresholds.CosineParaphrase {
		return "paraphrase"
	}
	valid := 0
	for _, source := range sample.SourceTexts {
		if cosineSimilarityWith(sample.Text, source, embedder) >= thresholds.CosineSource {
			valid++
		}
	}
	if valid > 1 {
		return "cross_reference"
	}
	if valid == 1 {
		return "paraphrase"
	}
	return "synthesis"
}

func cosineSimilarityWith(a, b string, embedder interface {
	Encode(string, bool) ([]float32, error)
}) float64 {
	if embedder == nil {
		return 0
	}
	vecA, errA := embedder.Encode(a, true)
	vecB, errB := embedder.Encode(b, true)
	if errA != nil || errB != nil || len(vecA) != len(vecB) {
		return 0
	}
	dot, normA, normB := 0.0, 0.0, 0.0
	for index := range vecA {
		dot += float64(vecA[index] * vecB[index])
		normA += float64(vecA[index] * vecA[index])
		normB += float64(vecB[index] * vecB[index])
	}
	if normA == 0 || normB == 0 {
		return 0
	}
	return dot / (math.Sqrt(normA) * math.Sqrt(normB))
}

func absInt(value int) int {
	if value < 0 {
		return -value
	}
	return value
}

func ParseCalibrationSamples(raw []byte) ([]CalibrationSample, error) {
	var samples []CalibrationSample
	if err := json.Unmarshal(raw, &samples); err != nil {
		return nil, err
	}
	sort.SliceStable(samples, func(i, j int) bool { return samples[i].StatementID < samples[j].StatementID })
	return samples, nil
}
