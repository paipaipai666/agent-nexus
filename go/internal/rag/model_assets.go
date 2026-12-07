package rag

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"agentnexus/internal/config"
)

var modelFiles = []string{
	"config.json",
	"config_sentence_transformers.json",
	"sentence_bert_config.json",
	"special_tokens_map.json",
	"tokenizer.json",
	"tokenizer_config.json",
	"vocab.txt",
	"modules.json",
	"1_Pooling/config.json",
	"2_Normalize/config.json",
	"model.safetensors",
}

func ModelCacheDir(modelName string) (string, error) {
	home, err := config.HomeDir()
	if err != nil {
		return "", err
	}
	safe := strings.NewReplacer("/", "_", "\\", "_", ":", "_").Replace(modelName)
	return filepath.Join(home, "models", safe), nil
}

func ModelCached(modelName string) bool {
	directory, err := ModelCacheDir(modelName)
	if err != nil {
		return false
	}
	info, err := os.Stat(filepath.Join(directory, "model.safetensors"))
	if err != nil || info.Size() == 0 {
		return false
	}
	_, err = os.Stat(filepath.Join(directory, "tokenizer.json"))
	return err == nil
}

func PrepareEmbeddingModel(modelName string) (map[string]any, error) {
	directory, err := ModelCacheDir(modelName)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return nil, err
	}
	if err := downloadModelFiles(modelName, directory, modelFiles); err != nil {
		return nil, err
	}
	return map[string]any{
		"name": modelName, "state": "cached", "message": "Model cached locally",
		"identity": modelName, "path": directory,
	}, nil
}

func downloadModelFiles(modelName, directory string, files []string) error {
	transport := &http.Transport{}
	transport.Proxy = func(request *http.Request) (*url.URL, error) {
		if proxy, err := http.ProxyFromEnvironment(request); err == nil && proxy != nil {
			return proxy, nil
		}
		return systemProxyURL(), nil
	}
	client := &http.Client{Timeout: 20 * time.Minute, Transport: transport}
	for _, name := range files {
		target := filepath.Join(directory, name)
		if info, err := os.Stat(target); err == nil && info.Size() > 0 {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		url := "https://huggingface.co/" + modelName + "/resolve/main/" + name
		request, err := http.NewRequest(http.MethodGet, url, nil)
		if err != nil {
			return err
		}
		response, err := client.Do(request)
		if err != nil {
			return fmt.Errorf("download %s: %w", name, err)
		}
		if response.StatusCode != http.StatusOK {
			response.Body.Close()
			if name == "2_Normalize/config.json" {
				continue
			}
			return fmt.Errorf("download %s: HTTP %d", name, response.StatusCode)
		}
		temp, err := os.CreateTemp(directory, "download-*")
		if err != nil {
			response.Body.Close()
			return err
		}
		_, copyErr := io.Copy(temp, response.Body)
		response.Body.Close()
		temp.Close()
		if copyErr != nil {
			os.Remove(temp.Name())
			return copyErr
		}
		if err := os.Rename(temp.Name(), target); err != nil {
			os.Remove(temp.Name())
			return err
		}
	}
	return nil
}

var rerankerFiles = []string{
	"config.json",
	"model.safetensors",
	"sentencepiece.bpe.model",
	"tokenizer_config.json",
	"special_tokens_map.json",
}

func RerankerCacheDir(modelName string) (string, error) {
	home, err := config.HomeDir()
	if err != nil {
		return "", err
	}
	safe := strings.NewReplacer("/", "_", "\\", "_", ":", "_").Replace(modelName)
	return filepath.Join(home, "models", safe), nil
}

func RerankerCached(modelName string) bool {
	directory, err := RerankerCacheDir(modelName)
	if err != nil {
		return false
	}
	for _, name := range []string{"model.safetensors", "sentencepiece.bpe.model", "config.json"} {
		info, err := os.Stat(filepath.Join(directory, name))
		if err != nil || info.Size() == 0 {
			return false
		}
	}
	return true
}

func PrepareRerankerModel(modelName string) (map[string]any, error) {
	directory, err := RerankerCacheDir(modelName)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return nil, err
	}
	if err := downloadModelFiles(modelName, directory, rerankerFiles); err != nil {
		return nil, err
	}
	return map[string]any{
		"name": modelName, "state": "cached", "message": "Model cached locally",
		"identity": modelName, "path": directory,
	}, nil
}
