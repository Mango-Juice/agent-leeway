package logs

import (
	"slices"
	"strconv"
	"strings"
	"testing"
)

const skillRoot = "/srv/u/.agents/skills"

func skillList(items ...string) string {
	return "<skills_instructions>\n## Skills\n### Skill roots\n- `r0` = `" + skillRoot + "`\n- `r1` = `/srv/u/.codex/plugins/cache/mkt/atlas/1.2/skills`\n- `r2` = `/srv/u/dev/scripts/skills`\n### Available skills\n" +
		strings.Join(items, "\n") + "\n### How to use skills\n- Read the SKILL.md.\n</skills_instructions>"
}

// lists is a developer message listing skills by name, each with a description, in the first root.
func lists(names ...string) string {
	for i, n := range names {
		names[i] = "- " + n + ": What it does (file: r0/" + n + "/SKILL.md)"
	}
	return codexMsg("developer", skillList(names...))
}

// hostSkills is a world_state record with its host_skills: a full state, or a patch on the last one.
func hostSkills(full bool, state string) string {
	return codexRec("world_state", `{"full":`+strconv.FormatBool(full)+`,"state":{"host_skills":`+state+`}}`)
}

// skillEntry is one of the delta form's entries.
func skillEntry(dir, value string) string {
	return js(`["host","host","`+dir+`/SKILL.md"]`) + ":" + value
}

func listedNames(s *Setup) string {
	var out []string
	for _, l := range s.Listed {
		out = append(out, l.Name)
	}
	slices.Sort(out)
	return strings.Join(out, ",")
}

// mentioned are the listed skills whose folder a tool call named (and the picked ones), sorted.
func mentioned(s *Setup) string {
	var out []string
	for _, l := range s.Listed {
		if s.SkillUses[l.Name] > 0 || slices.ContainsFunc(SkillKeys(l.Dir, ""), func(k string) bool { return s.SkillMentions[k] > 0 }) {
			out = append(out, l.Name)
		}
	}
	slices.Sort(out)
	return strings.Join(out, ",")
}

func TestCodexAgentsFile(t *testing.T) {
	text := strings.Repeat("r", 32772) // what Codex logged with three 15 KiB AGENTS.md files: cut at 32 KiB, joined by blank lines
	f := parse(t, ParseCodex, logOf(t, codexName+".zst", "timestamp", codexMeta(codexID, ""),
		codexRec("world_state", `{"full":true,"state":{"agents_md":{"directory":"/w","text":"`+text+`"}}}`)))
	if s := f.Setup; s == nil || s.AgentsBytes != 32772 || s.AgentsEndsNL {
		t.Errorf("%+v", s)
	}
	// a body of another shape, no world_state at all: nothing, and no error
	for _, r := range []string{hostSkills(true, `{"body":"x","includeInstructions":true}`), codexModel("gpt-6.2-astra")} {
		if s := codexOf(t, r).Setup; s != nil {
			t.Errorf("%s: %+v", r, s)
		}
	}
}

// The list is the union of the developer message's and world_state's (patched), root aliases expanded, a plugin's
// skills grouped by plugin; uses come from a pick and from commands that name a skill's folder. A search or an edit that
// names it counts too: only "used" may be wrong, never "unused".
func TestCodexSkillListAndUse(t *testing.T) {
	forms := "- pdf-forms: Fill forms (file: r0/pdf-forms/SKILL.md)"
	s := codexOf(t,
		codexMsg("developer", skillList(forms, "- atlas:maps: Draw maps (file: r1/maps/SKILL.md)", "- gif-maker: Make GIFs (file: r0/gif-maker/SKILL.md)", "- notes: Keep notes (file: r0/notes/SKILL.md)")),
		hostSkills(true, `{"includeInstructions":true,"body":`+js(skillList(forms))+`}`),
		hostSkills(false, `{"body":`+js(skillList(forms, "- late-one: New (file: r0/late-one/SKILL.md)"))+`}`),
		codexMsg("user", "<skill>\n<name>pdf-forms</name>\n<path>"+skillRoot+"/pdf-forms/SKILL.md</path>\nbody</skill>"),
		codexRan("cat '/srv/u/.codex/plugins/cache/mkt/atlas/1.2/skills/maps/SKILL.md' && ls "+skillRoot, "/w"),
		codexRan("rg -n deploy "+skillRoot+"/gif-maker/SKILL.md; sed -i 's/a/b/' "+skillRoot+"/notes/SKILL.md", "/w")).Setup
	if s == nil || s.SkillsAt == NaT || s.SkillsUncertain || listedNames(s) != "atlas:maps,gif-maker,late-one,notes,pdf-forms" || s.Listed[1].Source != "atlas" || s.Listed[0].Source != "" {
		t.Fatalf("list: %+v", s)
	}
	if s.SkillUses["pdf-forms"] != 1 || mentioned(s) != "atlas:maps,gif-maker,notes,pdf-forms" {
		t.Errorf("uses: picked %v, mentioned %v", s.SkillUses, mentioned(s))
	}
	// a list hidden by config stays hidden in the patches after it, until the setting is removed (null)
	hidden, late := hostSkills(true, `{"includeInstructions":false,"body":""}`), hostSkills(false, `{"body":`+js(skillList(forms))+`}`)
	if a, b := codexOf(t, hidden, late).Setup, codexOf(t, hidden, hostSkills(false, `null`), late).Setup; listedNames(a) != "" || listedNames(b) != "pdf-forms" {
		t.Errorf("hidden list %q, after the setting was removed %q", listedNames(a), listedNames(b))
	}
	// uncertain lists: hidden by config, every description dropped, or the "omitted" body
	for _, r := range []string{hostSkills(true, `{"includeInstructions":false,"body":""}`), codexMsg("developer", skillList("- pdf-forms: (file: r0/pdf-forms/SKILL.md)")),
		hostSkills(true, `{"body":"Host skills are available but omitted because the skills context budget was exceeded."}`)} {
		if s := codexOf(t, r).Setup; s == nil || !s.SkillsUncertain {
			t.Errorf("not flagged: %s: %+v", r, s)
		}
	}
}

