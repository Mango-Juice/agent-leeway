package report

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/logs"
)

// The setup checks compare each tool's skill list and instruction file with the line its own docs publish. Only counts,
// lengths, skill names and file paths are kept.

const (
	ClaudeMDLines   = 200       // "target under 200 lines per CLAUDE.md file"
	AgentsMDDefault = 32 * 1024 // project_doc_max_bytes default (32 KiB)
)

// SetupItem is one row of "Your setup", from the newest main session of the project shown.
type SetupItem struct {
	Tool         string // claude | codex | agy
	Kind         string // skills (Claude Code) | instr | idle (Codex) | rulesize, rulefmt (agy, read from the files: BuildAgySetup)
	N, K         int    // skills: listed and dropped; instr: lines (CLAUDE.md) or bytes (AGENTS.md)
	Limit        int    // instr: the line (200 lines, or the AGENTS.md limit in bytes)
	Over         bool
	Project      string   // the project of the session shown ("" for your user-level CLAUDE.md)
	File         string   // CLAUDE.md: the longest file, relative to the project (or under ~)
	Names        []string // Claude Code skills whose description was dropped, used least first
	OverIn       []string // other projects over the line
	OverPersonal []string // CLAUDE.md, a project's: your personal files over the line
	SeenAt       time.Time
	Share        float64    // how far over, as a share of the line (ranks setup fixes of one kind)
	Idle         *SkillIdle // skills: the listed skills not used in the period (nil: too few sessions to say)
	Skipped      int        // rulefmt (agy): files in rules/ not judged (a shape not fully understood, or not readable)

	listed  []logs.SkillLine // skills: the list shown, while the rows are built
	listLen int
}

// SkillUse is one tool's skill uses in the window, per skill name: named (the agent's call, a typed command or a
// pick) and inferred (Codex: a command read the skill's SKILL.md or ran its scripts). Both count as a use.
type SkillUse struct {
	Named    map[string]int
	Mentions map[string]int // Codex: skill folders tool calls named (logs.SkillKeys), matched to the list's folders
}

// agyPersonal says the row is of your personal Antigravity CLI files under ~/.gemini (no project).
func (x *SetupItem) agyPersonal() bool { return x.Tool == "agy" && x.Project == "" }

// OverBy is how many bytes of an Antigravity CLI file agy does not read. The count is a lower bound, so this is too.
func (x *SetupItem) OverBy() int {
	if x.Kind != "rulesize" || !x.Over {
		return 0
	}
	return x.N - x.Limit
}

// IdleMinSessions is how many sessions must have recorded the tool's skill list, and must have listed a skill, before it
// is called unused. A skill used in one session of ten goes unused in 20 by chance one time in eight (0.9^20 = 12%).
const IdleMinSessions = 20

// SkillIdle is one tool's skills listed but never used in the period, against the list of the row's session.
type SkillIdle struct {
	Days      int // the period, in days
	Sessions  int // sessions in the period that recorded the list
	Listed    int // skills in the list shown
	Unused    int // of those, listed in at least IdleMinSessions sessions and never used
	New       int // listed in fewer sessions than that: not counted either way
	Uncertain int // sessions whose list was not counted: hidden by config, or cut by the budget (Codex)
	Chars     int // the list's characters
	Idle      int // the unused skills' characters in it
	Groups    []SkillGroup
}

func (x *SkillIdle) Share() float64 {
	if x == nil || x.Chars == 0 {
		return 0
	}
	return float64(x.Idle) / float64(x.Chars)
}

type SkillGroup struct {
	Source string
	Listed int      // the source's skills in the list
	Names  []string // its unused skills
}

func (g SkillGroup) All() bool { return g.Source != "" && len(g.Names) == g.Listed }

// SetupObs is one main-thread log file's setup facts, with its project.
type SetupObs struct {
	Tool, Project, Cwd string
	Key                string // the session ("" counts each file as one)
	S                  logs.Setup
}

