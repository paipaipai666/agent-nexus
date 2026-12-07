package tools

import (
	"strings"
	"testing"
)

func TestSandboxEnvironmentFiltersSecrets(t *testing.T) {
	t.Setenv("AGENTNEXUS_LLM_API_KEY", "secret")
	t.Setenv("GITHUB_TOKEN", "token")
	t.Setenv("SAFE_SETTING", "kept")
	environment := sandboxEnvironment(map[string]string{"TMP": "/sandbox/tmp"})
	joined := strings.Join(environment, "\n")
	for _, leaked := range []string{"secret", "token"} {
		if strings.Contains(joined, leaked) {
			t.Fatalf("secret leaked: %s", joined)
		}
	}
	if !strings.Contains(joined, "SAFE_SETTING=kept") || !strings.Contains(joined, "TMP=/sandbox/tmp") {
		t.Fatalf("environment = %s", joined)
	}
}
