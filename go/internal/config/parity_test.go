package config

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func normalizePaths(value any, home string) any {
	switch v := value.(type) {
	case string:
		replaced := strings.ReplaceAll(v, home, "<HOME>")
		return strings.ReplaceAll(replaced, `\`, "/")
	case []any:
		out := make([]any, len(v))
		for i := range v {
			out[i] = normalizePaths(v[i], home)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, item := range v {
			out[key] = normalizePaths(item, home)
		}
		return out
	default:
		return value
	}
}

func toMap(t *testing.T, value any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return out
}

func TestConfigParity(t *testing.T) {
	raw, err := os.ReadFile("../../../parity/fixtures/config.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var cases []struct {
		Name     string            `json:"name"`
		YAML     map[string]any    `json:"yaml"`
		Env      map[string]string `json:"env"`
		Error    string            `json:"error"`
		Settings map[string]any    `json:"settings"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatalf("decode fixture: %v", err)
	}

	for _, testCase := range cases {
		t.Run(testCase.Name, func(t *testing.T) {
			for key, value := range testCase.Env {
				t.Setenv(key, value)
			}
			home := t.TempDir()
			data := map[string]any{}
			if testCase.YAML != nil {
				encoded, err := yaml.Marshal(testCase.YAML)
				if err != nil {
					t.Fatalf("encode yaml: %v", err)
				}
				if err := yaml.Unmarshal(encoded, &data); err != nil {
					t.Fatalf("decode yaml: %v", err)
				}
			}
			cfg, buildErr := FromMap(data, home)
			if buildErr == nil {
				applyEnv(cfg, data)
				buildErr = cfg.Finalize(home)
			}
			if testCase.Error != "" {
				if buildErr == nil {
					t.Fatalf("expected error like %s", testCase.Error)
				}
				return
			}
			if buildErr != nil {
				t.Fatalf("unexpected error: %v", buildErr)
			}

			got := toMap(t, cfg)
			want := map[string]any{}
			for key, value := range testCase.Settings {
				if strings.HasPrefix(key, "_") {
					continue
				}
				want[key] = value
			}
			gotNormalized := normalizePaths(got, home).(map[string]any)
			wantNormalized := normalizePaths(want, home).(map[string]any)
			if !reflect.DeepEqual(gotNormalized, wantNormalized) {
				gotRaw, _ := json.MarshalIndent(gotNormalized, "", "  ")
				wantRaw, _ := json.MarshalIndent(wantNormalized, "", "  ")
				t.Fatalf("settings mismatch:\n got %s\nwant %s", gotRaw, wantRaw)
			}

			profile := testCase.Settings["_active_profile"].([]any)
			model, baseURL, apiKey, timeout := cfg.ActiveProfile()
			gotProfile := []any{model, baseURL, apiKey, float64(timeout)}
			if !reflect.DeepEqual(gotProfile, profile) {
				t.Fatalf("active profile %v, want %v", gotProfile, profile)
			}

			judge := testCase.Settings["_judge_profile"].([]any)
			jModel, jBase, jKey, jTimeout := cfg.JudgeProfile()
			gotJudge := []any{jModel, jBase, jKey, float64(jTimeout)}
			if !reflect.DeepEqual(gotJudge, judge) {
				t.Fatalf("judge profile %v, want %v", gotJudge, judge)
			}

			wantResolved, hasResolved := testCase.Settings["_resolved"].(map[string]any)
			resolved := cfg.ResolveActiveModel()
			if !hasResolved {
				if resolved != nil {
					t.Fatalf("expected no resolved model, got %+v", resolved)
				}
				return
			}
			if resolved == nil {
				t.Fatalf("expected resolved model %v", wantResolved)
			}
			gotResolved := map[string]any{
				"model_id": resolved.ModelID,
				"base_url": resolved.BaseURL,
				"api_key":  resolved.APIKey,
				"timeout":  float64(resolved.Timeout),
				"provider": resolved.Provider,
			}
			if !reflect.DeepEqual(normalizePaths(gotResolved, home), normalizePaths(wantResolved, home)) {
				t.Fatalf("resolved model %v, want %v", gotResolved, wantResolved)
			}
		})
	}
}