// SetupOpts are what the logs do not hold.
type SetupOpts struct {
	NameOnly    func(cwd string) map[string]bool // Claude Code skills set to "name-only" in skillOverrides (user, project, local)
	AgentsLimit int                              // project_doc_max_bytes (0: the default)
	Home        string                           // shown as "~" in file paths
	Uses        map[string]SkillUse              // skill uses in the window per tool, for "used least first" and "not used"
	Days        int                              // the window, in days
	Now         time.Time                        // the window's end (zero: the window is all logged)
}

// BuildSetup makes the rows: per tool and kind, of each project's newest session that recorded the fact, the one
// furthest over (or, when none is over, the largest). A tool or kind nothing was read for gets no row.
func BuildSetup(obs []SetupObs, o SetupOpts) []SetupItem {
	var out []SetupItem
	if w := worstSetup(claudeSkills(obs, o)); w != nil {
		w.Idle = idleSkills(obs, w, o)
		out = append(out, *w)
	}
	for _, items := range [][]SetupItem{claudeInstr(obs, o), codexInstr(obs, o)} {
		if w := worstSetup(items); w != nil {
			out = append(out, *w)
		}
	}
	// Codex has no skill-list row (a budget cut cannot be told apart in the default form), only unused skills, against
	// the newest certain list of the project with the longest one
	if w := worstSetup(codexSkills(obs)); w != nil {
		if w.Idle = idleSkills(obs, w, o); w.Idle != nil {
			out = append(out, *w)
		}
	}
	return out
}

// worstSetup is the candidate furthest over (or, when none is over, the largest), with the other projects over the
// line in OverIn and your personal files over it in OverPersonal (Antigravity CLI: "~/.gemini" in OverIn).
func worstSetup(items []SetupItem) *SetupItem {
	if len(items) == 0 {
		return nil
	}
	slices.SortStableFunc(items, func(a, b SetupItem) int {
		return cmp.Or(b2i(b.Over)-b2i(a.Over), cmp.Compare(b.Share, a.Share), b.K-a.K, b.N-a.N, b.SeenAt.Compare(a.SeenAt))
	})
	w := items[0]
	for _, x := range items[1:] {
		switch {
		case !x.Over || x.Project == w.Project:
		case x.agyPersonal(): // your personal files load in every project
			w.OverIn = append(w.OverIn, "~/.gemini")
		case x.Project == "": // a personal CLAUDE.md
			w.OverPersonal = append(w.OverPersonal, x.File)
		default:
			w.OverIn = append(w.OverIn, x.Project)
		}
	}
	return &w
}

// newest is each project's newest session of a tool for which at gives a time.
func newest(obs []SetupObs, tool string, at func(s *logs.Setup) int64) []*SetupObs {
	by := map[string]*SetupObs{}
	for i := range obs {
		x := &obs[i]
		if x.Tool != tool || at(&x.S) == logs.NaT {
			continue
		}
		if old := by[x.Project]; old == nil || at(&x.S) > at(&old.S) {
			by[x.Project] = x
		}
	}
	var out []*SetupObs
	for _, k := range slices.Sorted(maps.Keys(by)) {
		out = append(out, by[k])
	}
	return out
}

func seenAt(ns int64) time.Time { return time.Unix(0, ns).UTC() }

// claudeSkills are the projects' skill lists: names listed without a description, less those set to "name-only" on
// purpose.
func claudeSkills(obs []SetupObs, o SetupOpts) []SetupItem {
	var items []SetupItem
	used := o.Uses["claude"].Named
	for _, x := range newest(obs, "claude", func(s *logs.Setup) int64 { return s.SkillsAt }) {
		var off map[string]bool
		if o.NameOnly != nil {
			off = o.NameOnly(x.Cwd)
		}
		names := filter(x.S.Bare, func(n string) bool { return !off[n] })
		slices.SortStableFunc(names, func(a, b string) int { return used[a] - used[b] })
		it := SetupItem{Tool: "claude", Kind: "skills", N: x.S.Skills, K: len(names), Over: len(names) > 0, Project: x.Project, Names: names,
			SeenAt: seenAt(x.S.SkillsAt), listed: x.S.Listed, listLen: x.S.ListLen}
		if it.N > 0 {
			it.Share = float64(it.K) / float64(it.N)
		}
		items = append(items, it)
	}
	return items
}

