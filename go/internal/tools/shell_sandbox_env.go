package tools

import (
	"os"
	"strings"
)

func sandboxEnvironment(overrides map[string]string) []string {
	environment := make([]string, 0, len(os.Environ())+len(overrides))
	for _, item := range os.Environ() {
		name, _, ok := strings.Cut(item, "=")
		if !ok {
			continue
		}
		upper := strings.ToUpper(name)
		if _, replaced := overrides[upper]; replaced {
			continue
		}
		if upper == "TMP" || upper == "TEMP" || upper == "AGENTNEXUS_SANDBOX" || sensitiveEnvironmentName(upper) {
			continue
		}
		environment = append(environment, item)
	}
	for name, value := range overrides {
		environment = append(environment, name+"="+value)
	}
	return environment
}

func sensitiveEnvironmentName(name string) bool {
	for _, marker := range []string{"KEY", "TOKEN", "SECRET", "PASSWORD", "PASSWD", "CREDENTIAL", "AUTH", "COOKIE", "SESSION", "PRIVATE"} {
		if strings.Contains(name, marker) {
			return true
		}
	}
	return false
}
