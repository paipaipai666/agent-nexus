package rag

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sync"

	sentencepiece "github.com/tggo/goSentencePiece"
)

type Reranker interface {
	Score(query, passage string) (float32, error)
	Name() string
}

type BatchReranker interface {
	ScoreBatch(query string, passages []string) ([]float32, error)
}

type rerankerConfig struct {
	HiddenSize   int     `json:"hidden_size"`
	Layers       int     `json:"num_hidden_layers"`
	Heads        int     `json:"num_attention_heads"`
	Intermediate int     `json:"intermediate_size"`
	MaxPositions int     `json:"max_position_embeddings"`
	TypeVocab    int     `json:"type_vocab_size"`
	LayerNormEps float64 `json:"layer_norm_eps"`
	ModelType    string  `json:"model_type"`
}

type rerankerModel struct {
	config      rerankerConfig
	err         error
	processor   *sentencepiece.Tokenizer
	word        *tensor
	position    *tensor
	tokenType   *tensor
	embLNWeight *tensor
	embLNBias   *tensor
	layers      []bertLayer
	classDenseW *tensor
	classDenseB *tensor
	classOutW   *tensor
	classOutB   *tensor
}

type CrossEncoder struct {
	dir   string
	name  string
	once  sync.Once
	model *rerankerModel
	err   error
}

func NewReranker(modelName string) Reranker {
	if modelName == "" || !RerankerCached(modelName) {
		return nil
	}
	directory, err := RerankerCacheDir(modelName)
	if err != nil {
		return nil
	}
	return &CrossEncoder{dir: directory, name: modelName}
}

func (r *CrossEncoder) Name() string { return r.name }

func (r *CrossEncoder) ScoreBatch(query string, passages []string) ([]float32, error) {
	scores := make([]float32, 0, len(passages))
	for _, passage := range passages {
		score, err := r.Score(query, passage)
		if err != nil {
			return nil, err
		}
		scores = append(scores, score)
	}
	return scores, nil
}

func loadSentencePiece(path string) (processor *sentencepiece.Tokenizer, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			processor = nil
			err = fmt.Errorf("invalid sentencepiece model: %v", recovered)
		}
	}()
	return sentencepiece.NewTokenizer(path)
}

func (r *CrossEncoder) load() {
	rawConfig, err := os.ReadFile(filepath.Join(r.dir, "config.json"))
	if err != nil {
		r.err = err
		return
	}
	config := rerankerConfig{}
	if err := json.Unmarshal(rawConfig, &config); err != nil {
		r.err = err
		return
	}
	if config.HiddenSize == 0 || config.Layers == 0 {
		r.err = fmt.Errorf("unsupported reranker config")
		return
	}
	processor, err := loadSentencePiece(filepath.Join(r.dir, "sentencepiece.bpe.model"))
	if err != nil {
		r.err = err
		return
	}
	file, err := loadSafetensors(filepath.Join(r.dir, "model.safetensors"))
	if err != nil {
		r.err = err
		return
	}
	model := &rerankerModel{config: config, processor: processor}
	prefix := ""
	if config.ModelType == "xlm-roberta" {
		prefix = "roberta."
	}
	required := func(name string) *tensor {
		value, err := file.get(name)
		if err != nil && model.err == nil {
			model.err = err
		}
		return value
	}
	model.word = required(prefix + "embeddings.word_embeddings.weight")
	model.position = required(prefix + "embeddings.position_embeddings.weight")
	model.tokenType = required(prefix + "embeddings.token_type_embeddings.weight")
	model.embLNWeight = required(prefix + "embeddings.LayerNorm.weight")
	model.embLNBias = required(prefix + "embeddings.LayerNorm.bias")
	for index := 0; index < config.Layers; index++ {
		layerPrefix := fmt.Sprintf("%sencoder.layer.%d.", prefix, index)
		model.layers = append(model.layers, bertLayer{
			queryWeight:   required(layerPrefix + "attention.self.query.weight"),
			queryBias:     required(layerPrefix + "attention.self.query.bias"),
			keyWeight:     required(layerPrefix + "attention.self.key.weight"),
			keyBias:       required(layerPrefix + "attention.self.key.bias"),
			valueWeight:   required(layerPrefix + "attention.self.value.weight"),
			valueBias:     required(layerPrefix + "attention.self.value.bias"),
			attnOutWeight: required(layerPrefix + "attention.output.dense.weight"),
			attnOutBias:   required(layerPrefix + "attention.output.dense.bias"),
			attnLNWeight:  required(layerPrefix + "attention.output.LayerNorm.weight"),
			attnLNBias:    required(layerPrefix + "attention.output.LayerNorm.bias"),
			interWeight:   required(layerPrefix + "intermediate.dense.weight"),
			interBias:     required(layerPrefix + "intermediate.dense.bias"),
			outWeight:     required(layerPrefix + "output.dense.weight"),
			outBias:       required(layerPrefix + "output.dense.bias"),
			outLNWeight:   required(layerPrefix + "output.LayerNorm.weight"),
			outLNBias:     required(layerPrefix + "output.LayerNorm.bias"),
		})
	}
	model.classDenseW = required("classifier.dense.weight")
	model.classDenseB = required("classifier.dense.bias")
	model.classOutW = required("classifier.out_proj.weight")
	model.classOutB = required("classifier.out_proj.bias")
	if model.err != nil {
		r.err = model.err
		return
	}
	r.model = model
}