// claudeInstr are the longest CLAUDE.md files. Your user-level file is the same in every project, so it is one candidate
// on its own.
func claudeInstr(obs []SetupObs, o SetupOpts) []SetupItem {
	item := func(f logs.InstrFile, x *SetupObs, project, cwd string) SetupItem {
		return SetupItem{Tool: "claude", Kind: "instr", N: f.Lines, Limit: ClaudeMDLines, Over: f.Lines > ClaudeMDLines, Project: project,
			File: logs.RelPath(f.Path, cwd, o.Home), SeenAt: seenAt(x.S.InstrAt), Share: float64(f.Lines-ClaudeMDLines) / ClaudeMDLines}
	}
	var items []SetupItem
	user := map[string]SetupItem{}
	for _, x := range newest(obs, "claude", func(s *logs.Setup) int64 { return s.InstrAt }) {
		var best logs.InstrFile
		for _, f := range x.S.Instr {
			switch {
			case f.Lines == 0:
			case !userFile(&f, o.Home):
				if f.Lines > best.Lines {
					best = f
				}
			default:
				if u, ok := user[f.Path]; !ok || seenAt(x.S.InstrAt).After(u.SeenAt) {
					user[f.Path] = item(f, x, "", "")
				}
			}
		}
		if best.Lines > 0 {
			items = append(items, item(best, x, x.Project, x.Cwd))
		}
	}
	for _, k := range slices.Sorted(maps.Keys(user)) {
		items = append(items, user[k])
	}
	return items
}

// codexInstr are the AGENTS.md texts Codex sent. Codex cuts the files it reads at project_doc_max_bytes and joins them
// with a blank line, so a cut text is at least the limit long and ends without a newline or carries the separators past
// it. One longer than the limit plus about 1 KiB means Codex used another limit (a profile, -c, another CODEX_HOME): no
// row.
func codexInstr(obs []SetupObs, o SetupOpts) []SetupItem {
	limit := o.AgentsLimit
	if limit <= 0 {
		limit = AgentsMDDefault
	}
	var items []SetupItem
	for _, x := range newest(obs, "codex", func(s *logs.Setup) int64 { return s.AgentsAt }) {
		n := x.S.AgentsBytes
		if n == 0 || n > limit+agentsSlack {
			continue
		}
		items = append(items, SetupItem{Tool: "codex", Kind: "instr", N: n, Limit: limit, Over: n >= limit && (!x.S.AgentsEndsNL || n >= limit+len(agentsSep)),
			Project: x.Project, SeenAt: seenAt(x.S.AgentsAt), Share: float64(n-limit) / float64(limit)})
	}
	return items
}

func codexSkills(obs []SetupObs) []SetupItem {
	var items []SetupItem
	for _, x := range newest(obs, "codex", func(s *logs.Setup) int64 {
		if s.SkillsUncertain {
			return logs.NaT
		}
		return s.SkillsAt
	}) {
		items = append(items, SetupItem{Tool: "codex", Kind: "idle", N: len(x.S.Listed), Project: x.Project, SeenAt: seenAt(x.S.SkillsAt),
			listed: x.S.Listed, listLen: x.S.ListLen})
	}
	return items
}

