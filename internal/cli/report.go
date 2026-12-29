package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/messages"
	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
	"github.com/Mango-Juice/agent-leeway/internal/py"
	"github.com/Mango-Juice/agent-leeway/internal/report"
)

func cmdReport(args []string, out, errw io.Writer) int {
	fs := newFlags("report", errw)
	o := driftOpts{store: &compareStore{errw: errw}}
	addCommon(fs, &o.logOpts)
	addDrift(fs, &o)
	runDriftFirst := fs.Bool("run-drift", false, "run the in-depth check first (default: use results already checked)")
	dir := fs.String("out", "", "report folder (default: "+config.ReportDir()+")")
	quoteChars := fs.Int("quote-chars", 160, "maximum length of evidence excerpts")
	asJSON := fs.Bool("json", false, "print the report paths and, per tool, the sessions in the window, judged and not judged, as JSON instead of the summary")
	if err := fs.Parse(args); err != nil {
		return helpRC(err)
	}
	o.setFlags = givenFlags(fs)
	if !o.checkTool(errw) {
		return 2
	}
	messages.SetLang(config.Language(o.lang))
	now := config.Now()
	since, err := parseSince(o.since, now)
	if err != nil {
		say(errw, err.Error())
		return 2
	}
	if *runDriftFirst {
		if rc := runDrift(&o, out, errw, true); rc != 0 {
			return rc
		}
	}
	fail := func(err error, rc int) int {
		say(errw, err.Error())
		return rc
	}
	r := &reportRun{o: &o, now: now, since: since}
	if err := r.read(errw); err != nil {
		return fail(err, 1)
	}
	groupOn, err := groupingState(&o)
	if err != nil {
		return fail(err, 2)
	}
	st := report.NewStory(r.model(groupOn, *quoteChars, errw)) // one story for the files, the summary and --json
	md, html := report.Build(st)
	pm, ph, err := report.Write(md, html, *dir, now)
	if err != nil {
		return fail(err, 1)
	}
	if *asJSON {
		return reportJSON(out, st, pm, ph, r.counts, r.agyJudge)
	}
	fmt.Fprint(out, py.ReplaceSurrogates(st.Terminal(ph), "�"))
	return 0
}

// reportRun is one report: what was read for it, and what is counted from that.
type reportRun struct {
	o          *driftOpts
	now, since time.Time

	x      leakSet
	tb     *pipeline.Tables
	copies *drift.Copies
	all    []py.Value       // every stored result
	stored []py.Value       // those that read something of the window
	sel    []drift.Selected // the sessions the in-depth side shows

	counts   map[string]sessionCounts // of the asked-for tools
	agyJudge string                   // who judges Antigravity CLI sessions ("" when there are none in the report)
}

// read reads the logs and the stored results. The leak side always reads both tools; --tool limits the in-depth side
// (which sessions are judged and shown).
func (r *reportRun) read(errw io.Writer) (err error) {
	lo := r.o.logOpts
	if lo.tool != "agy" { // --tool agy reads only the Antigravity CLI logs (the others would cost minutes for nothing)
		lo.tool = ""
	}
	// the Antigravity CLI logs back to the oldest window a saved cost record may cover (60 days, then one window),
	// so its part of that record's window is read, not missing (agyCovers); they are small, and keep every conversation
	lo.agyFrom = r.now.AddDate(0, 0, -report.CmpMaxAgeDays).Add(-r.now.Sub(r.since)).Add(-24 * time.Hour)
	if r.x, r.tb, err = leakReports(&lo, r.since, r.now, true, errw); err != nil {
		return err
	}
	r.copies = drift.NewCopies(r.tb)
	if err := drift.ResultsUnreadable(r.o.cacheDir()); err != nil {
		say(errw, py.Fill(messages.Drift["stored_unreadable_report"], "msg", err.Error()))
	}
	if err := drift.GroupsUnreadable(r.o.cacheDir()); err != nil {
		say(errw, py.Fill(messages.Drift["groups_left_out"], "msg", err.Error()))
	}
	r.all = r.copies.LoadResults(r.o.cacheDir()) // read once: the comparison uses all of it, the window what was read of it
	r.stored = r.copies.ReadSince(r.all, r.since, r.now)
	var tools []string
	if r.o.tool != "" {
		tools = []string{r.o.tool}
	}
	r.sel = r.shown(tools)
	return nil
}

func (r *reportRun) shown(tools []string) []drift.Selected {
	return shownSessions(r.o, r.tb, r.copies, r.stored, tools, r.since, r.now)
}

