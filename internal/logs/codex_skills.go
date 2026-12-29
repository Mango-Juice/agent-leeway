package logs

import (
	"maps"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// Codex's skill list and skill uses. Neither is documented as a log format; the shapes follow
// Codex's source and what its rollouts hold, keyed on which fields are present, not on the CLI version.
//
// Listed: the union, over the session, of the lists Codex sent: a developer message holding <skills_instructions>,
// and world_state host_skills.body (merge patches applied). Lines read "- name: description (file: <root
// alias>/dir/SKILL.md)", with the aliases under "### Skill roots". A skill with another locator (an executor or
// cloud package) has no folder a command could touch, so it is left out: it could never be seen as used.
// Used: a pick (a user message with a <skill><name>…</name><path>…</path> block), or any tool call whose input
// names the skill's folder (see mentions). The input is not read as a shell command: whatever the command does with
// the folder (reads it, runs a script, edits it), naming it counts, so "not used" is never said of a skill a call
// named. The list text itself is not a tool call and never counts.

type codexSkills struct {
	names      map[string]bool   // in Setup.Listed
	dirs       map[string]string // listed folder -> name
	overhead   int               // the longest list text's characters outside its skill lines (headings, roots, how-to)
	body       string            // world_state host_skills.body, patches applied
	hidden     bool              // world_state host_skills.includeInstructions is false
	hiddenEver bool
	entries    map[string]bool // delta form: SKILL.md path -> shown, patches applied
	// listedHash are the hash keys of this file's listed folders (also written from home), kept past the bound
	listedHash map[string]bool
	shown      map[string]bool // folders an entry showed at some point in the session
	shownAt    int64
}

var (
	// the description is greedy, so a "(file: …)" inside it does not end the line early
	cxItemRE = regexp.MustCompile(`^- (.+?):(?: (.*))? ?\((file|executor package|cloud package|custom resource): ([^()]+)\)$`)
	cxRootRE = regexp.MustCompile("^- `([^`]+)` = `([^`]+)`$")
	cxPickRE = regexp.MustCompile(`<skill>\s*<name>([^<]+)</name>(?:\s*<path>([^<]+)</path>)?`)
)

// cxOmitted starts the body Codex sends when every skill was left out for the budget.
const cxOmitted = "Host skills are available but omitted"

func (s *Setup) cxState() *codexSkills {
	if s.cx == nil {
		s.cx = &codexSkills{names: map[string]bool{}, dirs: map[string]string{}, listedHash: map[string]bool{}, shown: map[string]bool{}}
	}
	return s.cx
}

// slash makes a Windows path comparable: forward slashes, a lower-case drive letter.
func slash(p string) string {
	p = strings.ReplaceAll(p, `\`, "/")
	if len(p) >= 2 && p[1] == ':' {
		p = strings.ToLower(p[:1]) + p[1:]
	}
	return p
}

// codexSkillList adds the skills of one list text (a <skills_instructions> block or a host_skills body).
func (s *Setup) codexSkillList(text string, ts int64) {
	if strings.Contains(text, cxOmitted) {
		s.SkillsUncertain = true
		return
	}
	roots := map[string]string{}
	lines := strings.Split(text, "\n")
	for _, l := range lines {
		if m := cxRootRE.FindStringSubmatch(strings.TrimSpace(l)); m != nil {
			roots[m[1]] = strings.TrimRight(slash(m[2]), "/")
		}
	}
	c := s.cxState()
	items, described, itemChars := 0, 0, 0
	for _, l := range lines {
		m := cxItemRE.FindStringSubmatch(strings.TrimSpace(l))
		if m == nil {
			continue
		}
		items++
		chars := utf8.RuneCountInString(l) + 1
		itemChars += chars
		if strings.TrimSpace(m[2]) != "" {
			described++
		}
		if m[3] != "file" {
			continue
		}
		loc := slash(strings.TrimSpace(m[4]))
		if a, rest, ok := strings.Cut(loc, "/"); ok && roots[a] != "" {
			loc = roots[a] + "/" + rest
		}
		dir := path.Dir(loc)
		if _, seen := c.dirs[dir]; !seen {
			c.listHashes(dir)
		}
		s.listSkill(m[1], dir, chars)
	}
	if items == 0 {
		return
	}
	c.overhead = max(c.overhead, utf8.RuneCountInString(text)-itemChars)
	if described == 0 { // every description dropped: the budget may have left skills out, unnamed
		s.SkillsUncertain = true
	}
	if s.SkillsAt == NaT {
		s.SkillsAt = ts
	}
	s.Skills = len(s.Listed)
}

// listSkill lists a skill's folder, and the skill when no earlier one has its name.
func (s *Setup) listSkill(name, dir string, chars int) {
	s.cx.dirs[dir] = name
	if !s.cx.names[name] {
		s.cx.names[name] = true
		s.Listed = append(s.Listed, SkillLine{Name: name, Chars: chars, Source: cxSource(dir), Dir: dir})
		s.ListLen += chars
	}
}

// listHashes keeps the hash keys a listed folder answers to (SkillKeys with this computer's home).
func (c *codexSkills) listHashes(dir string) {
	home, _ := os.UserHomeDir()
	for _, k := range SkillKeys(dir, home) {
		if strings.HasPrefix(k, "#") {
			c.listedHash[k] = true
		}
	}
}

// cxSource is a listed skill's group: the plugin it came with (".../plugins/cache/<marketplace>/<plugin>/..."),
// else "" (a skill of its own).
func cxSource(dir string) string {
	parts := strings.Split(dir, "/")
	for i := 0; i+3 < len(parts); i++ {
		if parts[i] == "plugins" && parts[i+1] == "cache" {
			return parts[i+3]
		}
	}
	return ""
}

// codexHostSkills reads world_state host_skills: a full state or a JSON merge patch on the last one. In the delta
// form an entry shown is a listed skill: its list text is in a developer message, but not always (a session can
// hold entries only, or show a skill no list text names), so the entries count too (named at the end of the file).
func (s *Setup) codexHostSkills(p py.Value, ts int64) {
	st := p.Get("state")
	if st.K != py.Obj {
		return
	}
	c := s.cxState()
	h := st.Get("host_skills")
	if p.Get("full").B || st.Has("host_skills") && h.K != py.Obj { // null: removed
		c.body, c.hidden, c.entries = "", false, nil
	}
	if h.K != py.Obj {
		return
	}
	if h.Has("entries") {
		c.patchEntries(h.Get("entries"))
	}
	if h.Has("body") {
		c.body = h.Get("body").S
	}
	if h.Has("includeInstructions") {
		v := h.Get("includeInstructions")
		c.hidden = v.K == py.Bool && !v.Truthy() // null: back to the default (shown)
	}
	if c.hidden {
		s.SkillsUncertain, c.hiddenEver = true, true
		return
	}
	if c.body != "" && h.Has("body") {
		s.codexSkillList(c.body, ts)
	}
	for pth, on := range c.entries {
		if on {
			if d := path.Dir(pth); !c.shown[d] {
				c.shown[d] = true
				c.listHashes(d) // a skill shown only here is listed too: its hashes join and pass the bound as well
			}
			if c.shownAt == 0 {
				c.shownAt = ts
			}
		}
	}
}

// patchEntries applies a merge patch of the delta form's entries (null: none any more).
func (c *codexSkills) patchEntries(patch py.Value) {
	if patch.K != py.Obj {
		c.entries = nil
		return
	}
	if c.entries == nil {
		c.entries = map[string]bool{}
	}
	for _, k := range patch.O.Keys {
		j, err := py.Loads(k) // ["host", <authority>, ".../SKILL.md"]
		if err != nil || len(j.A) == 0 {
			continue
		}
		pth := slash(py.PyStr(j.A[len(j.A)-1]))
		switch v := patch.Get(k); {
		case v.K != py.Obj: // null: removed
			delete(c.entries, pth)
		case v.Has("shown"):
			c.entries[pth] = v.Get("shown").Truthy()
		case !c.entries[pth]: // a patch without "shown" keeps the last value; a new entry without it is not shown
			c.entries[pth] = false
		}
	}
}

// codexPick counts the skill a user message's <skill> block names, and its folder when the block gives the path.
func (s *Setup) codexPick(text string) {
	for _, m := range cxPickRE.FindAllStringSubmatch(text, -1) {
		s.countUse(m[1])
		s.mentions(m[2])
	}
}

// codexResolve ends a file: entries shown that no list text named are listed under their folder's name; the
// list's characters include its headings and how-to once.
func (s *Setup) codexResolve() {
	c := s.cx
	if c == nil {
		return
	}
	extra := slices.DeleteFunc(slices.Sorted(maps.Keys(c.shown)), func(d string) bool { return c.dirs[d] != "" })
	for _, d := range extra {
		if name := path.Base(d); !c.names[name] {
			s.listSkill(name, d, 0)
		}
	}
	if len(extra) > 0 && !c.hiddenEver {
		if s.SkillsAt == NaT {
			s.SkillsAt = c.shownAt
		}
		s.Skills = len(s.Listed)
	}
	if len(s.Listed) > 0 {
		s.ListLen += c.overhead
	}
}

// SkillKeys are the keys a listed skill's folder answers to in SkillMentions: its tail, its name as the folder of a
// SKILL.md, and the hash of its whole path (also written from home, "~/…", or from $CODEX_HOME when it lies there).
func SkillKeys(dir, home string) []string {
	if dir == "" {
		return nil
	}
	d := strings.TrimRight(normArg(dir), "/")
	base := path.Base(d)
	keys := []string{path.Base(path.Dir(d)) + "/" + base, "*/" + base, folderHash(d)}
	if home != "" {
		h := strings.TrimRight(normArg(home), "/")
		if rest, ok := strings.CutPrefix(d, h+"/"); ok {
			keys = append(keys, folderHash("~/"+rest))
			if r2, ok := strings.CutPrefix(rest, ".codex/"); ok {
				keys = append(keys, folderHash("$codex_home/"+r2))
			}
		}
	}
	return keys
}
