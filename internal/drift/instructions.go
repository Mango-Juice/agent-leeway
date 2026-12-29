package drift

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// Instruction is an instruction file's text with its kind.
type Instruction struct{ Kind, Text string }

var (
	reClaudeHead = py.Re(`Contents of (\S*?CLAUDE(?:\.local)?\.md)[^\n]*:\s*\n`)
	reClaudeEnd  = py.Re(`</system-reminder>|\n\s*Contents of \S*?\.md`)
	reAgentsHead = py.Re(`^# AGENTS\.md instructions for \S+`)
)

// claudeBlocks gives each CLAUDE.md in a system reminder: a header, then text up to the next "Contents of …md" header,
// "</system-reminder>" or the end.
func claudeBlocks(s string, fn func(path, body string)) {
	for loc := reClaudeHead.FindStringSubmatchIndex(s); loc != nil; loc = reClaudeHead.FindStringSubmatchIndex(s) {
		path := s[loc[2]:loc[3]]
		s = s[loc[1]:]
		end := len(s)
		if e := reClaudeEnd.FindStringIndex(s); e != nil {
			end = e[0]
		}
		fn(path, s[:end])
		s = s[end:]
	}
}

// InstructionsFor finds instruction blocks recorded in the log files, deduplicated in first-seen order.
func InstructionsFor(tool string, files []string) []Instruction {
	var out []Instruction
	add := func(kind, text string) {
		t := py.Strip(text)
		if py.Len(t) >= 20 && !slices.ContainsFunc(out, func(in Instruction) bool { return in.Text == t }) {
			out = append(out, Instruction{kind, t})
		}
	}
	codex := func(line string) {
		if !strings.Contains(line, "AGENTS.md instructions") {
			return
		}
		o, _ := py.Loads(line)
		p := o.Get("payload")
		if o.Get("type").S != "response_item" || p.Get("role").S != "user" {
			return
		}
		for _, c := range listOf(p.Get("content")) {
			if t := c.Get("text").S; strings.HasPrefix(py.LStrip(t), "# AGENTS.md instructions") {
				add("AGENTS.md (project/global instructions)", reAgentsHead.ReplaceAllLiteralString(py.Strip(t), "# AGENTS.md instructions"))
			}
		}
	}
	claude := func(line string) {
		if !strings.Contains(line, "CLAUDE.md") || !strings.Contains(line, "Contents of") {
			return
		}
		o, _ := py.Loads(line)
		stringsIn(o, func(s string) {
			claudeBlocks(s, func(path, body string) {
				kind := "CLAUDE.md (project)"
				if strings.Contains(path, "/.claude/") {
					kind = "CLAUDE.md (user global)"
				}
				add(kind, body)
			})
		})
	}
	read := claude
	if tool == "codex" {
		read = codex
	}
	for _, f := range files {
		_ = logs.ReadRawLines(f, read)
	}
	return out
}

// stringsIn yields every string inside a JSON value (dict values and list items, in order).
func stringsIn(v py.Value, fn func(string)) {
	switch v.K {
	case py.Str:
		fn(v.S)
	case py.Obj:
		stringsIn(py.Value{K: py.Arr, A: v.O.Vals}, fn)
	case py.Arr:
		for _, x := range v.A {
			stringsIn(x, fn)
		}
	}
}

// CurrentFiles are the instruction files read from disk when a log keeps none (Claude Code logs).
var CurrentFiles = []string{"CLAUDE.md", "CLAUDE.local.md", filepath.Join(".claude", "CLAUDE.md"), "AGENTS.md"}

// AgyCurrentFiles are the Antigravity CLI's always-on rule files in a folder (and in ~/.gemini for the global ones).
var AgyCurrentFiles = []string{"AGENTS.md", "GEMINI.md"}

const currentWarning = "read from the current file; may differ from what applied when the session ran"

// ReadInstructions reads an instruction file, a regular one. It follows a symbolic link only when it points inside
// within, which the caller picks (the link's project folder, or home for the global file): a CLAUDE.md that links to
// ~/.aws/credentials is not sent to the judge.
func ReadInstructions(p, within string) (string, bool) {
	li, err := os.Lstat(p)
	if err != nil {
		return "", false
	}
	if li.Mode()&os.ModeSymlink != 0 && !config.LinksWithin(p, within) {
		return "", false
	}
	fi, err := os.Stat(p)
	if err != nil || !fi.Mode().IsRegular() {
		return "", false
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return "", false
	}
	return py.DecodeBytes(b), true
}

// CurrentInstructionFiles reads instruction files as they exist now for a working folder: the user's global
// ones, then each folder from the outermost below home down to cwd.
func CurrentInstructionFiles(tool, cwd string) []Instruction {
	var out []Instruction
	add := func(path, within, name, scope string) {
		if t, ok := ReadInstructions(path, within); ok {
			out = append(out, Instruction{name + " (" + scope + ", " + currentWarning + ")", t})
		}
	}
	home := config.Home()
	names := CurrentFiles
	switch tool {
	case "claude":
		add(filepath.Join(config.ClaudeConfigDir(), "CLAUDE.md"), home, "CLAUDE.md", "user global")
	case "agy": // antigravity.google/docs/rules: the global rule files, then the workspace's
		names = AgyCurrentFiles
		for _, n := range AgyCurrentFiles {
			add(filepath.Join(home, ".gemini", n), home, n, "user global")
		}
	}
	if cwd == "" {
		return out
	}
	d, err := filepath.Abs(cwd)
	if err != nil {
		return out
	}
	var chain []string
	for ; ; d = filepath.Dir(d) {
		if r, err := filepath.Rel(home, d); err != nil || r == "." || strings.HasPrefix(r, "..") {
			break
		}
		chain = append(chain, d)
	}
	for _, dir := range slices.Backward(chain) {
		for _, name := range names {
			add(filepath.Join(dir, name), dir, filepath.ToSlash(name), "project")
		}
	}
	return out
}
