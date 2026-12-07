package tools

import "fmt"

type ToolErrorCode string

const (
	ToolValidationFailed ToolErrorCode = "VALIDATION_FAILED"
	ToolPermissionDenied ToolErrorCode = "PERMISSION_DENIED"
	ToolNotFound         ToolErrorCode = "TOOL_NOT_FOUND"
	ToolCancelled        ToolErrorCode = "CANCELLED"
	ToolTimeout          ToolErrorCode = "TIMEOUT"
	ToolRateLimited      ToolErrorCode = "RATE_LIMITED"
	ToolExecutionFailed  ToolErrorCode = "EXECUTION_FAILED"
	ToolHitlRequired     ToolErrorCode = "HITL_REQUIRED"
	ToolUnsupported      ToolErrorCode = "UNSUPPORTED"
)

type ToolError struct {
	Code       ToolErrorCode
	Message    string
	Suggestion string
	Retryable  bool
	Details    map[string]any
}

func (e ToolError) Error() string {
	text := fmt.Sprintf("[%s] %s", e.Code, e.Message)
	if e.Suggestion != "" {
		text += " | suggestion: " + e.Suggestion
	}
	if e.Retryable {
		text += " | retryable: true"
	}
	return text
}
