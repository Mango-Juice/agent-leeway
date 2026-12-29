// Package config holds prices, thresholds, judge defaults and the locations of logs, cache and settings.
package config

import (
	"os"
	"time"
)

// Name is the command and folder name.
const Name = "agent-leeway"

const (
	ExcessOutputChars = 40000 // tool output above this (~10k tokens) is "oversized"
	CharsPerToken     = 4
)

// Now is the current time; LEEWAY_NOW=<RFC 3339 time> fixes it (reproducible test runs).
func Now() time.Time {
	if t, err := time.Parse(time.RFC3339Nano, os.Getenv("LEEWAY_NOW")); err == nil {
		return t.UTC()
	}
	return time.Now().UTC()
}
