package leak

import (
	"cmp"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/messages"
	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// ttlMinutes is the assumed prompt-cache lifetime.
var ttlMinutes = map[string]float64{"claude": 60, "codex": 10}

// tailLines returns the decoded lines of the last maxBytes of a file (the first one may be partial).
func tailLines(path string, maxBytes int64) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil
	}
	if _, err := f.Seek(max(0, fi.Size()-maxBytes), io.SeekStart); err != nil {
		return nil
	}
	b, err := io.ReadAll(f)
	if err != nil {
		return nil
	}
	lines := strings.Split(py.DecodeBytes(b), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSuffix(l, "\r")
	}
	return lines
}

// Last is the last model response of a transcript.
type Last struct {
	Tool          string
	TS            string
	Model         logs.NS
	ContextTokens int64
	FiveMinute    bool    // Claude: the last response wrote only 5-minute cache
	Cwd           logs.NS // the folder the session started in
}

// LastResponse finds the last model response, its time and context size (idle.last_response).
func LastResponse(path string) *Last {
	lines := tailLines(path, 4_000_000)
	for _, line := range slices.Backward(lines) {
		var last *Last
		if strings.Contains(line, `"assistant"`) && strings.Contains(line, `"usage"`) {
			last = claudeResponse(line)
		}
		if last == nil && strings.Contains(line, `"token_count"`) {
			last = codexResponse(line, path, lines)
		}
		if last != nil {
			if start := startCwd(path); start.Truthy() {
				last.Cwd = start
			}
			return last
		}
	}
	return nil
}

// claudeResponse reads a line of a Claude Code transcript, nil when it is no model response.
func claudeResponse(line string) *Last {
	o, _ := py.Loads(line)
	m := o.Get("message")
	usage := m.Get("usage")
	if !usage.Truthy() || !o.Get("timestamp").Truthy() || m.Get("model").S == "<synthetic>" {
		return nil
	}
	written := usage.Get("cache_creation")
	return &Last{Tool: "claude", TS: o.Get("timestamp").S, Model: logs.FromValue(m.Get("model")), Cwd: logs.FromValue(o.Get("cwd")),
		ContextTokens: tokens(usage, "input_tokens") + tokens(usage, "cache_read_input_tokens") + tokens(usage, "cache_creation_input_tokens"),
		FiveMinute:    num(written.Get("ephemeral_5m_input_tokens")) > 0 && num(written.Get("ephemeral_1h_input_tokens")) == 0}
}

// codexResponse reads a line of a Codex rollout, nil when it counts no response's tokens. lines are the last ones of the file.
func codexResponse(line, path string, lines []string) *Last {
	o, _ := py.Loads(line)
	usage := o.Get("payload").Get("info").Get("last_token_usage")
	if !usage.Truthy() || !o.Get("timestamp").Truthy() {
		return nil
	}
	last := &Last{Tool: "codex", TS: o.Get("timestamp").S, ContextTokens: tokens(usage, "input_tokens")}
	for _, l := range slices.Backward(lines) {
		if last.Model = codexModel(l); last.Model.Truthy() {
			return last
		}
	}
	logs.ReadRawLines(path, func(l string) { // named before a long turn: read the whole file
		if m := codexModel(l); m.Truthy() {
			last.Model = m
		}
	})
	return last
}

// codexModel is the model a turn_context line names.
func codexModel(line string) logs.NS {
	if !strings.Contains(line, `"turn_context"`) {
		return logs.NS{}
	}
	o, _ := py.Loads(line)
	if o.Get("type").S != "turn_context" {
		return logs.NS{}
	}
	return logs.FromValue(o.Get("payload").Get("model"))
}

func tokens(usage py.Value, key string) int64 { return int64(num(usage.Get(key))) }

// Idle is the estimate for one transcript.
type Idle struct {
	Last
	File       string
	GapMin     float64
	Expired    bool
	ResumeCost float64
	Assumed    bool // priced like another model: the price table has no row for this one
}

// Estimate is what resuming a transcript now would cost if its prompt cache expired (idle.estimate).
func Estimate(path string, now time.Time) *Idle {
	r := LastResponse(path)
	if r == nil {
		return nil
	}
	ts := logs.ParseTime(r.TS)
	if ts == logs.NaT {
		return nil
	}
	gap := float64(now.UnixNano()-ts) / 1e9 / 60
	perTok, ttl, known := resumePrice(r, now)
	for _, k := range []string{"LEAK_CACHE_TTL_MIN_" + strings.ToUpper(r.Tool), "LEAK_CACHE_TTL_MIN"} {
		if v := os.Getenv(k); v != "" {
			if f, err := strconv.ParseFloat(v, 64); err == nil {
				ttl = f
				break
			}
		}
	}
	return &Idle{Last: *r, File: path, GapMin: gap, Expired: gap > ttl, ResumeCost: float64(r.ContextTokens) * perTok / 1e6, Assumed: !known}
}

