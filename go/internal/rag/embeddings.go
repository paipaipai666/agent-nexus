package rag

import (
	"encoding/binary"
	"math"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/crypto/blake2b"
)

const VectorDim = 512

var fallbackTokenPattern = regexp.MustCompile(`[\x{4e00}-\x{9fff}]+|[a-z0-9_]+`)
var cjkPattern = regexp.MustCompile(`^[\x{4e00}-\x{9fff}]+$`)

type Embedder interface {
	Encode(text string, normalize bool) ([]float32, error)
}

type FallbackEmbedder struct {
	Dim int
}

func NewFallbackEmbedder() *FallbackEmbedder {
	return &FallbackEmbedder{Dim: VectorDim}
}

func (e *FallbackEmbedder) Encode(text string, normalize bool) ([]float32, error) {
	dim := e.Dim
	if dim <= 0 {
		dim = VectorDim
	}
	vector := make([]float32, dim)
	for _, token := range fallbackTokenize(text) {
		hash, _ := blake2b.New(8, nil)
		hash.Write([]byte(token))
		digest := hash.Sum(nil)
		index := binary.BigEndian.Uint64(digest) % uint64(dim)
		vector[index] += 1
	}
	if normalize {
		norm := 0.0
		for _, value := range vector {
			norm += float64(value * value)
		}
		if norm > 0 {
			norm = math.Sqrt(norm)
			for index := range vector {
				vector[index] = float32(float64(vector[index]) / norm)
			}
		}
	}
	return vector, nil
}

func fallbackTokenize(text string) []string {
	normalized := strings.ToLower(strings.TrimSpace(text))
	if normalized == "" {
		return []string{}
	}
	rawTokens := fallbackTokenPattern.FindAllString(normalized, -1)
	if len(rawTokens) == 0 {
		return []string{normalized}
	}
	tokens := []string{}
	for _, token := range rawTokens {
		if cjkPattern.MatchString(token) {
			chars := []rune{}
			for _, char := range token {
				if !unicode.IsSpace(char) {
					chars = append(chars, char)
				}
			}
			for _, char := range chars {
				tokens = append(tokens, string(char))
			}
			if len(chars) >= 2 {
				for index := 0; index+1 < len(chars); index++ {
					tokens = append(tokens, string(chars[index:index+2]))
				}
			}
			if len(chars) >= 3 {
				for index := 0; index+2 < len(chars); index++ {
					tokens = append(tokens, string(chars[index:index+3]))
				}
			}
			continue
		}
		tokens = append(tokens, token)
	}
	if len(tokens) == 0 {
		return []string{normalized}
	}
	return tokens
}
