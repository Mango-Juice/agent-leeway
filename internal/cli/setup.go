package cli

import (
	"math"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/agysetup"
	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/pipeline"
	"github.com/Mango-Juice/agent-leeway/internal/report"
)

// setupItems are the "Your setup" rows from the main-thread sessions active in the window. Only counts,
// lengths, skill names and paths come from the logs; from the settings, only "skillOverrides" (Claude Code) and
// "project_doc_max_bytes" (Codex config.toml) are read. The Antigravity CLI rows read the rule files themselves
// (agySetup): their sizes and the trigger line of the files in rules/.
//
// Only the sessions the rest of the report is about count (skill uses count every file active in the window): direct conversations with a request in the window (not
// automations, unless --include-auto), of the tools and the project asked for (--tool, --project).
func setupItems(o *driftOpts, tb *pipeline.Tables, since, now time.Time) []report.SetupItem {
	var tools []string
	if o.tool != "" {
		tools = []string{o.tool}
	}
	sel := map[string]string{}
	chosen := drift.Select(tb, since, now.Add(time.Minute), tools, o.project, o.includeAuto, 0)
	for _, s := range chosen {
		sel[s.Key] = s.Project
	}
	agy := agySetup(o, tb, chosen, now)
	// skill uses count from every log file of the tool active in the window (automations, sub-agent threads, other
	// projects): calling a used skill unused is the costly mistake, so uses are counted wide; the sessions that count
	// toward the list stay the report's
	from, to := since.UnixNano(), now.Add(time.Minute).UnixNano()
	useBy := map[string]report.SkillUse{}
	add := func(m *map[string]int, from map[string]int) {
		for k, n := range from {
			if *m == nil {
				*m = map[string]int{}
			}
			(*m)[k] += n
		}
	}
	var obs []report.SetupObs
	for _, r := range tb.Setups {
		if (o.tool == "" || o.tool == r.Tool) && r.End >= from && r.Start <= to {
			u := useBy[r.Tool]
			add(&u.Named, r.Setup.SkillUses)
			add(&u.Mentions, r.Setup.SkillMentions)
			useBy[r.Tool] = u
		}
		proj, ok := sel[r.Key.S]
		if !r.Key.OK || !ok {
			continue
		}
		obs = append(obs, report.SetupObs{Tool: r.Tool, Project: proj, Cwd: r.Cwd.S, Key: r.Key.S, S: r.Setup})
	}
	if len(obs) == 0 {
		return agy
	}
	nameOnly := map[string]map[string]bool{}
	return append(report.BuildSetup(obs, report.SetupOpts{
		NameOnly: func(cwd string) map[string]bool {
			if m, ok := nameOnly[cwd]; ok {
				return m
			}
			m := config.SkillNameOnly(cwd)
			nameOnly[cwd] = m
			return m
		},
		AgentsLimit: config.CodexDocMaxBytes(),
		Home:        config.Home(),
		Uses:        useBy["claude"].Named,
		UseBy:       useBy,
		Days:        int(math.Round(now.Sub(since).Hours() / 24)),
		Now:         now,
	}), agy...)
}

// agySetup are the Antigravity CLI rows: the rule files of each project's workspace folder, read now. The folder is
// the workspace agy stored for the project's newest chosen session (in its conversation database); a working folder
// guessed from the commands a conversation ran is not used, as agy reads no rules below the folder it started in. A
// project whose stored workspace is unknown or gone is passed over for its sessions before, newest first, until one is known; with none known it is left out. With no agy
// session in the report (none logged, "agy": false, --tool) nothing is read, the personal files included.
func agySetup(o *driftOpts, tb *pipeline.Tables, chosen []drift.Selected, now time.Time) []report.SetupItem {
	conv := map[string]string{}
	for _, x := range tb.Threads {
		if x.Tool == "agy" && x.SessionID.OK {
			if _, ok := conv[x.Tool+":"+x.SessionID.S]; !ok {
				conv[x.Tool+":"+x.SessionID.S] = x.ThreadID
			}
		}
	}
	brain := o.agy()
	var dirs []agysetup.Dir
	got, seen := map[string]bool{}, false
	for _, s := range chosen { // newest first
		if s.Tool != "agy" {
			continue
		}
		seen = true
		if got[s.Project] {
			continue
		}
		if d := logs.AgyStoredWorkspace(brain, conv[s.Key]); d != "" {
			got[s.Project] = true
			dirs = append(dirs, agysetup.Dir{Project: s.Project, Path: d})
		}
	}
	if !seen {
		return nil
	}
	home := config.Home()
	return report.BuildAgySetup(agysetup.Scan(dirs, home), home, now)
}
