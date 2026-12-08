package rag

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/sugarme/tokenizer"
	"github.com/sugarme/tokenizer/decoder"
	"github.com/sugarme/tokenizer/model/wordpiece"
	"github.com/sugarme/tokenizer/normalizer"
	"github.com/sugarme/tokenizer/pretokenizer"
	"github.com/sugarme/tokenizer/processor"
)

type bertConfig struct {
	HiddenSize   int     `json:"hidden_size"`
	Layers       int     `json:"num_hidden_layers"`
	Heads        int     `json:"num_attention_heads"`
	Intermediate int     `json:"intermediate_size"`
	VocabSize    int     `json:"vocab_size"`
	MaxPositions int     `json:"max_position_embeddings"`
	TypeVocab    int     `json:"type_vocab_size"`
	LayerNormEps float64 `json:"layer_norm_eps"`
}

type bertLayer struct {
	queryWeight, queryBias     *tensor
	keyWeight, keyBias         *tensor
	valueWeight, valueBias     *tensor
	attnOutWeight, attnOutBias *tensor
	attnLNWeight, attnLNBias   *tensor
	interWeight, interBias     *tensor
	outWeight, outBias         *tensor
	outLNWeight, outLNBias     *tensor
}

type bertModel struct {
	config      bertConfig
	err         error
	tokenizer   *tokenizer.Tokenizer
	tokenMu     sync.Mutex
	word        *tensor
	position    *tensor
	tokenType   *tensor
	embLNWeight *tensor
	embLNBias   *tensor
	layers      []bertLayer
}

type BertEmbedder struct {
	dir      string
	fallback *FallbackEmbedder
	once     sync.Once
	model    *bertModel
	err      error
}

func NewEmbedder(modelName string) Embedder {
	if modelName == "" || !ModelCached(modelName) {
		return NewFallbackEmbedder()
	}
	directory, err := ModelCacheDir(modelName)
	if err != nil {
		return NewFallbackEmbedder()
	}
	return &BertEmbedder{dir: directory, fallback: NewFallbackEmbedder()}
}

func (e *BertEmbedder) load() {
	directory := e.dir
	rawConfig, err := os.ReadFile(filepath.Join(directory, "config.json"))
	if err != nil {
		e.err = err
		return
	}
	config := bertConfig{}
	if err := json.Unmarshal(rawConfig, &config); err != nil {
		e.err = err
		return
	}
	if config.HiddenSize == 0 || config.Layers == 0 || config.Heads == 0 {
		e.err = fmt.Errorf("unsupported embedding model config")
		return
	}
	tok, err := newBertTokenizer(filepath.Join(directory, "vocab.txt"))
	if err != nil {
		e.err = err
		return
	}
	file, err := loadSafetensors(filepath.Join(directory, "model.safetensors"))
	if err != nil {
		e.err = err
		return
	}
	model := &bertModel{config: config, tokenizer: tok}
	required := func(name string) *tensor {
		value, err := file.get(name)
		if err != nil && model.err == nil {
			model.err = err
		}
		return value
	}
	model.word = required("embeddings.word_embeddings.weight")
	model.position = required("embeddings.position_embeddings.weight")
	model.tokenType = required("embeddings.token_type_embeddings.weight")
	model.embLNWeight = required("embeddings.LayerNorm.weight")
	model.embLNBias = required("embeddings.LayerNorm.bias")
	for index := 0; index < config.Layers; index++ {
		prefix := fmt.Sprintf("encoder.layer.%d.", index)
		layer := bertLayer{
			queryWeight:   required(prefix + "attention.self.query.weight"),
			queryBias:     required(prefix + "attention.self.query.bias"),
			keyWeight:     required(prefix + "attention.self.key.weight"),
			keyBias:       required(prefix + "attention.self.key.bias"),
			valueWeight:   required(prefix + "attention.self.value.weight"),
			valueBias:     required(prefix + "attention.self.value.bias"),
			attnOutWeight: required(prefix + "attention.output.dense.weight"),
			attnOutBias:   required(prefix + "attention.output.dense.bias"),
			attnLNWeight:  required(prefix + "attention.output.LayerNorm.weight"),
			attnLNBias:    required(prefix + "attention.output.LayerNorm.bias"),
			interWeight:   required(prefix + "intermediate.dense.weight"),
			interBias:     required(prefix + "intermediate.dense.bias"),
			outWeight:     required(prefix + "output.dense.weight"),
			outBias:       required(prefix + "output.dense.bias"),
			outLNWeight:   required(prefix + "output.LayerNorm.weight"),
			outLNBias:     required(prefix + "output.LayerNorm.bias"),
		}
		model.layers = append(model.layers, layer)
	}
	if model.err != nil {
		e.err = model.err
		return
	}
	e.model = model
}

