package eval

import "math"

func NDCGAtK(ranking []string, docScores map[string]int, k int) float64 {
	ideal := []int{}
	for _, rel := range docScores {
		if rel > 0 {
			ideal = append(ideal, rel)
		}
	}
	for left := 0; left < len(ideal); left++ {
		for right := left + 1; right < len(ideal); right++ {
			if ideal[right] > ideal[left] {
				ideal[left], ideal[right] = ideal[right], ideal[left]
			}
		}
	}
	if len(ideal) > k {
		ideal = ideal[:k]
	}
	if len(ideal) == 0 {
		return 0
	}
	dcg := 0.0
	for rank, documentID := range ranking {
		if rank >= k {
			break
		}
		if rel := docScores[documentID]; rel > 0 {
			dcg += float64(rel) / math.Log2(float64(rank)+2)
		}
	}
	idcg := 0.0
	for rank, level := range ideal {
		idcg += float64(level) / math.Log2(float64(rank)+2)
	}
	if idcg == 0 {
		return 0
	}
	return dcg / idcg
}

func AveragePrecision(ranking []string, relevant map[string]bool) float64 {
	if len(relevant) == 0 {
		return 0
	}
	hits := 0
	total := 0.0
	for rank, documentID := range ranking {
		if relevant[documentID] {
			hits++
			total += float64(hits) / float64(rank+1)
		}
	}
	return total / float64(len(relevant))
}

func RecallAtK(ranking []string, relevant map[string]bool, k int) float64 {
	if len(relevant) == 0 {
		return 0
	}
	retrieved := map[string]bool{}
	for rank, documentID := range ranking {
		if rank >= k {
			break
		}
		if relevant[documentID] {
			retrieved[documentID] = true
		}
	}
	return float64(len(retrieved)) / float64(len(relevant))
}

func PrecisionAtK(ranking []string, relevant map[string]bool, k int) float64 {
	if k <= 0 {
		return 0
	}
	retrieved := 0
	for rank, documentID := range ranking {
		if rank >= k {
			break
		}
		if relevant[documentID] {
			retrieved++
		}
	}
	return float64(retrieved) / float64(k)
}

func HitsAtK(ranking []string, relevant map[string]bool, k int) float64 {
	if len(relevant) == 0 {
		return 0
	}
	for rank, documentID := range ranking {
		if rank >= k {
			break
		}
		if relevant[documentID] {
			return 1
		}
	}
	return 0
}

func ScoreRankings(rankings map[string][]string, qrels map[string]map[string]int, k int, recallKs ...int) (map[string]float64, int) {
	if k <= 0 {
		k = 10
	}
	if len(recallKs) == 0 {
		recallKs = []int{100}
	}
	ndcgs := []float64{}
	aps := []float64{}
	hits := []float64{}
	precisions := []float64{}
	reciprocals := []float64{}
	recalls := map[int][]float64{}
	for _, rk := range recallKs {
		recalls[rk] = []float64{}
	}
	withRels := 0
	for queryID, docScores := range qrels {
		ranking := rankings[queryID]
		relevant := map[string]bool{}
		for documentID, rel := range docScores {
			if rel >= 1 {
				relevant[documentID] = true
			}
		}
		if len(relevant) == 0 {
			continue
		}
		withRels++
		ndcgs = append(ndcgs, NDCGAtK(ranking, docScores, k))
		aps = append(aps, AveragePrecision(ranking, relevant))
		hits = append(hits, HitsAtK(ranking, relevant, k))
		precisions = append(precisions, PrecisionAtK(ranking, relevant, k))
		reciprocal := 0.0
		for rank, documentID := range ranking {
			if rank >= k {
				break
			}
			if relevant[documentID] {
				reciprocal = 1 / float64(rank+1)
				break
			}
		}
		reciprocals = append(reciprocals, reciprocal)
		for _, rk := range recallKs {
			recalls[rk] = append(recalls[rk], RecallAtK(ranking, relevant, rk))
		}
	}
	mean := func(values []float64) float64 {
		if len(values) == 0 {
			return 0
		}
		total := 0.0
		for _, value := range values {
			total += value
		}
		return total / float64(len(values))
	}
	metrics := map[string]float64{
		"map": mean(aps), "hits@" + itoa(k): mean(hits), "precision@" + itoa(k): mean(precisions),
		"ndcg@" + itoa(k): mean(ndcgs), "mrr": mean(reciprocals),
	}
	metrics["hit_rate"] = metrics["hits@"+itoa(k)]
	for _, rk := range recallKs {
		metrics["recall@"+itoa(rk)] = mean(recalls[rk])
	}
	return metrics, withRels
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	digits := []byte{}
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}
