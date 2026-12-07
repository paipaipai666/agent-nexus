package tools

import (
	"errors"
	"strings"
	"testing"
)

func TestToolErrorFormatting(t *testing.T) {
	cause := ToolError{
		Code: ToolValidationFailed, Message: "path is required",
		Suggestion: "provide an absolute workspace path", Retryable: true,
	}
	if text := cause.Error(); !strings.Contains(text, "[VALIDATION_FAILED]") ||
		!strings.Contains(text, "suggestion:") || !strings.Contains(text, "retryable: true") {
		t.Fatalf("text = %q", text)
	}
	var target ToolError
	if !errors.As(error(cause), &target) || target.Code != ToolValidationFailed {
		t.Fatal("errors.As failed")
	}
}
