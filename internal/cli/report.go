package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/advice"
	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/leak"
	"github.com/Mango-Juice/agent-leeway/internal/py"
	"github.com/Mango-Juice/agent-leeway/internal/report"
)

// bundledRubric is the version id of the bundled rubric the validation figures were measured with: without the
// task revision, because the validation ran on the judged text before it (TaskV21).
func bundledRubric() string {
	if rb, err := drift.LoadRubric(""); err == nil {
		v, _, _ := strings.Cut(rb.Version, "+")
		return v
	}
	return "?"
}

// newModel builds the report model from the window's leak report (nil for drift only) and judged records.
// groups are the stored grouping results (none: example mode); leftOut counts sessions of a tool that were not
// selected for judging.
func newModel(R *leak.Report, recs []py.Value, lang string, now, since time.Time, quoteChars int, groups []py.Value, leftOut map[string]int, errw io.Writer) *report.Model {
	cat, err := advice.Load(config.ConfigDir())
	if err != nil {
		fmt.Fprintf(errw, "Your advice.json could not be read (%v); using the built-in advice.\n", err)
	}
	return report.NewModel(report.Input{Leak: R, Records: recs, Advice: cat, Lang: lang, Now: now, Since: since, Until: now,
		PricesRead: config.Prices().Read, BundledRubric: bundledRubric(), QuoteChars: quoteChars, Groups: groups, LeftOut: leftOut,
		StopRule: stopRules(R), RuleFiles: ruleFiles(recs)})
}

// stopRules says, per tool, whether your user-level instruction files already have the rule the repeated-failure
// advice would ask you to paste. Files are read only for tools with a repeated or failing command in the report, in
// memory; nothing of them is kept or sent.
func stopRules(R *leak.Report) map[string]bool {
	if R == nil {
		return nil
	}
	has := map[string]bool{}
	for _, s := range R.Sessions {
		if _, read := has[s.Tool]; read || s.ByCause["repeat"]+s.ByCause["fail"] <= 0 {
			continue
		}
		has[s.Tool] = false
		for _, t := range userInstructions(s.Tool) {
			has[s.Tool] = has[s.Tool] || report.HasStopRule(t)
		}
	}
	return has
}

// ruleFiles are the user-level instruction files of each tool with a judged problem that cites a rule of an instruction
// file, so that the report can show a rule quoted from mid-sentence from its beginning. Read in memory, never sent.
func ruleFiles(recs []py.Value) map[string][]string {
	files := map[string][]string{}
	for _, r := range recs {
		tool := r.Get("tool").S
		if _, read := files[tool]; read {
			continue
		}
		for _, e := range r.Get("out").Get("events").A {
			if strings.HasPrefix(e.Get("instruction").Get("loc").S, "I") {
				files[tool] = userInstructions(tool)
				break
			}
		}
	}
	return files
}

// userInstructions are the texts of a tool's user-level instruction files as they are now. Codex reads one global
// file: AGENTS.override.md when it has text, else AGENTS.md. An override that ReadInstructions does not read gives none:
// it is still the one Codex uses.
func userInstructions(tool string) []string {
	if tool == "codex" {
		dir, within := config.CodexHome(), config.Home()
		home, err := filepath.EvalSymlinks(within)
		real, err2 := filepath.EvalSymlinks(dir)
		if r, err3 := filepath.Rel(home, real); err != nil || err2 != nil || err3 != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
			within = dir // CODEX_HOME outside home: a link may point inside it
		}
		for _, n := range []string{"AGENTS.override.md", "AGENTS.md"} {
			t, ok := drift.ReadInstructions(filepath.Join(dir, n), within)
			if ok && strings.TrimSpace(t) != "" {
				return []string{t}
			}
			if _, err := os.Stat(filepath.Join(dir, n)); err == nil && !ok {
				return nil
			}
		}
		return nil
	}
	var out []string
	for _, x := range drift.CurrentInstructionFiles(tool, "") {
		out = append(out, x.Text)
	}
	return out
}
