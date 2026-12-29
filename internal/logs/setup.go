package logs

import (
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// Setup is what one main-thread log file says about the setup sent with every request: counts,
// lengths, skill names and instruction-file paths, never their text. The record types read here are not
// documented by either vendor; a record that is missing or shaped differently leaves its part unknown (At = NaT),
// so the report shows nothing for it rather than a wrong "within".
type Setup struct {
	// Claude Code: the newest initial skill listing (attachment skill_listing, isInitial true)
	SkillsAt int64
	Skills   int         // skills in the listing
	Bare     []string    // names listed without a description
	Listed   []SkillLine // every listed skill, in the listing's order, with the characters it takes there
	ListLen  int         // the listing's characters (runes)
	// Claude Code: the instruction files as last loaded (attachment instructions; later ones replace a file by path)
	InstrAt int64
	Instr   []InstrFile
	// Codex: the AGENTS.md text in effect (world_state agents_md.text), in bytes, and whether it ends with a newline
	// (Codex cuts the text at its limit, usually mid-line). The Codex skill list is not read: a skill left out for the
	// budget cannot be told from one the user turned off.
	AgentsAt     int64
	AgentsBytes  int
	AgentsEndsNL bool
	// Skill uses per skill name, as the user or agent named it (Claude Code: Skill tool calls and skills started by
	// typing /name; Codex: the <skill><name> block a pick adds)
	SkillUses map[string]int
	// Codex: the skill folders tool calls named (keys as SkillKeys gives them), matched to any session's list
	SkillMentions map[string]int
	// Codex: the list cannot be taken as all that was listed (hidden by config, every description dropped, or the
	// "omitted" body); the session's list is not counted
	SkillsUncertain bool
	hashes          int // folder hashes kept in SkillMentions (bounded)
	joined          int // of those, hashes of a relative path joined to the folder its call runs in (bounded apart)

	cx *codexSkills // Codex: the list being read (not kept)
}

// SkillLine is one skill of the listing: its name and the characters of its entry (its line, with any lines of
// description that follow, and the newline).
type SkillLine struct {
	Name   string
	Chars  int
	Source string // the skills' group: a plugin's name, or "" for a skill of its own
	Dir    string // Codex: the skill's folder (its SKILL.md's), to match uses by path
}

// InstrFile is one CLAUDE.md file as loaded: its path, the loader's type (User, Project, Local, ...) and lines.
type InstrFile struct {
	Path, Type string
	Lines      int
}

func newSetup() *Setup { return &Setup{SkillsAt: NaT, InstrAt: NaT, AgentsAt: NaT} }

func (s *Setup) empty() bool {
	return s.SkillsAt == NaT && s.InstrAt == NaT && s.AgentsAt == NaT && len(s.SkillUses) == 0 && len(s.SkillMentions) == 0 && !s.SkillsUncertain
}

// setSetup keeps what a file said about the setup. A sub-agent's listing and files are its parent's (no session is
// counted twice): only its skill use counts.
func (f *File) setSetup(su *Setup, sub bool) {
	su.cx = nil
	if sub {
		uses, mentions := su.SkillUses, su.SkillMentions
		su = newSetup()
		su.SkillUses, su.SkillMentions = uses, mentions
	}
	if !su.empty() {
		f.Setup = su
	}
}

// baseName is the last part of a path, whichever system it comes from (either separator).
func baseName(path string) string { return path[strings.LastIndexAny(path, `/\`)+1:] }

// countLines counts lines as an editor shows them: a final line without a newline counts.
func countLines(s string) int {
	n := strings.Count(s, "\n")
	if s != "" && !strings.HasSuffix(s, "\n") {
		n++
	}
	return n
}

// claudeAttachment reads the skill listing or the instruction files of one attachment record.
func (s *Setup) claudeAttachment(a py.Value, ts int64) {
	switch a.Get("type").S {
	case "skill_listing":
		if a.Get("isInitial").B { // a later listing names only the skills added since
			s.claudeListing(a.Get("content").S, a.Get("names").A, ts)
		}
	case "instructions":
		for _, f := range a.Get("files").A {
			p, c := f.Get("path"), f.Get("content")
			if p.K != py.Str || c.K != py.Str {
				continue
			}
			s.InstrAt = ts
			if n := baseName(p.S); n != "CLAUDE.md" && n != "CLAUDE.local.md" { // what "under 200 lines per CLAUDE.md file" is about
				continue
			}
			x := InstrFile{Path: p.S, Type: py.PyStr(f.Get("type")), Lines: countLines(c.S)}
			if i := slices.IndexFunc(s.Instr, func(f InstrFile) bool { return f.Path == p.S }); i >= 0 {
				s.Instr[i] = x
			} else {
				s.Instr = append(s.Instr, x)
			}
		}
	}
}

// claudeListing reads the listing sent at the start: a line "- name" or "- name: description" per skill, with any lines
// of description that follow.
func (s *Setup) claudeListing(content string, names []py.Value, ts int64) {
	bare, described := map[string]bool{}, map[string]bool{}
	set := map[string]bool{}
	for _, n := range names {
		if n.S == "" {
			return
		}
		set[n.S] = true
	}
	chars := map[string]int{}
	cur := "" // the skill whose entry the line belongs to ("" before the first)
	for line := range strings.Lines(content) {
		if rest, ok := strings.CutPrefix(strings.TrimRight(line, "\r\n"), "- "); ok {
			if set[rest] {
				bare[rest], cur = true, rest
			} else {
				// a name may hold a colon itself: match the longest listed name
				for i := len(rest) - 2; i > 0; i-- {
					if rest[i] == ':' && rest[i+1] == ' ' && set[rest[:i]] {
						described[rest[:i]], cur = true, rest[:i]
						break
					}
				}
			}
		}
		if cur != "" {
			chars[cur] += utf8.RuneCountInString(line)
		}
	}
	if len(set) == 0 || len(bare)+len(described) < len(set) {
		return // a name with no line of its own: the listing is shaped differently than expected
	}
	s.SkillsAt, s.Skills, s.Bare, s.Listed = ts, len(set), nil, nil
	s.ListLen = utf8.RuneCountInString(content)
	for _, n := range names {
		if bare[n.S] && !described[n.S] {
			s.Bare = append(s.Bare, n.S)
		}
		if set[n.S] { // once, when named twice
			delete(set, n.S)
			src := ""
			if i := strings.Index(n.S, ":"); i > 0 { // a plugin's skill: "plugin:skill"
				src = n.S[:i]
			}
			s.Listed = append(s.Listed, SkillLine{Name: n.S, Chars: chars[n.S], Source: src})
		}
	}
}

// codexWorldState reads the AGENTS.md size of one world_state payload (a full snapshot or a change).
func (s *Setup) codexWorldState(p py.Value, ts int64) {
	if t := p.Get("state").Get("agents_md").Get("text"); t.K == py.Str {
		s.AgentsAt, s.AgentsBytes, s.AgentsEndsNL = ts, len(t.S), strings.HasSuffix(t.S, "\n")
	} else if p.Get("full").B && p.Get("state").K == py.Obj {
		s.AgentsAt = NaT
	}
}

// skillUse counts a Skill tool call by the skill's name.
func (s *Setup) skillUse(inp py.Value) {
	if n := inp.Get("skill").Or(inp.Get("command")); n.K == py.Str {
		s.countUse(n.S)
	}
}

// typedUse counts a command typed as a message by its name: the message starts with "<command-name>/name" or, for
// a skill, "<command-message>name</command-message>" followed by it. Built-in commands (/model, /compact) are
// counted too; they never match a listed skill, so they never count as one.
func (s *Setup) typedUse(text string) {
	text = py.LStrip(text)
	if !strings.HasPrefix(text, "<command-name>") && !strings.HasPrefix(text, "<command-message>") {
		return
	}
	_, rest, _ := strings.Cut(text, "<command-name>")
	if name, _, ok := strings.Cut(rest, "</command-name>"); ok {
		s.countUse(name)
	}
}

func (s *Setup) countUse(name string) {
	f := strings.Fields(strings.TrimPrefix(strings.TrimSpace(name), "/")) // "name args": the name
	if len(f) == 0 {
		return
	}
	name = strings.TrimPrefix(f[0], "/")
	if !plainName(name, "._-+@:", 200) { // a skill's name ("plugin:skill" may be long), never command text
		return
	}
	if s.SkillUses == nil {
		s.SkillUses = map[string]int{}
	}
	s.SkillUses[name]++
}

// RelPath shows an instruction file's path relative to the project folder, or under "~" for the user's own file;
// otherwise its last two parts.
func RelPath(path, cwd, home string) string {
	p := filepath.ToSlash(path)
	for _, base := range []string{cwd, home} {
		if base == "" {
			continue
		}
		b := strings.TrimRight(filepath.ToSlash(base), "/") + "/"
		if rest, ok := strings.CutPrefix(p, b); ok {
			if base == home {
				return "~/" + rest
			}
			return rest
		}
	}
	parts := strings.Split(p, "/")
	return strings.Join(parts[max(len(parts)-2, 0):], "/")
}