func (e *BertEmbedder) Encode(text string, normalize bool) ([]float32, error) {
	e.once.Do(e.load)
	if e.err != nil || e.model == nil {
		return e.fallback.Encode(text, normalize)
	}
	return e.model.encode(text, normalize)
}

func (e *BertEmbedder) EncodeConcurrent(texts []string, normalize bool) ([][]float32, error) {
	e.once.Do(e.load)
	if e.err != nil || e.model == nil {
		out := make([][]float32, len(texts))
		for index, text := range texts {
			vector, err := e.fallback.Encode(text, normalize)
			if err != nil {
				return nil, err
			}
			out[index] = vector
		}
		return out, nil
	}
	out := make([][]float32, len(texts))
	jobs := make(chan int)
	var group sync.WaitGroup
	var firstErr error
	var errMu sync.Mutex
	workers := runtime.GOMAXPROCS(0)
	if workers > len(texts) {
		workers = len(texts)
	}
	for worker := 0; worker < workers; worker++ {
		group.Add(1)
		go func() {
			defer group.Done()
			for index := range jobs {
				vector, err := e.model.encode(texts[index], normalize)
				if err != nil {
					errMu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					errMu.Unlock()
					continue
				}
				out[index] = vector
			}
		}()
	}
	for index := range texts {
		jobs <- index
	}
	close(jobs)
	group.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	return out, nil
}

func (m *bertModel) encode(text string, normalize bool) ([]float32, error) {
	m.tokenMu.Lock()
	encoding, err := m.tokenizer.EncodeSingle(text, true)
	m.tokenMu.Unlock()
	if err != nil {
		return nil, err
	}
	ids := encoding.GetIds()
	if len(ids) == 0 {
		return nil, fmt.Errorf("tokenizer produced no ids")
	}
	maxLength := m.config.MaxPositions
	if maxLength <= 0 {
		maxLength = 512
	}
	if len(ids) > maxLength {
		ids = append(ids[:maxLength-1], ids[len(ids)-1])
	}
	sequence := len(ids)
	hiddenSize := m.config.HiddenSize
	hidden := make([]float32, sequence*hiddenSize)
	for position, id := range ids {
		if id < 0 {
			id = 0
		}
		wordOffset := id * hiddenSize
		positionOffset := position * hiddenSize
		for index := 0; index < hiddenSize; index++ {
			hidden[position*hiddenSize+index] = m.word.Data[wordOffset+index] +
				m.position.Data[positionOffset+index] +
				m.tokenType.Data[index]
		}
	}
	layerNorm(hidden, sequence, hiddenSize, m.embLNWeight.Data, m.embLNBias.Data, m.config.LayerNormEps)
	for _, layer := range m.layers {
		attention := m.attention(hidden, sequence, layer)
		for index := range hidden {
			hidden[index] += attention[index]
		}
		layerNorm(hidden, sequence, hiddenSize, layer.attnLNWeight.Data, layer.attnLNBias.Data, m.config.LayerNormEps)
		intermediate := linear(hidden, sequence, hiddenSize, m.config.Intermediate, layer.interWeight.Data, layer.interBias.Data)
		for index := range intermediate {
			value := intermediate[index]
			intermediate[index] = 0.5 * value * (1 + float32(math.Erf(float64(value)/math.Sqrt2)))
		}
		output := linear(intermediate, sequence, m.config.Intermediate, hiddenSize, layer.outWeight.Data, layer.outBias.Data)
		for index := range hidden {
			hidden[index] += output[index]
		}
		layerNorm(hidden, sequence, hiddenSize, layer.outLNWeight.Data, layer.outLNBias.Data, m.config.LayerNormEps)
	}
	cls := make([]float32, hiddenSize)
	copy(cls, hidden[:hiddenSize])
	if normalize {
		norm := float32(0)
		for _, value := range cls {
			norm += value * value
		}
		if norm > 0 {
			scale := float32(1) / float32(math.Sqrt(float64(norm)))
			for index := range cls {
				cls[index] *= scale
			}
		}
	}
	return cls, nil
}

