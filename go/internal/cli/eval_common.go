package cli

import (
	"fmt"
	"net/url"
	"strings"
)

func FormatCI(score float64, interval []float64) string {
	if len(interval) == 2 {
		return fmt.Sprintf("%.3f [%.2f-%.2f]", score, interval[0], interval[1])
	}
	return fmt.Sprintf("%.3f", score)
}

func FormatPct(score float64) string { return fmt.Sprintf("%.1f%%", score*100) }

func TextSetting(value any, fallback string) string {
	if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	return fallback
}

func EndpointMode(baseURL string) string {
	parsed, err := url.Parse(baseURL)
	if err != nil {
		return "unknown"
	}
	host := strings.ToLower(parsed.Hostname())
	switch host {
	case "localhost", "127.0.0.1", "::1":
		return "local"
	case "":
		return "unknown"
	default:
		return "remote"
	}
}

func DetectEmbeddingDevice() string { return "cpu" }
