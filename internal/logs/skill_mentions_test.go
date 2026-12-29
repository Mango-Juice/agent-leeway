package logs

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// normArg folds a tool call's input to one comparable form, in one place.
func TestNormArg(t *testing.T) {
	for in, want := range map[string]string{
		`C:\\Users\\U\\.agents\\skills\\foo\\SKILL.md`: "c:/users/u/.agents/skills/foo/skill.md",
		`C:\Users\U\.agents\skills\foo`:                "c:/users/u/.agents/skills/foo",
		`\u002fhome\u002fu\u002fskills\u002ffoo`:       "/home/u/skills/foo",
		`skills%2Ffoo%2fSKILL.md`:                      "skills/foo/skill.md",
		`/home/u//.agents///skills/foo`:                "/home/u/.agents/skills/foo",
		`$HOME/.agents/skills/foo`:                     "~/.agents/skills/foo",
		`${HOME}/x`:                                    "~/x",
		`%USERPROFILE%\.agents`:                        "~/.agents",
		`$env:USERPROFILE\.agents`:                     "~/.agents",
		`$CODEX_HOME/skills/x`:                         "$codex_home/skills/x",
		`${CODEX_HOME}/skills/x`:                       "$codex_home/skills/x",
		`%CODEX_HOME%\skills\x`:                        "$codex_home/skills/x",
		`$env:CODEX_HOME\skills\x`:                     "$codex_home/skills/x",
	} {
		if got := normArg(in); got != want {
			t.Errorf("normArg(%q) = %q, want %q", in, got, want)
		}
	}
}

// The whole path from a call's raw input: decoded once as it was written (JSON, nested JSON, or a script's strings),
// then normalized. A decoded Windows path keeps "\notes" as a folder, not a newline.
func TestArgPipeline(t *testing.T) {
	for in, want := range map[string]string{
		`"\ud55c/skills/\uba54\ubaa8"`: "한/skills/메모",
		`"cat \"a b/SKILL.md\""`:       `cat "a b/skill.md"`,
		`{"command":"Get-Content C:\\Users\\U\\.agents\\skills\\notes\\SKILL.md"}`:        "get-content c:/users/u/.agents/skills/notes/skill.md",
		`{"cmd":"{\"path\":\"C:\\\\Users\\\\U\\\\skills\\\\foo\"}"}`:                      "c:/users/u/skills/foo",
		`text(await tools.exec_command({cmd:"cat C:\\Users\\U\\skills\\foo\\SKILL.md"}))`: `text(await tools.exec_command({cmd:"cat c:/users/u/skills/foo/skill.md"}))` + "\n" + `text(await tools.exec_command({cmd:"cat c:/users/u/skills/foo/skill.md"}))`, // as written and unescaped
		`{"path":"\u002fhome\u002fu\u002fskills\u002ffoo"}`:                               "/home/u/skills/foo",
	} {
		if got := normArg(argTextRaw(in)); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	if got := normArg(`C:\Users\U\.agents\skills\notes`); got != "c:/users/u/.agents/skills/notes" {
		t.Errorf("a decoded Windows path: %q", got)
	}
}

// blobInput is a tool input of a base64 blob of n bytes with a skill path after it.
func blobInput(n int) string {
	blob := make([]byte, n)
	for i := range blob {
		blob[i] = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"[(i*7919+i/3)%64]
	}
	return "data:" + string(blob) + " /home/u/.agents/skills/foo/SKILL.md" // privacy-ok: made-up path
}

// A large tool input (a 1 MB base64 blob): the path after it is still found, and the folder hashes stay within
// their bound. Its reading time is TestMentionsLinearTime's (with LEEWAY_PERF_TESTS=1).
func TestMentionsLargeInput(t *testing.T) {
	s := &Setup{}
	s.mentions(blobInput(1 << 20))
	if s.SkillMentions["skills/foo"] == 0 {
		t.Error("the path after the blob was lost")
	}
	if s.hashes > cxMaxHashes {
		t.Errorf("hashes %d over the bound", s.hashes)
	}
}

// A large tool input is read in time in proportion to its size (a performance test: LEEWAY_PERF_TESTS=1).
func TestMentionsLinearTime(t *testing.T) {
	perfOnly(t)
	in := map[int]string{1 << 18: blobInput(1 << 18), 1 << 20: blobInput(1 << 20)}
	linear(t, "a base64 blob", 1<<18, func(n int) { (&Setup{}).mentions(in[n]) })
}

// Plain-text keys kept in the cache hold only folder-name characters (letters, digits, . _ - + @, an escaped space),
// never command text; matching is unchanged (the tokens inside a quoted command still match). Skill names too.
func TestPlainKeysHoldNoCommandText(t *testing.T) {
	s := &Setup{}
	s.mentions(argTextRaw(`{"cmd":"bash -lc \"sed -n '1,40p' ~/.agents/skills/foo/SKILL.md && TOKEN=s3cr3t ./skills/x y/z && cd /tmp/skills/key=ab%20cd/q && cat 'skills/a b; rm -rf ~'/SKILL.md\""}`))
	s.mentions(`cat /home/u/.agents/skills/my\ notes/SKILL.md`) // privacy-ok: made-up path
	s.countUse("pdf-forms fill it")
	s.countUse("x;rm -rf ~")
	s.countUse("$(whoami)")
	ok := regexp.MustCompile(`^[\p{L}\p{N}._+@ -]{1,100}$`)
	for k := range s.SkillMentions {
		if strings.HasPrefix(k, "#") {
			continue
		}
		parent, folder, _ := strings.Cut(k, "/")
		if (parent != "skills" && parent != ".system" && parent != "*") || !ok.MatchString(folder) {
			t.Errorf("plain key with command text: %q", k)
		}
	}
	for n := range s.SkillUses {
		if !regexp.MustCompile(`^[\p{L}\p{N}._+@:-]{1,100}$`).MatchString(n) {
			t.Errorf("skill name with command text: %q", n)
		}
	}
	if s.SkillMentions["skills/foo"] == 0 || s.SkillMentions["*/foo"] == 0 || s.SkillMentions["skills/my notes"] == 0 || s.SkillUses["pdf-forms"] != 1 {
		t.Errorf("matching lost: %v %v", s.SkillMentions, s.SkillUses)
	}
}

// The bound on folder hashes counts distinct keys, not repeats: thousands of calls in one folder leave room for a
// later custom root.
func TestHashBoundCountsKeys(t *testing.T) {
	s := &Setup{}
	for range cxMaxHashes + 5000 {
		s.mentions(`{"cmd":"ls","workdir":"/work/a/b/c/d/e"}`)
	}
	s.mentions("python /opt/team-kit/foo/run.py")
	if s.SkillMentions[folderHash("/opt/team-kit/foo")] == 0 {
		t.Errorf("a later custom root was dropped: %d hashes kept", s.hashes)
	}
}

// Joined relative-path hashes have a budget of their own: a file that reaches the bound keeps every folder hash the
// paths themselves name, as before the joining existed.
func TestJoinedHashesKeepTheBound(t *testing.T) {
	t.Setenv("HOME", "/srv/u")
	s := &Setup{}
	for i := range 3000 {
		s.mentions("cd ~ && ls a" + strconv.Itoa(i) + "/")
	}
	for j := range (cxMaxHashes - 10) / 3 {
		s.mentions("ls /w/b" + strconv.Itoa(j) + "/c/d")
	}
	s.mentions("ls /w/last/c/d")
	if s.SkillMentions[folderHash("/w/last/c/d")] == 0 {
		t.Errorf("a path's own hash was pushed out by joined hashes (%d keys)", len(s.SkillMentions))
	}
}