// What a command does with a skill's folder does not matter, nor how its path is written. SKILL.md and scripts/ count
// only as whole path parts: a folder whose name holds "scripts" is still the skill's folder.
func TestCodexCommandsNameSkills(t *testing.T) {
	list := codexMsg("developer", skillList("- notes: Keep notes (file: r0/notes/SKILL.md)", "- transcripts: Clean them (file: r0/transcripts/SKILL.md)", "- ship: Ship (file: r2/ship/SKILL.md)"))
	for _, c := range []struct{ command, cwd, want string }{
		{"cd " + skillRoot + "/notes && cat SKILL.md", "/w", "notes"},
		{"cat ~/.agents/skills/notes/SKILL.md", "/w", "notes"},
		{`bash "$HOME/.agents/skills/notes/scripts/run.sh" 2>&1 | tail -5`, "/w", "notes"},
		{"cd /srv/u && python3 .agents/skills/notes/scripts/run.py", "/w", "notes"},
		{"python3 .agents/skills/notes/scripts/run.py", "/srv/u", "notes"},
		{"cat " + skillRoot + "/notes/SKILL.md 2>/dev/null", "/w", "notes"},
		{"echo '# done' >> " + skillRoot + "/notes/SKILL.md", "/w", "notes"},
		{`type C:\Users\u\.agents\skills\notes\SKILL.md`, "/w", "notes"},
		{"cat " + skillRoot + "/transcripts/README.md", "/w", "transcripts"},
		{"sed -n 1,40p '" + skillRoot + "/transcripts/SKILL.md'", "/w", "transcripts"},
		{"python3 /srv/u/dev/scripts/skills/ship/scripts/run.py", "/w", "ship"},
		{"cat /srv/u/dev/scripts/skills/ship/SKILL.md", "/w", "ship"},
		{"cat " + skillRoot + "/{notes,other}/SKILL.md", "/w", "notes"},
		{"python3 notes/run.py", skillRoot, "notes"},
		{"python3 notes/run.py", "file://" + skillRoot, "notes"},
		{"python3 ../notes/run.py", skillRoot + "/ship", "notes"},
		{"git -C " + skillRoot + " diff notes/run.py", "/w", "notes"},
		{"open file://" + skillRoot + "/n%6Ftes/SKILL.md", "/w", "notes"},
		{"ls " + skillRoot, "/w", ""},
	} {
		if got := mentioned(codexOf(t, list, codexRan(c.command, c.cwd)).Setup); got != c.want {
			t.Errorf("%q in %s: used %q, want %q", c.command, c.cwd, got, c.want)
		}
	}
	windows := codexMsg("developer", "<skills_instructions>\n### Skill roots\n- `r0` = `C:\\Users\\u\\.agents\\skills`\n### Available skills\n- notes: Keep notes (file: r0/notes/SKILL.md)\n</skills_instructions>")
	if s := codexOf(t, windows, codexRan(`Get-Content C:\Users\u\.agents\skills\notes\SKILL.md`, `C:\work`)).Setup; mentioned(s) != "notes" || s.Listed[0].Dir != "c:/Users/u/.agents/skills/notes" {
		t.Errorf("windows: %+v", s)
	}
	// a code-mode call without item_completed records is read for its commands; a call's output is no use
	for _, input := range []string{`{cmd:"cat ` + skillRoot + `/notes/SKILL.md\nls","max_output_tokens":4000}`, `{cmd:"python3 notes/run.py", workdir:"` + skillRoot + `"}`} {
		code := codexRec("response_item", `{"type":"custom_tool_call","name":"exec","call_id":"e1","input":`+js("text(await tools.exec_command("+input+"));")+`}`)
		if s := codexOf(t, list, code).Setup; mentioned(s) != "notes" {
			t.Errorf("code mode, %s: %+v", input, s)
		}
	}
	if s := codexOf(t, codexOutputOf("c", js("see "+skillRoot+"/foo/SKILL.md and skills/bar/scripts/run.py"))).Setup; s != nil {
		t.Errorf("output counted: %v", s.SkillMentions)
	}
}