// resumePrice is what resuming now costs per million tokens of context beyond reading the cache, and the cache's lifetime
// in minutes: the whole context is written to the cache again, for Claude at the write rate of the lifetime the session used
// (1 hour unless its last write was a 5-minute one), for Codex at the input rate. known is false when the price is another
// model's.
func resumePrice(r *Last, now time.Time) (perTok, ttl float64, known bool) {
	ttl = ttlMinutes[r.Tool]
	p := config.Prices().ResponseAt(r.Tool, r.Model.S, now, r.ContextTokens, 0, 0, 0, 0, !r.FiveMinute)
	if r.FiveMinute {
		ttl = 5
	} else if r.Tool == "codex" && p.TTL > 0 {
		ttl = p.TTL.Minutes()
	}
	if r.Tool == "codex" {
		return p.In - p.Read, ttl, p.Known
	}
	return p.Write - p.Read, ttl, p.Known
}

// recentFiles: Claude transcripts one folder deep (no sub-agents) and Codex rollouts, modified in the last days.
func recentFiles(claudeDir, codexDir string, days int, now time.Time) []string {
	cutoff := now.Add(-time.Duration(days) * 24 * time.Hour)
	var out []string
	consider := func(p string) {
		if logs.IsSubagentPath(p) {
			return
		}
		if fi, err := os.Stat(p); err == nil && !fi.ModTime().Before(cutoff) {
			out = append(out, p)
		}
	}
	ents, _ := os.ReadDir(claudeDir)
	for _, e := range ents {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		files, _ := filepath.Glob(filepath.Join(claudeDir, e.Name(), "*.jsonl"))
		for _, f := range files {
			if !strings.HasPrefix(filepath.Base(f), ".") {
				consider(f)
			}
		}
	}
	for _, s := range logs.Discover(logs.Discovery{CodexDirs: []string{codexDir}}) {
		if strings.HasSuffix(s.Path, ".jsonl") {
			consider(s.Path)
		}
	}
	return out
}

// IdleReport lists recent sessions whose cache has probably expired and what resuming would cost.
func IdleReport(claudeDir, codexDir string, days int, now time.Time) string {
	var rows []*Idle
	for _, f := range recentFiles(claudeDir, codexDir, days, now) {
		if e := Estimate(f, now); e != nil && e.Expired && e.ResumeCost >= 0.05 && e.GapMin <= float64(days*1440) {
			rows = append(rows, e)
		}
	}
	slices.SortStableFunc(rows, func(a, b *Idle) int { return cmp.Compare(b.ResumeCost, a.ResumeCost) })
	lines := []string{py.Fill(messages.Idle["title"], "days", days)}
	if len(rows) == 0 {
		lines = append(lines, messages.Idle["none"])
		return strings.Join(lines, "\n")
	}
	total := len(rows)
	if len(rows) > 15 {
		rows = rows[:15]
	}
	for _, r := range rows {
		// the same project label as the leak check, and a short session key: no home path, no full file name
		lines = append(lines, py.Fill(messages.Idle["line"], "tool", r.Tool, "hours", r.GapMin/60, "ktok", float64(r.ContextTokens)/1000, "usd", r.ResumeCost,
			"where", pipeline.ProjectOf(r.Cwd), "file", shortKey(r.File)))
		if r.Assumed {
			lines[len(lines)-1] += py.Fill(messages.Idle["assumed"], "model", config.Prices().FallbackRow(r.Tool).ID)
		}
	}
	if total > len(rows) {
		lines = append(lines, py.Fill(messages.Idle["showing"], "n", len(rows), "m", total))
	}
	lines = append(lines, messages.Idle["advice1"], messages.Idle["advice2"])
	return strings.Join(lines, "\n")
}

// shortKey is the last 8 characters of a session id, from its file name.
func shortKey(path string) string {
	b := strings.TrimSuffix(strings.TrimSuffix(filepath.Base(path), ".zst"), ".jsonl")
	return py.Tail(b, 8)
}

// startCwd is the folder a session started in: the first one its log names, looked for in the first 256 kB.
func startCwd(path string) logs.NS {
	f, err := os.Open(path)
	if err != nil {
		return logs.NS{}
	}
	defer f.Close()
	buf := make([]byte, 256<<10)
	n, _ := io.ReadFull(f, buf)
	for _, line := range strings.Split(string(buf[:n]), "\n") {
		if strings.Contains(line, `"cwd"`) {
			o, _ := py.Loads(strings.TrimSuffix(line, "\r"))
			if cwd := o.Get("cwd").Or(o.Get("payload").Get("cwd")); cwd.Truthy() { // Claude Code, Codex
				return logs.FromValue(cwd)
			}
		}
	}
	return logs.NS{}
}
