package eval

import (
	"math"
	"sort"
	"strconv"
)

func PassAtK(n, c, k int) float64 {
	if n <= 0 || k <= 0 || c <= 0 {
		return 0
	}
	if k > n {
		k = n
	}
	if c >= n {
		return 1
	}
	numerator := logCombination(n-c, k)
	denominator := logCombination(n, k)
	if math.IsInf(numerator, -1) {
		return 1
	}
	return 1 - math.Exp(numerator-denominator)
}

func logCombination(n, k int) float64 {
	if k < 0 || k > n {
		return math.Inf(-1)
	}
	if k == 0 || k == n {
		return 0
	}
	nValue, _ := math.Lgamma(float64(n) + 1)
	kValue, _ := math.Lgamma(float64(k) + 1)
	nkValue, _ := math.Lgamma(float64(n-k) + 1)
	return nValue - kValue - nkValue
}

func PassHatK(successRate float64, k int) float64 {
	if k <= 0 || successRate <= 0 {
		return 0
	}
	if successRate >= 1 {
		return 1
	}
	return math.Pow(successRate, float64(k))
}

func ComputePassMetrics(trials, successes int) map[string]any {
	successRate := 0.0
	if trials > 0 {
		successRate = float64(successes) / float64(trials)
	}
	result := map[string]any{"success_rate": successRate}
	for _, k := range []int{1, 3, 5, 10} {
		if k <= trials {
			result["pass_at_"+strconv.Itoa(k)] = PassAtK(trials, successes, k)
		} else {
			result["pass_at_"+strconv.Itoa(k)] = nil
		}
	}
	for _, k := range []int{1, 3, 5, 10} {
		result["pass_hat_"+strconv.Itoa(k)] = PassHatK(successRate, k)
	}
	return result
}

func TrialConsistency(scores []float64) map[string]float64 {
	if len(scores) == 0 {
		return map[string]float64{"mean": 0, "std": 0, "min": 0, "max": 0, "p5": 0, "p95": 0, "iqr": 0}
	}
	values := append([]float64(nil), scores...)
	sort.Float64s(values)
	mean := 0.0
	for _, value := range values {
		mean += value
	}
	mean /= float64(len(values))
	variance := 0.0
	for _, value := range values {
		variance += (value - mean) * (value - mean)
	}
	variance /= float64(len(values))
	percentile := func(p float64) float64 {
		index := p * float64(len(values)-1)
		lower := int(math.Floor(index))
		upper := int(math.Ceil(index))
		if lower == upper {
			return values[lower]
		}
		fraction := index - float64(lower)
		return values[lower]*(1-fraction) + values[upper]*fraction
	}
	return map[string]float64{
		"mean": mean, "std": math.Sqrt(variance), "min": values[0], "max": values[len(values)-1],
		"p5": percentile(0.05), "p95": percentile(0.95), "iqr": percentile(0.75) - percentile(0.25),
	}
}

func SaturationScore(passRates []float64, difficulty map[string]float64) map[string]any {
	if len(passRates) == 0 {
		return map[string]any{
			"saturation": 0.0, "is_saturated": false,
			"difficulty_distribution": difficultyOrEmpty(difficulty), "upgrade_suggestion": nil,
		}
	}
	total := 0.0
	for _, rate := range passRates {
		total += rate
	}
	saturation := total / float64(len(passRates))
	var suggestion any
	if saturation >= 0.95 {
		suggestion = "Eval 已饱和 (>=95% 通过率)。建议添加更难的任务或将已通过的任务 graduated 到 regression suite。"
	} else if saturation >= 0.80 {
		suggestion = "Eval 接近饱和 (>=80% 通过率)。考虑添加更难的任务。"
	}
	return map[string]any{
		"saturation": saturation, "is_saturated": saturation >= 0.95,
		"difficulty_distribution": difficultyOrEmpty(difficulty), "upgrade_suggestion": suggestion,
	}
}

func difficultyOrEmpty(value map[string]float64) map[string]float64 {
	if value == nil {
		return map[string]float64{}
	}
	return value
}

func Spearman(first, second []float64) (float64, float64) {
	n := len(first)
	if n < 3 || n != len(second) {
		return 0, 1
	}
	rank := func(values []float64) []float64 {
		indices := make([]int, len(values))
		for index := range indices {
			indices[index] = index
		}
		sort.Slice(indices, func(a, b int) bool { return values[indices[a]] < values[indices[b]] })
		ranks := make([]float64, len(values))
		for position, index := range indices {
			ranks[index] = float64(position + 1)
		}
		return ranks
	}
	rankFirst := rank(first)
	rankSecond := rank(second)
	sumSquared := 0.0
	for index := range rankFirst {
		delta := rankFirst[index] - rankSecond[index]
		sumSquared += delta * delta
	}
	rho := 1 - 6*sumSquared/float64(n*(n*n-1))
	if rho > 1 {
		rho = 1
	} else if rho < -1 {
		rho = -1
	}
	return math.Round(rho*10000) / 10000, approximatePValue(rho, n)
}

func Pearson(first, second []float64) (float64, float64) {
	n := len(first)
	if n < 3 || n != len(second) {
		return 0, 1
	}
	meanFirst, meanSecond := 0.0, 0.0
	for index := 0; index < n; index++ {
		meanFirst += first[index]
		meanSecond += second[index]
	}
	meanFirst /= float64(n)
	meanSecond /= float64(n)
	numerator, sumFirst, sumSecond := 0.0, 0.0, 0.0
	for index := 0; index < n; index++ {
		deltaFirst := first[index] - meanFirst
		deltaSecond := second[index] - meanSecond
		numerator += deltaFirst * deltaSecond
		sumFirst += deltaFirst * deltaFirst
		sumSecond += deltaSecond * deltaSecond
	}
	if sumFirst == 0 || sumSecond == 0 {
		return 0, 1
	}
	r := numerator / math.Sqrt(sumFirst*sumSecond)
	return math.Round(r*10000) / 10000, approximatePValue(r, n)
}

func approximatePValue(r float64, n int) float64 {
	if math.Abs(r) >= 1 || n <= 2 {
		return 0
	}
	t := r * math.Sqrt(float64(n-2)/(1-r*r))
	// Two-sided normal approximation; Python returns 0 without scipy.
	z := math.Abs(t)
	p := 2 * (1 - 0.5*(1+math.Erf(z/math.Sqrt2)))
	return math.Round(p*10000) / 10000
}
