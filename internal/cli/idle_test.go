package cli

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/logs"
)

// atHome puts a home folder where {home} stands in a made-up path or command.
var atHome = strings.NewReplacer("{home}", "/home/u") // privacy-ok: made-up path

// codexUnused runs the report's rows over more than 20 Codex sessions, the i-th (0 is the newest) with the skill list
// listOf(i), and one rollout holding these records; it returns the skills called unused, sorted.
func codexUnused(t *testing.T, listOf func(i int) []logs.SkillLine, recs ...string) string {
	t.Helper()
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	body := ""
	for _, r := range append([]string{`"type":"session_meta","payload":{"id":"thread-use","cwd":"{home}/p","source":"cli"}`}, recs...) {
		body += `{"timestamp":"2026-11-20T11:00:00Z",` + atHome.Replace(r) + "}\n"
	}
	p := filepath.Join(t.TempDir(), "rollout-2026-11-20T11-00-00-thread-use.jsonl")
	writeFile(t, p, body)
	used, err := logs.ParseCodex(p)
	if err != nil {
		t.Fatal(err)
	}
	files := []*logs.File{used}
	for i := range 22 {
		at := now.Add(-time.Duration(i+2) * time.Hour).UnixNano()
		files = append(files, setupFile("codex", "x"+string(rune('a'+i)), "user", at, at, true, logs.Setup{SkillsAt: at, Skills: len(listOf(i)), Listed: listOf(i), ListLen: 500}))
	}
	return unusedSkills(t, files, now)["codex"]
}

// The records of a rollout, without their time: a command as Codex records it once it ended, a tool call, a code-mode
// script, a message to the model.
func execIn(cmd, cwd string) string {
	return `"type":"event_msg","payload":{"type":"item_completed","item":{"type":"CommandExecution","id":"c","command":["/bin/zsh","-lc",` + quoted(cmd) + `],"cwd":"` + cwd + `","exit_code":0}}`
}

func ran(cmd string) string { return execIn(cmd, "{home}/p") }

func call(name, args string) string {
	return `"type":"response_item","payload":{"type":"function_call","name":"` + name + `","arguments":` + quoted(args) + `,"call_id":"f"}`
}

func script(name, input string) string {
	return `"type":"response_item","payload":{"type":"custom_tool_call","name":"` + name + `","call_id":"e","input":` + quoted(input) + `}`
}

func told(text string) string {
	return `"type":"response_item","payload":{"type":"message","role":"developer","content":[{"type":"input_text","text":` + quoted(text) + `}]}`
}