// model is the report's content.
func (r *reportRun) model(groupOn map[string]bool, quoteChars int, errw io.Writer) *report.Model {
	once, unplaced := r.copies.Results(r.stored, r.sel)
	recs := drift.ResultsInOrder(once, r.sel)
	groups := shownGroups(drift.MarkFileRules(drift.LoadGroups(r.o.cacheDir()), r.all), recs, groupOn)
	m := newModel(r.x.R, recs, config.Language(r.o.lang), r.now, r.since, quoteChars, groups, nil, errw)
	m.Tool, m.Unplaced = r.o.tool, unplaced
	inWin := r.countSessions(m)
	if rb, err := loadRubric(r.o); err == nil {
		m.NoteRules(rb.Version, recheckCmd(r.o))
	}
	ended, _ := drift.WithoutCaller(r.sel, drift.CallerKeys(r.tb, drift.CallerIDs(os.Getenv)))
	m.WentOn = r.copies.WentOn(r.stored, ended)
	if r.o.tool == "" && r.o.project == "" && !r.o.includeAuto { // the check is then for every session with a request of the person
		m.NotForCheck = m.NSessions - m.InWindow
	}
	if _, ok := r.counts["agy"]; ok {
		r.agyJudge = agyJudgeChoice(r.o)
	}
	m.AgyOff = r.agyJudge == "off"
	m.Setup = setupItems(r.o, r.tb, r.sel, r.since, r.now)
	m.Compare = compareWithPrevious(r.o, r.tb, r.x, report.RecordsByJudge(recs), r.since, r.now, inWin, r.all)
	return m
}

// countSessions counts, per tool, the sessions in the window (returned) and how many have a judged result. A report
// asked for one tool shows only that tool's in-depth results and says how many of the other tool's are kept out; the
// summary ends with the asked-for tools' sessions that were never judged (an agent offers the in-depth check from it).
func (r *reportRun) countSessions(m *report.Model) (inWin map[string]int) {
	inWin, r.counts = map[string]int{}, map[string]sessionCounts{}
	m.InWindow, m.Outdated, m.CheckedBefore = 0, map[string]int{}, map[string]int{}
	m.Unjudged, m.OtherJudged = map[string]int{}, map[string]int{}
	for _, t := range reportTools(&r.o.logOpts) {
		sel := r.shown([]string{t})
		judged := len(drift.Latest(drift.ResultsOf(r.stored, sel)))
		inWin[t] = len(sel)
		m.Outdated[t] = drift.Outdated(r.all, sel) // all: also one given up whose later messages no check has read
		m.CheckedBefore[t] = len(drift.Latest(drift.ResultsOf(r.all, sel))) - judged
		if r.o.tool != "" && t != r.o.tool {
			if judged > 0 {
				m.OtherJudged[t] = judged
			}
			continue
		}
		m.InWindow += len(sel)
		r.counts[t] = sessionCounts{len(sel), judged, len(sel) - judged, m.Outdated[t]}
		if judged < len(sel) {
			m.Unjudged[t] = len(sel) - judged
		}
	}
	return inWin
}

// sessionCounts are one tool's sessions in the window, as report --json gives them.
type sessionCounts struct {
	Sessions int `json:"sessions"`
	Judged   int `json:"judged"`
	Unjudged int `json:"unjudged"`
	Outdated int `json:"outdated"` // of unjudged, those with a judgment of an input that was not right
}

// reportJSON is `report --json`: the report files and, per asked-for tool, the sessions in the window, judged and
// not judged, so an agent can tell "nothing judged for this tool" from "judged" without reading the summary.
func reportJSON(out io.Writer, st *report.Story, md, html string, tools map[string]sessionCounts, agyJudge string) int {
	// the check-up's two parts: "cost" (money lost to habits) is always done; "asked" (did the agent do what you
	// asked) is done, partial or not_started for the asked-for tools
	j, u := 0, 0
	for _, c := range tools {
		j, u = j+c.Judged, u+c.Unjudged
	}
	asked := "done"
	switch {
	case u > 0 && j == 0:
		asked = "not_started"
	case u > 0:
		asked = "partial"
	}
	v := struct {
		Markdown  string                   `json:"markdown"`
		HTML      string                   `json:"html"`
		From      string                   `json:"from"`
		To        string                   `json:"to"`
		Parts     map[string]string        `json:"parts"`
		PartsLine string                   `json:"parts_line,omitempty"`
		Tools     map[string]sessionCounts `json:"tools"`
		NotJudged string                   `json:"not_judged,omitempty"`
		First     string                   `json:"message_first,omitempty"` // line ①: relay word for word
		Last      string                   `json:"message_last,omitempty"`  // line ⑤: the last line of the message
		// the judge of Antigravity CLI sessions when they are in the report: "off" (none chosen, the default),
		// "agy", "claude" or "codex"
		AgyJudge string `json:"agy_judge,omitempty"`
	}{Markdown: md, HTML: html, From: st.M.From, To: st.M.To, Parts: map[string]string{"cost": "done", "asked": asked}, PartsLine: st.PartsLine(),
		Tools: tools, NotJudged: st.NotJudgedLine(), First: st.PartsLine(), Last: st.AskLine(), AgyJudge: agyJudge}
	b, _ := json.MarshalIndent(v, "", "  ")
	fmt.Fprintln(out, string(b))
	return 0
}

// reportTools are the tools a report counts sessions for: Claude Code and Codex, and Antigravity CLI when its logs
// are read (--tool agy reads only those).
func reportTools(o *logOpts) []string {
	if o.tool == "agy" {
		return []string{"agy"}
	}
	return config.ReadTools(len(o.agy()) > 0)
}