func (r *CrossEncoder) Score(query, passage string) (float32, error) {
	r.once.Do(r.load)
	if r.err != nil || r.model == nil {
		return 0, r.err
	}
	return r.model.score(query, passage)
}

func (m *rerankerModel) score(query, passage string) (float32, error) {
	queryTokens, err := m.processor.Encode(query)
	if err != nil {
		return 0, err
	}
	passageTokens, err := m.processor.Encode(passage)
	if err != nil {
		return 0, err
	}
	ids := []int{0}
	ids = append(ids, queryTokens...)
	ids = append(ids, 2, 2)
	ids = append(ids, passageTokens...)
	ids = append(ids, 2)
	maxLength := 512
	if m.config.MaxPositions > 0 && m.config.MaxPositions < maxLength {
		maxLength = m.config.MaxPositions
	}
	if len(ids) > maxLength {
		ids = append(ids[:maxLength-1], 2)
	}
	sequence := len(ids)
	hiddenSize := m.config.HiddenSize
	hidden := make([]float32, sequence*hiddenSize)
	positionOffset := 2
	for position, id := range ids {
		if id < 0 || id*hiddenSize >= len(m.word.Data) {
			id = 3
		}
		wordOffset := id * hiddenSize
		positionIndex := position + positionOffset
		if m.position.Shape != nil && len(m.position.Shape) > 0 && positionIndex >= m.position.Shape[0] {
			positionIndex = m.position.Shape[0] - 1
		}
		positionOffsetBase := positionIndex * hiddenSize
		for index := 0; index < hiddenSize; index++ {
			hidden[position*hiddenSize+index] = m.word.Data[wordOffset+index] +
				m.position.Data[positionOffsetBase+index] +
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
	cls := hidden[:hiddenSize]
	dense := make([]float32, hiddenSize)
	for out := 0; out < hiddenSize; out++ {
		total := m.classDenseB.Data[out]
		offset := out * hiddenSize
		for in := 0; in < hiddenSize; in++ {
			total += cls[in] * m.classDenseW.Data[offset+in]
		}
		dense[out] = float32(math.Tanh(float64(total)))
	}
	logit := m.classOutB.Data[0]
	for index := 0; index < hiddenSize; index++ {
		logit += dense[index] * m.classOutW.Data[index]
	}
	return float32(1 / (1 + math.Exp(-float64(logit)))), nil
}

func (m *rerankerModel) attention(hidden []float32, sequence int, layer bertLayer) []float32 {
	config := bertConfig{
		HiddenSize: m.config.HiddenSize, Heads: m.config.Heads,
		Intermediate: m.config.Intermediate,
	}
	model := bertModel{config: config}
	return model.attention(hidden, sequence, layer)
}
