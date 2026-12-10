// Package env reads service configuration from environment variables, the only configuration source. Every reader
// trims whitespace and treats an empty or invalid value as unset, falling back to the given default.
package env

import (
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"
)

// Get returns the trimmed value of k, or fallback when it is empty.
func Get(k, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return fallback
}

// Must returns the trimmed value of k and exits the process when it is empty.
func Must(k string) string {
	v := strings.TrimSpace(os.Getenv(k))
	if v == "" {
		slog.Error("missing_required_env", "key", k)
		os.Exit(1)
	}
	return v
}

// Bool reports whether k is "true", "1" or "yes" (any case); fallback when k is empty.
func Bool(k string, fallback bool) bool {
	switch strings.ToLower(Get(k, "")) {
	case "":
		return fallback
	case "true", "1", "yes":
		return true
	default:
		return false
	}
}

// Int returns k as a positive integer, or fallback.
func Int(k string, fallback int) int {
	if n, err := strconv.Atoi(Get(k, "")); err == nil && n > 0 {
		return n
	}
	return fallback
}

// Duration returns k as a positive time.ParseDuration value, also accepting whole days ("30d"), or fallback.
func Duration(k string, fallback time.Duration) time.Duration {
	raw := Get(k, "")
	if days, ok := strings.CutSuffix(raw, "d"); ok {
		if n, err := strconv.Atoi(days); err == nil && n > 0 {
			return time.Duration(n) * 24 * time.Hour
		}
		return fallback
	}
	if d, err := time.ParseDuration(raw); err == nil && d > 0 {
		return d
	}
	return fallback
}
