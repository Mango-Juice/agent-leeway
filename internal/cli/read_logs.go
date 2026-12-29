package cli

import (
	"cmp"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/messages"
	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// logOpts are the options shared by commands that read logs.
type logOpts struct {
	since      string
	tool       string
	cache      string
	refresh    bool
	claudeDir  string
	codexDir   string
	agyDir     string
	readFrom   time.Time // drift: read the logs from here, before the window it speaks of (zero = no)
	agyFrom    time.Time // report: read the Antigravity CLI logs from here when earlier than the window (zero = no)
	noArchived bool
	workers    int
	lang       string
}

func addLogDirs(fs *flag.FlagSet, o *logOpts) {
	fs.StringVar(&o.claudeDir, "claude-dir", "", "Claude Code transcripts folder (default: "+config.ClaudeDir()+")")
	fs.StringVar(&o.codexDir, "codex-dir", "", "Codex sessions folder (default: "+config.CodexDir()+")")
	fs.StringVar(&o.agyDir, "agy-dir", "", "Antigravity CLI conversations folder, read instead of the default ones (default: "+config.AgyStandardDir()+" and "+config.AgyOrcaPattern()+", read when they exist; settings \"agy\": false turns them off)")
}

func addCommon(fs *flag.FlagSet, o *logOpts) {
	fs.StringVar(&o.since, "since", "30d", "window, e.g. 30d, 2w, 12h")
	fs.StringVar(&o.tool, "tool", "", "only one tool: claude, codex or agy (Antigravity CLI); all = every tool whose logs are found, the default")
	fs.StringVar(&o.cache, "cache", "", "cache folder (default: "+config.CacheDir()+")")
	fs.BoolVar(&o.refresh, "refresh", false, "ignore the cache and read the logs again")
	fs.BoolVar(&o.noArchived, "no-archived", false, "do not read Codex archived_sessions")
	fs.IntVar(&o.workers, "workers", 0, "parallel log readers (default: number of CPUs)")
	fs.StringVar(&o.lang, "lang", "", "language of the summary and report: en or ko (default: settings.json \"language\", then LC_ALL / LANG, then en)")
	addLogDirs(fs, o)
}

// dirs applies --claude-dir / --codex-dir, then settings.json, then the detected defaults.
func (o *logOpts) dirs() (claude, codex string, codexDirs []string) {
	st := config.UserSettings()
	claude = cmp.Or(o.claudeDir, st.ClaudeDir, config.ClaudeDir())
	codex = cmp.Or(o.codexDir, st.CodexDir, config.CodexDir())
	codexDirs = []string{codex}
	if !o.noArchived {
		codexDirs = append(codexDirs, filepath.Join(filepath.Dir(filepath.Clean(codex)), "archived_sessions"))
	}
	return claude, codex, codexDirs
}

// agyChosen is the Antigravity CLI folder the user named, read instead of the default ones: --agy-dir, then
// settings.json "agy_dir", then LEEWAY_AGY_DIR ("" when none is named).
func (o *logOpts) agyChosen() string {
	return cmp.Or(o.agyDir, config.UserSettings().AgyDir, os.Getenv("LEEWAY_AGY_DIR"))
}

// agy are the Antigravity CLI folders to read, none when it is not read: when settings.json says "agy": false, unless the
// command line asks for them (--agy-dir, --tool agy). Otherwise the folder the user named, or the default folders that
// exist (config.AgyDefaultDirs), like the Claude Code and Codex logs. --tool agy and "agy": true ask for the default
// ones: the standard folder is then given also when it cannot be looked at, or when no folder is found, so that reading
// it says why.
func (o *logOpts) agy() []string {
	on := config.UserSettings().Agy
	if on != nil && !*on && o.agyDir == "" && o.tool != "agy" {
		return nil
	}
	if d := o.agyChosen(); d != "" {
		return []string{d}
	}
	asked := o.tool == "agy" || (on != nil && *on)
	dirs := config.AgyDefaultDirs()
	if std := config.AgyStandardDir(); asked && !slices.Contains(dirs, std) {
		if _, err := os.Stat(std); len(dirs) == 0 || err != nil && !os.IsNotExist(err) {
			return append([]string{std}, dirs...)
		}
	}
	return dirs
}

func (o *logOpts) cacheDir() string { return cmp.Or(o.cache, config.CacheDir()) }

func (o *logOpts) checkTool(errw io.Writer) bool {
	if o.tool == "all" {
		o.tool = ""
	}
	if o.tool != "" && !slices.Contains(config.ToolNames(), o.tool) {
		fmt.Fprintln(errw, "--tool must be claude, codex or agy")
		return false
	}
	if !config.ValidLanguage(o.lang) {
		fmt.Fprintln(errw, "--lang must be en or ko")
		return false
	}
	return true
}

var sinceRE = regexp.MustCompile(`^(\d+)\s*([dhw])$`)

// parseSince turns 30d / 2w / 12h into the window start.
func parseSince(s string, now time.Time) (time.Time, error) {
	m := sinceRE.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return time.Time{}, errors.New(messages.Cli["since_format"])
	}
	n, err := strconv.Atoi(m[1])
	unit := map[string]time.Duration{"h": time.Hour, "d": 24 * time.Hour, "w": 7 * 24 * time.Hour}[m[2]]
	if err != nil || n <= 0 || time.Duration(n) > (100*365*24*time.Hour)/unit { // at most about 100 years, no overflow
		return time.Time{}, errors.New(messages.Cli["since_format"])
	}
	return now.Add(-time.Duration(n) * unit), nil
}