// idleSkills counts the skills of the row's list that no session used. A skill listed in fewer than IdleMinSessions
// (added lately, or one project's own) is not counted either way.
func idleSkills(obs []SetupObs, it *SetupItem, o SetupOpts) *SkillIdle {
	if len(it.listed) == 0 {
		return nil
	}
	obs = filter(obs, func(x SetupObs) bool { return x.Tool == it.Tool })
	in, sessions, uncertain, oldest := skillLists(obs)
	if sessions < IdleMinSessions {
		return nil
	}
	days := o.Days
	if !o.Now.IsZero() { // no longer than the logs reach
		if d := int(math.Ceil(o.Now.Sub(time.Unix(0, oldest)).Hours() / 24)); d < days || days == 0 {
			days = d
		}
	}
	r := &SkillIdle{Days: days, Sessions: sessions, Listed: len(it.listed), Uncertain: uncertain, Chars: it.listLen}
	used := skillUsed(obs, it.Tool, o)
	by := map[string]*SkillGroup{}
	for _, l := range it.listed {
		g := by[l.Source]
		if g == nil {
			g = &SkillGroup{Source: l.Source}
			by[l.Source] = g
		}
		g.Listed++
		switch {
		case used(l.Name):
		case in[l.Name] < IdleMinSessions:
			r.New++
		default:
			r.Unused++
			r.Idle += l.Chars
			g.Names = append(g.Names, l.Name)
		}
	}
	for _, g := range by {
		if len(g.Names) > 0 {
			slices.Sort(g.Names)
			r.Groups = append(r.Groups, *g)
		}
	}
	// a plugin whose every skill went unused first, then more unused first; the skills of no plugin last
	slices.SortFunc(r.Groups, func(a, b SkillGroup) int {
		return cmp.Or(b2i(a.Source == "")-b2i(b.Source == ""), b2i(b.All())-b2i(a.All()), len(b.Names)-len(a.Names), strings.Compare(a.Source, b.Source))
	})
	return r
}

// skillLists reads one tool's lists per session (a session's files share its key): in how many each skill was listed,
// how many recorded a list, how many only an uncertain one, and when the oldest was recorded.
func skillLists(obs []SetupObs) (in map[string]int, sessions, uncertain int, oldest int64) {
	lists, unsure := map[string]map[string]bool{}, map[string]bool{}
	for i, x := range obs {
		k := cmp.Or(x.Key, fmt.Sprintf("#%d", i))
		if x.S.SkillsUncertain {
			unsure[k] = true
			continue
		}
		if x.S.SkillsAt == logs.NaT {
			continue
		}
		if lists[k] == nil {
			lists[k] = map[string]bool{}
		}
		for _, l := range x.S.Listed {
			lists[k][l.Name] = true
		}
		if oldest == 0 || x.S.SkillsAt < oldest {
			oldest = x.S.SkillsAt
		}
	}
	in = map[string]int{}
	for _, l := range lists {
		for n := range l {
			in[n]++
		}
	}
	for k := range unsure {
		uncertain += b2i(lists[k] == nil)
	}
	return in, len(lists), uncertain, oldest
}

// skillUsed tells whether a skill was used: by its name, by the name without the plugin prefix ("tiles" for
// "atlas:tiles"), or by a mention of any folder it had in the period (a plugin may rename it between versions).
func skillUsed(obs []SetupObs, tool string, o SetupOpts) func(name string) bool {
	use := o.Uses[tool]
	mentioned := map[string]bool{}
	for _, x := range obs {
		for _, l := range x.S.Listed {
			if l.Dir != "" && slices.ContainsFunc(logs.SkillKeys(l.Dir, o.Home), func(k string) bool { return use.Mentions[k] > 0 }) {
				mentioned[l.Name] = true
			}
		}
	}
	return func(name string) bool {
		_, short, ok := strings.Cut(name, ":")
		return use.Named[name] > 0 || ok && use.Named[short] > 0 || mentioned[name]
	}
}

// agentsSep joins Codex's AGENTS.md files; agentsSlack is how far past the limit a text may run (separators).
const (
	agentsSep   = "\n\n"
	agentsSlack = 1024
)

func userFile(f *logs.InstrFile, home string) bool {
	if f.Type == "User" {
		return true
	}
	return home != "" && strings.HasPrefix(filepath.ToSlash(f.Path), strings.TrimRight(filepath.ToSlash(home), "/")+"/.claude/")
}

// KiB is a byte count in whole KiB (at least 1).
func KiB(n int) int { return max(1, (n+512)/1024) }
