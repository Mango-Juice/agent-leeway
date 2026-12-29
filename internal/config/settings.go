package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// Settings is settings.json, e.g. {"judge": {"claude": "claude:opus"}, "rubric": "/path/rubric.md",
// "rubric_settings": {"S1": "4"}, "claude_dir": "...", "codex_dir": "..."}.
type Settings struct {
	Judge          map[string]string `json:"judge"`
	Rubric         string            `json:"rubric"`
	RubricSettings map[string]any    `json:"rubric_settings"`
	ClaudeDir      string            `json:"claude_dir"`
	CodexDir       string            `json:"codex_dir"`
	// AgyDir names the Antigravity CLI folder to read instead of the default ones (AgyDefaultDirs). The reader is on
	// when one of those exists, like the other tools' logs; Agy false turns them all off.
	AgyDir   string          `json:"agy_dir"`
	Agy      *bool           `json:"agy"`
	Origin   *OriginRules    `json:"origin"`
	Language string          `json:"language"` // report language: "en" or "ko"
	Grouping map[string]bool `json:"grouping"` // grouping step per tool, e.g. {"claude": true}; missing tools keep the default
}

// settingsFile is settings.json as last read, kept while it is the same file (os.SameFile: an editor that saves
// by writing a new file and renaming it is seen) with the same size and modification time: a run asks for the
// settings a dozen times, and the file is read once. An edit in place that keeps both size and time is missed.
var settingsFile struct {
	sync.Mutex
	path    string
	info    os.FileInfo
	content []byte
}

func settingsBytes() ([]byte, error) {
	p := SettingsPath()
	fi, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	f := &settingsFile
	f.Lock()
	defer f.Unlock()
	if f.content != nil && f.path == p && os.SameFile(f.info, fi) && f.info.Size() == fi.Size() && f.info.ModTime().Equal(fi.ModTime()) {
		return f.content, nil
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	f.path, f.info, f.content = p, fi, b
	return b, nil
}

// UserSettings reads settings.json (empty when missing or unreadable). Each call decodes it anew, so a caller may
// change what it gets.
func UserSettings() Settings {
	s, _ := userSettings()
	return s
}

func userSettings() (Settings, error) {
	var s Settings
	b, err := settingsBytes()
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			err = nil // no settings.json: the defaults, nothing to say
		}
		return s, err
	}
	b = bytes.TrimPrefix(b, []byte("\uFEFF")) // a byte order mark (older Windows editors) is not part of the JSON
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber() // rubric_settings numbers keep their spelling ("4" stays 4)
	if err := dec.Decode(&s); err != nil {
		if err == io.EOF { // an empty file is no settings
			err = nil
		}
		return s, err
	}
	if _, err := dec.Token(); err != io.EOF { // the settings apply; what follows them is not read
		return s, ErrSettingsTrailing
	}
	return s, nil
}

// ErrSettingsTrailing is a settings.json with more text after its settings object: the object applies, the rest
// is not read.
var ErrSettingsTrailing = errors.New("text after the settings is ignored")

// SettingsError is why settings.json could not be read or decoded (nil when it is fine or there is none). The
// settings are then empty or partly read (ErrSettingsTrailing: read, with text after them); the commands say so once.
func SettingsError() error {
	_, err := userSettings()
	return err
}

// SettingsPath is the settings.json Leeway reads.
func SettingsPath() string { return filepath.Join(ConfigDir(), "settings.json") }

// OriginRules tell automation from a person's own conversations (settings.json "origin"; missing lists keep
// the defaults). A session is automation when a program wrote its first request (pipeline.startedBy) or the launcher the
// log records is listed as automation; it is a person's conversation when the launcher is listed as interactive
// (or a prompt was typed in the terminal UI); anything else is counted as uncertain.
type OriginRules struct {
	WorkerMarkers          []string `json:"worker_markers"`          // how an orchestrator starts its worker's first request
	AutoEntrypoints        []string `json:"auto_entrypoints"`        // Claude Code entrypoint values
	InteractiveEntrypoints []string `json:"interactive_entrypoints"` //
	AutoOriginators        []string `json:"auto_originators"`        // Codex originator values
	InteractiveOriginators []string `json:"interactive_originators"` //
	AutoSources            []string `json:"auto_sources"`            // Codex session source values
}