// explicitDir reports whether the user chose a tool's log folder (flag, settings or environment): a missing chosen folder
// is an error, a missing default folder only means the tool is not used here.
func (o *logOpts) explicitDir(tool string) bool {
	st := config.UserSettings()
	switch tool {
	case "claude":
		return cmp.Or(o.claudeDir, st.ClaudeDir, os.Getenv("LEEWAY_CLAUDE_DIR"), os.Getenv("CLAUDE_CONFIG_DIR")) != ""
	case "codex":
		return cmp.Or(o.codexDir, st.CodexDir, os.Getenv("LEEWAY_CODEX_DIR"), os.Getenv("CODEX_HOME")) != ""
	}
	return o.agyChosen() != ""
}

// loadTables reads logs touched since `from` (minus a day) and builds every table. It says which folders were
// read and how many session files each had, and fails when a chosen folder is missing or unreadable, or when no
// log file exists at all.
func loadTables(o *logOpts, from time.Time, errw io.Writer) (*pipeline.Tables, error) {
	claude, _, codexDirs := o.dirs()
	if o.tool == "agy" { // only the Antigravity CLI logs: reading the others would cost minutes and gigabytes for nothing
		claude, codexDirs = "", nil
	}
	drift.AgyCache = o.cacheDir()
	logs.AgyJudge.Dir, logs.AgyJudge.IDs = drift.AgyJudgeDir(), drift.AgyJudgeIDs(o.cacheDir()) // Leeway's own agy judge runs
	readFrom := cmp.Or(o.readFrom, from)
	agyFrom := readFrom
	if !o.agyFrom.IsZero() && o.agyFrom.Before(agyFrom) {
		agyFrom = o.agyFrom
	}
	dayBefore := func(t time.Time) int64 { return t.Add(-24 * time.Hour).UnixNano() }
	epoch := func(t time.Time) float64 { return float64(dayBefore(t)) / 1e9 }
	srcs, folders := logs.DiscoverReport(logs.Discovery{CodexDirs: codexDirs, ClaudeDir: claude, AgyDirs: o.agy(),
		SinceEpoch: epoch(from), ReadSinceEpoch: epoch(readFrom), AgySinceEpoch: epoch(agyFrom)})
	oldestClaude, oldestAgy, err := reportFolders(o, folders, from, errw)
	if err != nil {
		return nil, err
	}
	fc := logs.NewFileCache(o.cacheDir())
	if o.refresh { // --refresh re-reads every file and rewrites its cache entry; entries of vanished files go
		for _, s := range srcs {
			fc.Forget(s.Path)
		}
		fc.Prune(srcs)
	}
	if len(srcs) > 300 {
		say(errw, py.Fill(messages.Cli["reading"], "n", len(srcs)))
	}
	files, skipped := logs.Load(srcs, o.workers, fc)
	tb := pipeline.FromFiles(files)
	tb.Skipped = len(skipped)
	tb.OldestClaude, tb.OldestAgy = oldestClaude, oldestAgy
	tb.ReadFrom = dayBefore(agyFrom) // where the Antigravity CLI files were read from (agyCovers)
	tb.Build()
	warnStats(tb, errw)
	for i, p := range skipped {
		if i == 5 {
			say(errw, py.Fill(messages.Cli["skip_more"], "n", len(skipped)-5))
			break
		}
		fmt.Fprintln(errw, "  "+p)
	}
	return tb, nil
}

