package rag

import (
	"math"
	"reflect"
	"testing"
)

func TestFallbackEmbedderEncodeSingle(t *testing.T) {
	model := NewFallbackEmbedder()
	vector, err := model.Encode("hello world", true)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	if len(vector) != VectorDim {
		t.Fatalf("dimension: got %d want %d", len(vector), VectorDim)
	}
	for index, value := range vector {
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			t.Fatalf("non-finite value at %d: %v", index, value)
		}
	}
}

func TestFallbackEmbedderDeterministic(t *testing.T) {
	model := NewFallbackEmbedder()
	first, _ := model.Encode("same input text", true)
	second, _ := model.Encode("same input text", true)
	if !reflect.DeepEqual(first, second) {
		t.Fatal("encode is not deterministic")
	}
}

func TestFallbackEmbedderNormalized(t *testing.T) {
	model := NewFallbackEmbedder()
	vector, err := model.Encode("some text for normalization", true)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	norm := 0.0
	for _, value := range vector {
		norm += float64(value * value)
	}
	if math.Abs(math.Sqrt(norm)-1.0) > 1e-6 {
		t.Fatalf("norm: %v", math.Sqrt(norm))
	}
}

func TestFallbackEmbedderNonNormalized(t *testing.T) {
	model := NewFallbackEmbedder()
	vector, err := model.Encode("no normalization", false)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	norm := 0.0
	nonZero := false
	for _, value := range vector {
		norm += float64(value * value)
		if value != 0 {
			nonZero = true
		}
	}
	if norm <= 1.0 && nonZero {
		t.Fatalf("expected unnormalized vector, norm %v", norm)
	}
}

func TestFallbackEmbedderEmptyText(t *testing.T) {
	model := NewFallbackEmbedder()
	vector, err := model.Encode("   ", true)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	if len(vector) != VectorDim {
		t.Fatalf("dimension: got %d", len(vector))
	}
	for index, value := range vector {
		if value != 0 {
			t.Fatalf("expected zero vector, value %v at %d", value, index)
		}
	}
}

func TestFallbackTokenize(t *testing.T) {
	cases := []struct {
		name string
		text string
		want []string
	}{
		{"cjk chars bigrams trigrams", "你好世界", []string{"你", "好", "世", "界", "你好", "世界", "你好世", "好世界"}},
		{"latin tokens", "hello world test", []string{"hello", "world", "test"}},
		{"mixed", "hello你好world", []string{"hello", "你", "好", "你好", "world"}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			tokens := fallbackTokenize(testCase.text)
			for _, want := range testCase.want {
				if !containsString(tokens, want) {
					t.Fatalf("missing token %q in %#v", want, tokens)
				}
			}
		})
	}
}

func TestFallbackTokenizeEmpty(t *testing.T) {
	for _, input := range []string{"", "   "} {
		if tokens := fallbackTokenize(input); len(tokens) != 0 {
			t.Fatalf("%q: want empty tokens, got %#v", input, tokens)
		}
	}
}

func TestFallbackTokenizePunctuationOnly(t *testing.T) {
	if tokens := fallbackTokenize("...!!!"); len(tokens) < 1 {
		t.Fatalf("want fallback token, got %#v", tokens)
	}
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