// Origin returns the origin rules: settings.json "origin" over the defaults, list by list.
//
// The defaults are today's markers. Claude Code's transcript format is internal and its entrypoint values are not
// documented; these are the values seen in logs (cli, claude-desktop, claude-vscode for the official apps,
// sdk-cli for "claude -p"). Codex's originator values are not documented either (codex_exec for "codex exec",
// codex_cli_rs / codex-tui for the terminal UI, Codex Desktop and codex_vscode for the apps). orca_desktop is on
// neither list: the Orca app starts both a person's chats and an orchestrator's workers with it, and a worker is told
// by its prompt.
func Origin() OriginRules {
	var own OriginRules
	if o := UserSettings().Origin; o != nil {
		own = *o
	}
	or := func(own []string, defaults ...string) []string {
		if own != nil {
			return own
		}
		return defaults
	}
	return OriginRules{
		WorkerMarkers:          or(own.WorkerMarkers, "You are a dispatched worker", "You are working inside Orca"),
		AutoEntrypoints:        or(own.AutoEntrypoints, "sdk-cli"),
		InteractiveEntrypoints: or(own.InteractiveEntrypoints, "cli", "claude-desktop", "claude-vscode"),
		AutoOriginators:        or(own.AutoOriginators, "codex_exec"),
		InteractiveOriginators: or(own.InteractiveOriginators, "codex_cli_rs", "codex-tui", "Codex Desktop", "codex_vscode", "codex_work_desktop"),
		AutoSources:            or(own.AutoSources, "exec", "mcp"),
	}
}

// Languages are the report languages.
var Languages = []string{"en", "ko"}

// langOf maps "ko", "ko_KR.UTF-8", "en-US" and the like to a report language ("" when not supported).
func langOf(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	if i := strings.IndexAny(v, "_-.@"); i >= 0 {
		v = v[:i]
	}
	if !slices.Contains(Languages, v) {
		return ""
	}
	return v
}

// Language resolves the report language: the --lang flag, then settings.json "language", then LC_ALL, then
// LANG, then English. A value that is set but not supported falls through to the next source.
func Language(flag string) string {
	for _, v := range []string{flag, UserSettings().Language, os.Getenv("LC_ALL"), os.Getenv("LANG")} {
		if l := langOf(v); l != "" {
			return l
		}
	}
	return "en"
}

// ValidLanguage says whether a --lang value names a supported language.
func ValidLanguage(v string) bool { return v == "" || langOf(v) != "" }

// Grouping is the grouping step's state per tool: the defaults, then settings.json "grouping", then flag
// ("claude=on,codex=off"; "all=off" for every tool). An unknown tool or value is an error.
//
// The default is on for every tool it groups (GroupedTools). On for both since the second grouping prompt passed its
// re-check for both providers, decided before the run; the first had kept Claude Code off (docs/validation.md, "Grouping").
func Grouping(flag string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, t := range GroupedTools() {
		out[t] = true
	}
	for k, v := range UserSettings().Grouping {
		if _, ok := out[k]; ok {
			out[k] = v
		}
	}
	for _, part := range strings.Split(flag, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		k, v, _ := strings.Cut(part, "=")
		var on bool
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "on", "true", "1":
			on = true
		case "off", "false", "0":
		default:
			return nil, fmt.Errorf("--grouping: use tool=on or tool=off (tools: claude, codex, all), not %q", part)
		}
		switch k = strings.TrimSpace(k); {
		case k == "all":
			for t := range out {
				out[t] = on
			}
		case !slices.Contains(GroupedTools(), k):
			return nil, fmt.Errorf("--grouping: unknown tool %q", k)
		default:
			out[k] = on
		}
	}
	return out, nil
}