// reportFolders prints what each log folder held and turns missing or unreadable folders into errors.
func reportFolders(o *logOpts, folders []logs.Folder, from time.Time, errw io.Writer) (int64, int64, error) {
	total, inWindow := 0, 0
	var newest, oldestClaude, oldestAgy int64
	var problems []string
	folders = o.sumOrcaHomes(folders, errw)
	for i, f := range folders {
		if o.tool != "" && f.Tool != o.tool {
			continue
		}
		archived := f.Tool == "codex" && i > 0
		name := messages.Tool[f.Tool]
		if archived {
			name += " (archived)"
		}
		if f.Err != nil {
			if p := o.folderProblem(f, name, archived, errw); p != "" {
				problems = append(problems, p)
			}
			continue
		}
		if archived && f.Files == 0 {
			continue
		}
		say(errw, py.Fill(messages.Cli["folder_read"], "tool", name, "dir", f.Dir, "n", f.Files, "w", f.InWindow))
		if f.Unreadable > 0 {
			say(errw, py.Fill(messages.Cli["folder_sub_unreadable"], "n", f.Unreadable))
		}
		total += f.Files
		inWindow += f.InWindow
		newest = max(newest, f.Newest)
		if f.Tool == "claude" && f.Files > 0 {
			oldestClaude = f.Oldest
		}
		if f.Tool == "agy" && f.Files > 0 && (oldestAgy == 0 || f.Oldest < oldestAgy) {
			oldestAgy = f.Oldest
		}
	}
	if len(problems) > 0 {
		return 0, 0, errors.New(strings.Join(problems, "\n"))
	}
	if total == 0 {
		return 0, 0, errors.New(messages.Cli["no_logs"])
	}
	if inWindow == 0 {
		say(errw, py.Fill(messages.Cli["none_in_window"], "date", time.Unix(0, newest).In(time.Local).Format("2006-01-02")))
	}
	// Claude Code deletes transcripts after 30 days by default: say so when the window reaches before the oldest one
	if oldestClaude > 0 && from.UnixNano() < oldestClaude {
		say(errw, py.Fill(messages.Cli["claude_retention"], "date", time.Unix(0, oldestClaude).In(time.Local).Format("2006-01-02")))
	}
	return oldestClaude, oldestAgy, nil
}

// folderProblem is the error of a folder that could not be read, or "" when that is none: a default folder that is not
// there (said on errw), or no archived sessions.
func (o *logOpts) folderProblem(f logs.Folder, name string, archived bool, errw io.Writer) string {
	switch {
	case !os.IsNotExist(f.Err):
		return py.Fill(messages.Cli["folder_unreadable"], "tool", name, "dir", f.Dir, "err", f.Err.Error())
	case archived:
		return ""
	case o.explicitDir(f.Tool):
		return py.Fill(messages.Cli["folder_missing"], "tool", name, "dir", f.Dir)
	}
	say(errw, py.Fill(messages.Cli["folder_absent"], "tool", name, "dir", f.Dir))
	return ""
}

// sumOrcaHomes prints which agy homes of the Orca app could not be read, and puts the others (one per chat, so there
// can be many) into one folder named by their pattern. Leeway found them itself, so one that cannot be read is
// skipped, not an error. A folder the user named is left as it is.
func (o *logOpts) sumOrcaHomes(folders []logs.Folder, errw io.Writer) []logs.Folder {
	if o.agyChosen() != "" {
		return folders
	}
	var out []logs.Folder
	sum := logs.Folder{Tool: "agy", Dir: config.AgyOrcaPattern()}
	read := 0
	for _, f := range folders {
		switch {
		case f.Tool != "agy" || !config.IsAgyOrcaDir(f.Dir):
			out = append(out, f)
		case f.Err == nil:
			sum.Add(f)
			read++
		case !os.IsNotExist(f.Err) && (o.tool == "" || o.tool == "agy"):
			say(errw, py.Fill(messages.Cli["folder_unreadable"], "tool", messages.Tool["agy"], "dir", f.Dir, "err", f.Err.Error()))
		}
	}
	if read > 0 {
		out = append(out, sum)
	}
	return out
}

// warnStats reports what could not be used instead of dropping it silently.
func warnStats(tb *pipeline.Tables, errw io.Writer) {
	s := tb.Stats
	if tb.Skipped > 0 {
		say(errw, py.Fill(messages.Cli["skip_unreadable_n"], "n", tb.Skipped))
	}
	if s.Broken > 0 || s.NotObject > 0 {
		say(errw, py.Fill(messages.Cli["broken_lines"], "n", s.Broken+s.NotObject))
	}
	n := 0
	for _, v := range s.Unknown {
		n += v
	}
	if n > 0 {
		kinds := s.UnknownKinds()
		if len(kinds) > 5 {
			kinds = append(kinds[:5], "…")
		}
		say(errw, py.Fill(messages.Cli["unknown_records"], "n", n, "kinds", strings.Join(kinds, ", ")))
	}
	if s.UsageOnlyNew > 0 {
		say(errw, py.Fill(messages.Cli["usage_format_changed"], "n", s.UsageOnlyNew))
	}
}

// prevWindow is the start of the window before [since, now). report and drift both read the logs from there, so a
// session that goes on in a second file is the same one, started by the same, in both.
func prevWindow(since, now time.Time) time.Time { return since.Add(-now.Sub(since)) }
