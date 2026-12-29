package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ClaudeCleanupDays is how many days Claude Code keeps transcripts: "cleanupPeriodDays" in its settings.json,
// 30 when unset, unreadable or negative; 0 keeps none (code.claude.com/docs/en/settings.md). changed is the
// file's modification time (zero when there is no file): a raised setting does not bring back logs deleted before.
// Only this one setting is read.
func ClaudeCleanupDays() (days int, changed time.Time) {
	p := filepath.Join(ClaudeConfigDir(), "settings.json")
	fi, err := os.Stat(p)
	if err != nil {
		return 30, time.Time{}
	}
	changed = fi.ModTime()
	b, err := os.ReadFile(p)
	if err != nil {
		return 30, changed
	}
	var s struct {
		Days *int `json:"cleanupPeriodDays"`
	}
	if json.Unmarshal(b, &s) != nil || s.Days == nil || *s.Days < 0 {
		return 30, changed
	}
	return *s.Days, changed
}

// SkillNameOnly is the skills set to "name-only" in "skillOverrides" of the Claude Code settings that apply in a
// folder: the user's settings.json, and the folder's .claude/settings.json and .claude/settings.local.json. Such a
// skill is listed without a description on purpose. Only this one setting is read; nothing else is kept.
func SkillNameOnly(cwd string) map[string]bool {
	paths := []string{filepath.Join(ClaudeConfigDir(), "settings.json")}
	if cwd != "" {
		paths = append(paths, filepath.Join(cwd, ".claude", "settings.json"), filepath.Join(cwd, ".claude", "settings.local.json"))
	}
	out := map[string]bool{}
	for _, p := range paths {
		var s struct {
			Overrides map[string]any `json:"skillOverrides"`
		}
		if b, err := os.ReadFile(p); err != nil || json.Unmarshal(b, &s) != nil {
			continue
		}
		for name, v := range s.Overrides {
			if v == "name-only" {
				out[name] = true
			} else {
				delete(out, name) // a later file (project, then local) overrides an earlier one
			}
		}
	}
	return out
}

// CodexDocMaxBytes is "project_doc_max_bytes" from Codex's config.toml, or 0 when it is not set or cannot be read.
// Only that one top-level line is looked at: the file can hold secrets, so nothing else in it is parsed or kept.
func CodexDocMaxBytes() int {
	b, _ := os.ReadFile(filepath.Join(CodexHome(), "config.toml"))
	for line := range strings.Lines(string(b)) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			break // a table starts: top-level keys come before it
		}
		if k, v, ok := strings.Cut(line, "="); ok && strings.TrimSpace(k) == "project_doc_max_bytes" {
			v, _, _ = strings.Cut(v, "#")
			if n, err := strconv.Atoi(strings.ReplaceAll(strings.TrimSpace(v), "_", "")); err == nil && n > 0 {
				return n
			}
			break
		}
	}
	return 0
}