// A sub-agent thread's own use counts, its inherited list does not (the session is counted once, from the parent).
func TestCodexSubAgentSkillUse(t *testing.T) {
	meta := at(0, codexRec("session_meta", `{"id":"`+codexID+`","source":{"subagent":"x"},"parent_thread_id":"p","subagent_history_start_ordinal":2}`))
	list, run := at(1, lists("cloud-kit")), at(3, codexRan("cat ~/.agents/skills/cloud-kit/SKILL.md", "/w"))
	for _, records := range [][]string{{meta, list, run}, {meta, run}} {
		s := parse(t, ParseCodex, logOf(t, codexName, "timestamp", records...)).Setup
		if s == nil || s.SkillMentions["skills/cloud-kit"] == 0 || len(s.Listed) != 0 || s.SkillsAt != NaT {
			t.Errorf("%d records: %+v", len(records), s)
		}
	}
}

// Codex's delta form: an entry shown names a listed skill even when no list text names it (its folder's name then);
// a folder a list text names keeps that name; an entry never shown (left out for the budget) is not listed; one shown
// and later removed was listed at some point, like a skill in an earlier list text.
func TestCodexDeltaEntries(t *testing.T) {
	entries := func(e ...string) string { return `{"entries":{` + strings.Join(e, ",") + `}}` }
	s := codexOf(t,
		hostSkills(true, entries(skillEntry(skillRoot+"/notes", `{"shown":true}`), skillEntry(skillRoot+"/gif", `{"shown":true}`),
			skillEntry(skillRoot+"/hidden", `{"shown":false}`), skillEntry(skillRoot+"/removed", `{"shown":true}`), skillEntry(skillRoot+"/quiet", `{}`))),
		hostSkills(false, entries(skillEntry(skillRoot+"/removed", `null`), skillEntry(skillRoot+"/gif", `{"grant":"x"}`))), // no "shown": still shown
		codexMsg("developer", skillList("- gif-maker: Make GIFs (file: r0/gif/SKILL.md)")),
		codexRan("cat "+skillRoot+"/notes/SKILL.md", "/w")).Setup
	if s.SkillsAt == NaT || listedNames(s) != "gif-maker,notes,removed" || mentioned(s) != "notes" {
		t.Errorf("listed %v, mentioned %v", listedNames(s), mentioned(s))
	}
}

// A file's own listed folders keep their hash keys after the bound is full: a custom-root skill named late in a
// long session still matches, by its whole path or by a relative one, listed in a text or by a delta entry alone.
func TestListedFolderHashPastTheBound(t *testing.T) {
	var fill []string
	for i := range cxMaxHashes/3 + 100 {
		fill = append(fill, codexRan("ls /x/a"+strconv.Itoa(i)+"/b/c", "/x"))
	}
	text := codexMsg("developer", "<skills_instructions>\n### Available skills\n- kit: Team kit (file: /opt/team-kit/kit/SKILL.md)\n</skills_instructions>")
	delta := hostSkills(true, `{"entries":{`+skillEntry("/opt/team-kit/kit", `{"shown":true}`)+`}}`)
	for list, command := range map[string]string{text: "python /opt/team-kit/kit/tool.py", delta: "cd /opt/team-kit && python kit/tool.py"} {
		s := codexOf(t, append(append([]string{list}, fill...), codexRan(command, "/x"))...).Setup
		if s.SkillMentions[folderHash("/opt/team-kit/kit")] == 0 {
			t.Errorf("%s: dropped past the bound (%d hashes)", command, len(s.SkillMentions))
		}
	}
}
