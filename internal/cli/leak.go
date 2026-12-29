package cli

import (
	"fmt"
	"io"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/leak"
	"github.com/Mango-Juice/agent-leeway/internal/messages"
	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
	"github.com/Mango-Juice/agent-leeway/internal/py"
	"github.com/Mango-Juice/agent-leeway/internal/report"
)

type leakSet struct {
	R, H, A, P, PH, PA *leak.Report
	E                  *leak.Events // the events behind them, for per-tool sums without reading the tables again
}

func leakReports(o *logOpts, since, now time.Time, withPrev bool, errw io.Writer) (leakSet, *pipeline.Tables, error) {
	prevSince := prevWindow(since, now)
	from := since
	if withPrev {
		from = prevSince
	}
	tb, err := loadTables(o, from, errw)
	if err != nil {
		return leakSet{}, nil, err
	}
	E := leak.LoadEvents(tb, o.tool)
	run := func(s, u time.Time, origin string) *leak.Report {
		return leak.Compute(E, s, u, o.tool, origin, time.Local)
	}
	x := leakSet{R: run(since, now, ""), H: run(since, now, "human"), A: run(since, now, "auto"), E: E}
	if withPrev {
		x.P, x.PH, x.PA = run(prevSince, since, ""), run(prevSince, since, "human"), run(prevSince, since, "auto")
	}
	return x, tb, nil
}

func cmdLeak(args []string, out, errw io.Writer) int {
	fs := newFlags("leak", errw)
	var o logOpts
	addCommon(fs, &o)
	top := fs.Int("top", 5, "sessions to list")
	asJSON := fs.Bool("json", false, "print JSON")
	noPrev := fs.Bool("no-prev", false, "skip the comparison with the previous window")
	if err := fs.Parse(args); err != nil {
		return helpRC(err)
	}
	if !o.checkTool(errw) {
		return 2
	}
	now := config.Now()
	since, err := parseSince(o.since, now)
	if err != nil {
		fmt.Fprintln(errw, err)
		return 2
	}
	x, tb, err := leakReports(&o, since, now, !*noPrev, errw)
	if err != nil {
		fmt.Fprintln(errw, err)
		return 1
	}
	gone := "" // why there is no comparison
	if x.P != nil {
		gone = prevGone(o.tool, tb, prevWindow(since, now), now)
	}
	if gone != "" {
		x.P, x.PH, x.PA = nil, nil, nil
	}
	if *asJSON {
		say(out, py.DumpsOpt(leak.JSON(x.R, x.H, x.A, x.P, x.PH, x.PA), py.DumpOpts{Indent: 1}))
	} else {
		say(out, leak.Render(x.R, *top, x.P, x.H, x.A, x.PH, x.PA, now, time.Local))
		if gone != "" {
			say(out, messages.CliIn(config.Language(o.lang), gone))
		}
		// the leak side of "What to fix first", with what to do per tool
		m := newModel(x.R, nil, config.Language(o.lang), now, since, 0, nil, nil, errw)
		fmt.Fprint(out, py.ReplaceSurrogates("\n"+report.TerminalLeak(m), "�"))
	}
	return 0
}

// prevGone is the message on why the window starting at start is not compared ("" when it is): the logs of the tools shown
// must cover it, the rule the report uses. A window whose older transcripts Claude Code deleted would look like a drop in
// spend, and the Antigravity CLI logs are held to the same rule. Codex keeps its logs, so `--tool codex` keeps its
// comparison.
func prevGone(tool string, tb *pipeline.Tables, start, now time.Time) string {
	switch {
	case (tool == "" || tool == "claude") && !claudeCovers(tb, start, now):
		return "leak_prev_gone"
	case (tool == "" || tool == "agy") && !agyCovers(tb, start):
		return "leak_prev_gone_agy"
	}
	return ""
}