func (m *bertModel) attention(hidden []float32, sequence int, layer bertLayer) []float32 {
	hiddenSize := m.config.HiddenSize
	heads := m.config.Heads
	headSize := hiddenSize / heads
	query := linear(hidden, sequence, hiddenSize, hiddenSize, layer.queryWeight.Data, layer.queryBias.Data)
	key := linear(hidden, sequence, hiddenSize, hiddenSize, layer.keyWeight.Data, layer.keyBias.Data)
	value := linear(hidden, sequence, hiddenSize, hiddenSize, layer.valueWeight.Data, layer.valueBias.Data)
	context := make([]float32, sequence*hiddenSize)
	scores := make([]float32, sequence)
	scale := float32(1) / float32(math.Sqrt(float64(headSize)))
	for position := 0; position < sequence; position++ {
		for head := 0; head < heads; head++ {
			for candidate := 0; candidate < sequence; candidate++ {
				total := float32(0)
				for dimension := 0; dimension < headSize; dimension++ {
					index := head*headSize + dimension
					total += query[position*hiddenSize+index] * key[candidate*hiddenSize+index]
				}
				scores[candidate] = total * scale
			}
			maxScore := scores[0]
			for _, score := range scores[1:] {
				if score > maxScore {
					maxScore = score
				}
			}
			sum := float32(0)
			for index := range scores {
				value := float32(math.Exp(float64(scores[index] - maxScore)))
				scores[index] = value
				sum += value
			}
			for candidate := 0; candidate < sequence; candidate++ {
				weight := scores[candidate] / sum
				for dimension := 0; dimension < headSize; dimension++ {
					index := head*headSize + dimension
					context[position*hiddenSize+index] += weight * value[candidate*hiddenSize+index]
				}
			}
		}
	}
	return linear(context, sequence, hiddenSize, hiddenSize, layer.attnOutWeight.Data, layer.attnOutBias.Data)
}

func linear(input []float32, sequence, inputSize, outputSize int, weight, bias []float32) []float32 {
	output := make([]float32, sequence*outputSize)
	for position := 0; position < sequence; position++ {
		inputOffset := position * inputSize
		for out := 0; out < outputSize; out++ {
			total := bias[out]
			weightOffset := out * inputSize
			for in := 0; in < inputSize; in++ {
				total += input[inputOffset+in] * weight[weightOffset+in]
			}
			output[position*outputSize+out] = total
		}
	}
	return output
}

func layerNorm(values []float32, sequence, size int, weight, bias []float32, eps float64) {
	for position := 0; position < sequence; position++ {
		offset := position * size
		mean := float64(0)
		for index := 0; index < size; index++ {
			mean += float64(values[offset+index])
		}
		mean /= float64(size)
		variance := float64(0)
		for index := 0; index < size; index++ {
			delta := float64(values[offset+index]) - mean
			variance += delta * delta
		}
		variance /= float64(size)
		denominator := math.Sqrt(variance + eps)
		for index := 0; index < size; index++ {
			normalized := float32((float64(values[offset+index]) - mean) / denominator)
			values[offset+index] = normalized*weight[index] + bias[index]
		}
	}
}

func newBertTokenizer(vocabPath string) (*tokenizer.Tokenizer, error) {
	model, err := wordpiece.NewWordPieceFromFile(vocabPath, "[UNK]")
	if err != nil {
		return nil, err
	}
	tk := tokenizer.NewTokenizer(model)
	tk.WithNormalizer(normalizer.NewBertNormalizer(true, true, true, true))
	tk.WithPreTokenizer(pretokenizer.NewBertPreTokenizer())
	tk.WithDecoder(decoder.DefaultWordpieceDecoder())
	sepID, ok := tk.TokenToId("[SEP]")
	if !ok {
		return nil, fmt.Errorf("tokenizer missing [SEP]")
	}
	clsID, ok := tk.TokenToId("[CLS]")
	if !ok {
		return nil, fmt.Errorf("tokenizer missing [CLS]")
	}
	tk.WithPostProcessor(processor.NewBertProcessing(
		processor.PostToken{Id: sepID, Value: "[SEP]"},
		processor.PostToken{Id: clsID, Value: "[CLS]"},
	))
	return tk, nil
}