// A Codex skill counts as used when any tool call's input names its folder, however the command is written (every way
// seen written is here); the list text itself never counts, and a search of the skills root without a skill folder
// names none.
func TestCodexUseByMention(t *testing.T) {
	type use struct {
		name, used string // the skills used, comma-separated
		rec        string
	}
	for _, g := range []struct {
		name, home string
		list       []logs.SkillLine
		uses       []use
	}{
		{"own skills, a system one, a plugin's", "", skillLines("foo", "{home}/.agents/skills/foo", "bar", "{home}/.agents/skills/bar", "transcripts", "{home}/.agents/skills/transcripts",
			"sys", "{home}/.codex/skills/.system/sys", "atlas:maps", "{home}/.codex/plugins/cache/mkt/atlas/1.3/skills/maps"), []use{
			{"bash -lc", "foo", ran(`bash -lc 'cat ~/.agents/skills/foo/SKILL.md'`)},
			{"a command as one string", "foo", `"type":"event_msg","payload":{"type":"item_completed","item":{"type":"CommandExecution","id":"c","command":"cat $HOME/.agents/skills/foo/SKILL.md","cwd":"/","exit_code":0}}`},
			{"subshell cd", "foo", ran("(cd ~/.agents/skills/foo && cat SKILL.md)")},
			{"cd then script", "foo", ran("cd ~/.agents/skills/foo && python3 scripts/run.py")},
			{"python -c", "foo", ran(`python3 -c "print(open('{home}/.agents/skills/foo/SKILL.md').read())"`)},
			{"pushd", "foo", ran("pushd ~/.agents/skills/foo; cat SKILL.md; popd")},
			{"env -C", "foo", ran("env -C ~/.agents/skills/foo cat SKILL.md")},
			{"pipe", "foo", ran("cat ~/.agents/skills/foo/SKILL.md | head -5")},
			{"redirect", "foo", ran("bash ~/.agents/skills/foo/scripts/run.sh 2>&1 > out.txt")},
			{"cd root then folder", "foo", ran("cd ~/.agents/skills && cat foo/SKILL.md")},
			{"folder named transcripts", "transcripts", ran("cat {home}/.agents/skills/transcripts/SKILL.md")},
			{"$CODEX_HOME", "sys", ran("cat $CODEX_HOME/skills/.system/sys/SKILL.md")},
			{"quoted $CODEX_HOME", "sys", ran(`cat "$CODEX_HOME/skills/.system/sys/SKILL.md"`)},
			{"${CODEX_HOME}", "sys", ran("cat ${CODEX_HOME}/skills/.system/sys/SKILL.md")},
			{"${HOME}", "foo", ran("cat ${HOME}/.agents/skills/foo/SKILL.md")},
			{"%USERPROFILE%", "foo", ran(`type %USERPROFILE%\.agents\skills\foo\SKILL.md`)},
			{"$env:USERPROFILE", "foo", ran(`Get-Content $env:USERPROFILE\.agents\skills\foo\SKILL.md`)},
			{"$env:CODEX_HOME", "sys", ran(`Get-Content $env:CODEX_HOME\skills\.system\sys\SKILL.md`)},
			{"Windows case", "foo", ran(`Get-Content C:\Users\U\.Agents\Skills\FOO\SKILL.md`)},
			{"another plugin version and marketplace", "atlas:maps", ran("cat {home}/.codex/plugins/cache/other/atlas/1.2/skills/maps/SKILL.md")},
			{"code-mode exec", "foo", script("exec", `text(await tools.exec_command({cmd:"cat ~/.agents/skills/foo/SKILL.md"}));`)},
			{"any tool's arguments", "foo", call("read_file", `{"path":"{home}/.agents/skills/foo/SKILL.md"}`)},
			{"an edit names the folder", "foo", ran("sed -i 's/a/b/' ~/.agents/skills/foo/SKILL.md")},
			{"a search of the root names none", "", ran("rg -n deploy ~/.agents/skills")},
			{"no root at all", "", ran("ls skills/")},
			{"the list text is not a use", "", told("<skills_instructions>\n### Skill roots\n- `r0` = `{home}/.agents/skills`\n### Available skills\n- foo: Foo (file: r0/foo/SKILL.md)\n- bar: Bar (file: {home}/.agents/skills/bar/SKILL.md)\n</skills_instructions>")},
			{"nor in the world state", "", `"type":"world_state","payload":{"full":true,"state":{"host_skills":{"body":"### Available skills\n- foo: Foo (file: {home}/.agents/skills/foo/SKILL.md)"}}}`},
			// normalized once: JSON escapes, URL escapes, backslashes, doubled slashes, "./" parts
			{"escaped Windows path in arguments", "foo", call("shell_command", `{"command":"Get-Content C:\\Users\\U\\.agents\\skills\\foo\\SKILL.md"}`)},
			{"Windows workdir", "foo", call("shell_command", `{"command":"Get-Content SKILL.md","workdir":"C:\\Users\\U\\.agents\\skills\\foo"}`)},
			{`\u002f escapes`, "foo", call("read_file", `{"path":"\\u002fhome\\u002fu\\u002f.agents\\u002fskills\\u002ffoo\\u002fSKILL.md"}`)},
			{"URL-encoded", "foo", call("open_url", `{"url":"file://{home}/.agents/skills%2Ffoo%2FSKILL.md"}`)},
			{"doubled slashes", "foo", ran("cat {home}/.agents/skills//foo//SKILL.md")},
			{"workdir JSON", "foo", call("exec_command", `{"cmd":"cat SKILL.md","workdir":"{home}/.agents/skills/foo"}`)},
			{"./ parts", "foo", ran("cat ~/.agents/skills/./foo/SKILL.md")},
			{"a quoted command with cd", "foo", call("exec_command", `{"cmd":"bash -lc \"cd ~/.codex/skills/foo && ./scripts/run.sh\""}`)},
			{"single quotes inside double", "foo", call("exec_command", `{"cmd":"bash -lc \"cat 'x' && ls ~/.agents/skills/foo\""}`)},
			{"a colon after the folder", "foo", ran("echo see ~/.agents/skills/foo: done")},
			{"a period after the folder", "foo", ran("Read ~/.agents/skills/foo.")},
			{"a raw patch with Windows paths", "transcripts", script("apply_patch", "*** Begin Patch\n*** Update File: C:\\Users\\u\\.agents\\skills\\transcripts\\todo.md\n@@\n-a\n+b\n*** End Patch")},
			{"a brace list", "foo", ran("cat ~/.agents/skills/{foo,zzz}/SKILL.md")},
			{"an escaped space", "foo", ran(`cat ~/.agents/skills/foo/SKILL.md\ extra`)},
		}},
		{"non-ASCII and spaced folder names, a custom root", "", skillLines("memo", "{home}/.agents/skills/메모", "notes", "{home}/.agents/skills/my notes", "kit", "/opt/team-kit/kit", "idle", "{home}/.agents/skills/idle"), []use{
			{"local shell", "memo", `"type":"response_item","payload":{"type":"local_shell_call","call_id":"l","action":{"type":"exec","command":["cat","{home}/.agents/skills/메모/SKILL.md"]}}`},
			{"MCP", "memo", `"type":"event_msg","payload":{"type":"item_completed","item":{"type":"McpToolCall","id":"m","server":"fs","tool":"read","arguments":{"path":"{home}/.agents/skills/메모/SKILL.md"}}}`},
			{"NFD, as macOS writes it", "memo", ran("cat {home}/.agents/skills/\u1106\u1166\u1106\u1169/SKILL.md")},
			{"a space", "notes", ran(`cat "{home}/.agents/skills/my notes/SKILL.md"`)},
			{"an escaped space", "notes", ran(`cat {home}/.agents/skills/my\ notes/SKILL.md`)},
			{"%20", "notes", ran("open file://{home}/.agents/skills/my%20notes/SKILL.md")},
			{"a custom root, references/", "kit", ran("cat /opt/team-kit/kit/references/guide.md")},
			{"a custom root, a tool script", "kit", ran("python3 /opt/team-kit/kit/tool.py")},
		}},
		{"a custom root under home", "{home}", skillLines("kit", "{home}/team/kit", "idle", "{home}/team/idle"), []use{
			{"named from home", "kit", ran("python ~/team/kit/tool.py")},
		}},
		// A relative path joins only a folder the call is said to run in: a cd, pushd or Set-Location target, an env,
		// make or git -C one, the call's workdir or cwd.
		{"relative paths", "{home}", skillLines("foo", "{home}/.codex/skills/foo", "foo-bar", "{home}/.codex/skills/foo-bar", "my-skill", "{home}/.codex/skills/My Skill", "odd", "{home}/.codex/skills/odd (v2) #1",
			"docs", "{home}/.codex/skills/docs", "review", "{home}/.codex/skills/review", "make-kit", "{home}/.codex/skills/make-kit", "win", "c:/Users/u/.codex/skills/win", "win-kit", "c:/Users/u/kit/win-kit", // privacy-ok: made-up paths
			"kit", "/opt/team-kit/kit", "my-kit", "/opt/team-kit/my kit", "idle", "{home}/.codex/skills/idle"), []use{
			{"workdir root", "foo", call("exec_command", `{"cmd":"cat foo/SKILL.md","workdir":"{home}/.codex/skills"}`)},
			{"quoted, with a space", "my-skill", call("exec_command", `{"cmd":"cat \"My Skill/SKILL.md\"","workdir":"{home}/.codex/skills"}`)},
			{"odd characters", "odd", call("exec_command", `{"cmd":"cat 'odd (v2) #1/notes.md'","workdir":"{home}/.codex/skills"}`)},
			{"file URL to a custom root", "kit", call("open", `{"url":"file:///opt/team-kit/kit/references/guide.md"}`)},
			{"file URL with other escapes", "my-kit", call("open", `{"url":"file:///opt/team-kit/my%20kit/r%C3%A9f.md"}`)},
			{"file URL with a bad escape", "my-kit", call("open", `{"url":"file:///opt/team-kit/my%20kit/%zz%4.md"}`)},
			{"file URL, encoded name", "foo", call("open", `{"url":"file://{home}/.codex/skills/%66oo/SKILL.md"}`)},
			{"Windows file URL", "win-kit", ran("open file:///C:/Users/u/kit/win-kit/x.md")},
			{"the root alone", "", ran("ls ~/.codex/skills")},
			{"another folder under the root", "", ran("cd ~/.codex/skills && cat other/README.md")},
			{"a longer name sharing a prefix", "foo-bar", ran("cd ~/.codex/skills && python foo-bar/run.py")},
			{"no root in the call", "", ran("python foo/run.py")},
			{"bare $CODEX_HOME root", "odd", ran(`cd $CODEX_HOME && cat 'skills/odd (v2) #1/SKILL.md'`)},
			{"bare ~ root", "odd", ran(`cd ~ && cat '.codex/skills/odd (v2) #1/notes.md'`)},
			{"trailing slash only", "foo", ran("cd ~/.codex/skills && ls foo/")},
			{"an install command", "", ran("cp -r ./foo ~/.codex/skills/")},
			{"copy out of a skill to a relative folder", "foo", ran("cp ~/.codex/skills/foo/t.md docs/")},
			{"search the root and a relative file", "", ran("rg x ~/.codex/skills review/notes.md")},
			{"leading .. from a skill folder", "foo,foo-bar", ran("cd ~/.codex/skills/foo-bar && python ../foo/run.py")},
			{"a folder named, not run in", "", call("exec_command", `{"cmd":"ls ~/.codex/skills foo/"}`)},
			{"cd root, a second absolute path", "foo", ran("cd ~/.codex/skills && python foo/run.py --out /tmp/o.json")},
			{"bash -lc", "foo", ran(`bash -lc "cd ~/.codex/skills && python foo/run.py --out /tmp/o.json"`)},
			{"workdir root, an absolute argument", "foo", call("exec_command", `{"cmd":"python foo/run.py --out /tmp/o.json","workdir":"{home}/.codex/skills"}`)},
			{"project workdir, cd root", "foo", call("exec_command", `{"cmd":"cd ~/.codex/skills && python foo/run.py","workdir":"{home}/p"}`)},
			{"parentheses", "foo", ran("(cd ~/.codex/skills && python foo/run.py --out /tmp/o.json)")},
			{"pushd", "foo", ran("pushd ~/.codex/skills && python foo/run.py --out /tmp/o.json; popd")},
			{"env -C", "foo", ran("env -C ~/.codex/skills python foo/run.py --out /tmp/o.json")},
			{"env --chdir=", "foo", ran("env --chdir={home}/.codex/skills python foo/run.py --out /tmp/o.json")},
			{"make -C", "make-kit", ran("make -C ~/.codex/skills -f make-kit/Makefile OUT=/tmp/o")},
			{"make --directory=", "make-kit", ran("make --directory={home}/.codex/skills -f make-kit/Makefile /tmp/x")},
			{"git -C", "foo", ran("git -C ~/.codex/skills log foo/ /tmp/x")},
			{"cd into the skill folder", "foo", ran("cd ~/.codex/skills/foo && python scripts/run.py --out /tmp/o.json")},
			{"cd chain", "foo", ran("cd /tmp && cd ~/.codex/skills && python foo/run.py")},
			{"quoted $HOME", "foo", ran(`cd "$HOME/.codex/skills" && python foo/run.py --out /tmp/o.json`)},
			{"cd $CODEX_HOME/skills", "foo", ran("cd $CODEX_HOME/skills && python foo/run.py /tmp/x")},
			{"cd --", "foo", ran("cd -- ~/.codex/skills && python foo/run.py --out /tmp/o.json")},
			{"semicolon", "foo", ran("cd ~/.codex/skills; python foo/run.py /tmp/x")},
			{"Set-Location", "win", call("shell_command", `{"command":"Set-Location C:\\Users\\u\\.codex\\skills; python win\\run.py C:\\tmp\\x"}`)},
			{"JSON cwd with a space", "foo", call("shell", `{"command":["python","foo/run.py","/tmp/x"],"cwd": "{home}/.codex/skills"}`)},
			{"code-mode cd", "foo", script("exec", `text(await tools.exec_command({cmd:"cd ~/.codex/skills && python foo/run.py --out /tmp/o.json"}));`)},
			{"code-mode workdir, double quotes", "foo", script("exec", `text(await tools.exec_command({cmd:"python foo/run.py --out /tmp/o.json", workdir:"~/.codex/skills"}));`)},
			{"code-mode workdir, single quotes", "foo", script("exec", `text(await tools.exec_command({cmd:'python foo/run.py --out /tmp/o.json', workdir:'{home}/.codex/skills'}));`)},
			{"code-mode workdir, odd folder", "odd", script("exec", `text(await tools.exec_command({cmd:"cat 'odd (v2) #1/notes.md' /tmp/x", workdir:"~/.codex/skills"}));`)},
			{"code-mode cwd key", "foo", script("exec", `text(await tools.exec_command({cmd:"python foo/run.py /tmp/x", cwd:'~/.codex/skills'}));`)},
			{"code-mode search of the root", "", script("exec", `text(await tools.exec_command({cmd:"rg x ~/.codex/skills review/notes.md docs/a.md"}));`)},
			{"code-mode copy into the root", "", script("exec", `text(await tools.exec_command({cmd:"cp -r ./review/ ~/.codex/skills/"}));`)},
			{"file URL cwd at the root", "foo", execIn("python foo/run.py", "file://{home}/.codex/skills")},
			{"file URL cwd, escaped", "foo", execIn("python foo/run.py", "file://{home}/.codex/skills%2F")},
			{"the shell is no root", "", execIn("ls review/notes.md", "file://{home}/p")},
			{"ls -C", "", ran("ls -C ~/.codex/skills review/y.md")},
			{"wc -c", "", ran("wc -c ~/.codex/skills/x review/y.md")},
			{"bash -c", "", ran(`bash -c "ls ~/.codex/skills review/y.md"`)},
		}},
	} {
		t.Run(g.name, func(t *testing.T) {
			if g.home != "" {
				t.Setenv("HOME", atHome.Replace(g.home))
				t.Setenv("USERPROFILE", atHome.Replace(g.home)) // Windows reads the home folder here
			}
			for _, c := range g.uses {
				var want []string
				for _, l := range g.list {
					if !slices.Contains(strings.Split(c.used, ","), l.Name) {
						want = append(want, l.Name)
					}
				}
				slices.Sort(want)
				if got := codexUnused(t, func(int) []logs.SkillLine { return g.list }, c.rec); got != strings.Join(want, ",") {
					t.Errorf("%s: unused %v, want %v", c.name, got, want)
				}
			}
		})
	}
	// a custom root two levels up counts through the session's own list
	deep := skillLines("deep", "/opt/team-kit/odd kit", "idle", "{home}/.codex/skills/idle")
	if got := codexUnused(t, func(int) []logs.SkillLine { return deep }, told("<skills_instructions>\n### Available skills\n- deep: Deep kit (file: /opt/team-kit/odd kit/SKILL.md)\n</skills_instructions>"),
		ran(`cd /opt && cat 'team-kit/odd kit/x.md'`)); got != "idle" {
		t.Errorf("root two levels up: unused %s", got)
	}
	// a plugin skill whose folder was renamed between versions: a use through the older folder counts
	renamed := func(i int) []logs.SkillLine {
		dir := "2.0/skills/maps-v2"
		if i > 5 {
			dir = "1.0/skills/setup"
		}
		return skillLines("atlas:maps", "{home}/.codex/plugins/cache/mkt/atlas/"+dir, "idle", "{home}/.agents/skills/idle")
	}
	if got := codexUnused(t, renamed, ran("cat ~/.codex/plugins/cache/mkt/atlas/1.0/skills/setup/SKILL.md")); got != "idle" {
		t.Errorf("renamed folder: unused %v, want idle", got)
	}
}
