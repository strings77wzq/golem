package log

import "time"

// LogToolCall logs a tool execution with structured fields.
func LogToolCall(l Logger, toolName string, duration time.Duration, err error) {
	args := []any{
		"tool", toolName,
		"duration_ms", duration.Milliseconds(),
	}
	if err != nil {
		l.Error("tool execution failed", append(args, "error", err)...)
	} else {
		l.Info("tool executed", args...)
	}
}

// LogHTTPRequest logs an HTTP request with structured fields.
func LogHTTPRequest(l Logger, method, path string, status int, duration time.Duration) {
	args := []any{
		"method", method,
		"path", path,
		"status", status,
		"duration_ms", duration.Milliseconds(),
	}
	switch {
	case status >= 500:
		l.Error("http request", args...)
	case status >= 400:
		l.Warn("http request", args...)
	default:
		l.Info("http request", args...)
	}
}

// LogError logs an error with optional context fields.
func LogError(l Logger, err error, msg string, args ...any) {
	allArgs := append([]any{"error", err}, args...)
	l.Error(msg, allArgs...)
}
