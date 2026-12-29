package report

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/leak"
	"github.com/Mango-Juice/agent-leeway/internal/logs"
)

func idleObs(n int, names ...string) []SetupObs {
	var obs []SetupObs
	for i := 0; i < n; i++ {
		var l []logs.SkillLine
		for _, x := range names {
			src, _, ok := strings.Cut(x, ":")
			if !ok {
				src = ""
			}
			l = append(l, logs.SkillLine{Name: x, Chars: 10 * len(x), Source: src})
		}
		obs = append(obs, obsAt("claude", "a", "/w/a", seen.Add(time.Duration(i-n)*time.Hour), logs.Setup{Skills: len(names), Listed: l, ListLen: 100 * len(names)})) // privacy-ok: made-up path
	}
	return obs
}

// Unused skills: only with IdleMinSessions sessions that recorded the list; a skill listed in fewer is not counted;
// used means called or typed; a plugin none of whose skills was used comes first; the share is of the list's
// characters.
func TestBuildSetupIdle(t *testing.T) {
	t.Parallel()
	names := []string{"svg-icons", "gif-maker", "atlas:maps", "atlas:tiles", "ledger:export", "ledger:audit"}
	opts := SetupOpts{Uses: claudeUses(map[string]int{"svg-icons": 2, "ledger:export": 1, "model": 3}), Days: 30}
	if got := BuildSetup(idleObs(IdleMinSessions-1, names...), opts); len(got) != 1 || got[0].Idle != nil {
		t.Fatalf("too few sessions: %+v", got)
	}
	obs := idleObs(IdleMinSessions, names...)
	obs = append(obs, obsAt("claude", "a", "/w/a", seen, logs.Setup{Skills: 7, ListLen: 700, // privacy-ok: made-up path
		Listed: append(obs[0].S.Listed, logs.SkillLine{Name: "late-one", Chars: 80})}))
	got := BuildSetup(obs, opts)
	x := got[0].Idle
	if x == nil || x.Sessions != IdleMinSessions+1 || x.Listed != 7 || x.Unused != 4 || x.New != 1 || x.Days != 30 || x.Chars != 700 {
		t.Fatalf("idle: %+v", x)
	}
	if want := 10 * len("gif-maker"+"atlas:maps"+"atlas:tiles"+"ledger:audit"); x.Idle != want {
		t.Errorf("idle chars %d, want %d", x.Idle, want)
	}
	var gs []string
	for _, g := range x.Groups {
		gs = append(gs, g.Source+"="+strings.Join(g.Names, "+")+map[bool]string{true: " all", false: ""}[g.All()])
	}
	if strings.Join(gs, ", ") != "atlas=atlas:maps+atlas:tiles all, ledger=ledger:audit, =gif-maker" {
		t.Errorf("groups: %v", gs)
	}
}

// unusedSkills are the names BuildSetup calls unused, by the group shown first.
func unusedSkills(items []SetupItem) string {
	var out []string
	for _, x := range items {
		if x.Idle != nil {
			for _, g := range x.Idle.Groups {
				out = append(out, g.Names...)
			}
		}
	}
	return strings.Join(out, ",")
}

// The files of one session count once; the period said is no longer than the oldest list; a use logged without the
// plugin prefix counts for every listed skill it could be ("tiles": atlas:tiles and ledger:tiles).
func TestIdleSessionsAndPrefix(t *testing.T) {
	t.Parallel()
	obs := idleObs(IdleMinSessions, "atlas:maps", "atlas:tiles", "ledger:tiles", "gif-maker")
	got := BuildSetup(obs, SetupOpts{Days: 90, Now: seen, Uses: claudeUses(map[string]int{"maps": 1, "tiles": 1})})
	if got[0].Idle.Days != 1 || unusedSkills(got) != "gif-maker" {
		t.Errorf("%d days, want the logs' reach (1); unused %s", got[0].Idle.Days, unusedSkills(got))
	}
	for i := range obs {
		obs[i].Key = "k" + itoa(i%(IdleMinSessions-1)) // two files share a session: 19 sessions
	}
	if got := BuildSetup(obs, SetupOpts{Days: 30}); got[0].Idle != nil {
		t.Errorf("files of one session counted twice: %+v", got[0].Idle)
	}
}

// Uses match the list by folder at report time (a sub-agent thread's command, "~/" or $CODEX_HOME, another plugin
// version, a Windows path in another case, a folder named unlike the skill), and a name without the plugin prefix.
func TestIdleMatchesFolders(t *testing.T) {
	t.Parallel()
	list := []logs.SkillLine{
		{Name: "cloud-kit", Dir: "/home/u/.agents/skills/cloud-kit"},                                           // privacy-ok: made-up path
		{Name: "desk-pilot", Dir: "/home/u/.agents/skills/pilot"},                                              // privacy-ok: made-up path
		{Name: "atlas:maps", Source: "atlas", Dir: "/home/u/.codex/plugins/cache/mkt/atlas/1.3/skills/maps"},   // privacy-ok: made-up path
		{Name: "skyline:eve", Source: "skyline", Dir: "/home/u/.codex/plugins/cache/mkt/skyline/2/skills/eve"}, // privacy-ok: made-up path
		{Name: "sys-x", Dir: "/home/u/.codex/skills/.system/sys-x"},                                            // privacy-ok: made-up path
		{Name: "win", Dir: "c:/Users/U/.agents/skills/win"},
		{Name: "idle-one", Dir: "/home/u/.agents/skills/idle-one"}, // privacy-ok: made-up path
	}
	var obs []SetupObs
	for i := 0; i < IdleMinSessions; i++ {
		obs = append(obs, obsAt("codex", "a", "/w/a", seen.Add(time.Duration(-i)*time.Hour), logs.Setup{Skills: len(list), Listed: list, ListLen: 700})) // privacy-ok: made-up path
	}
	use := SkillUse{Named: map[string]int{"eve": 1}, Mentions: map[string]int{}}
	for _, cmd := range []string{"~/.agents/skills/cloud-kit/SKILL.md", "/home/u/.agents/skills/pilot/SKILL.md", // privacy-ok: made-up path
		"/home/u/.codex/plugins/cache/mkt/atlas/1.2/skills/maps/SKILL.md", "$CODEX_HOME/skills/.system/sys-x/SKILL.md", `C:\users\u\.agents\skills\WIN\SKILL.md`} { // privacy-ok: made-up path
		for _, k := range mentionKeys(cmd) {
			use.Mentions[k]++
		}
	}
	if got := unusedSkills(BuildSetup(obs, SetupOpts{Uses: map[string]SkillUse{"codex": use}, Days: 30})); got != "idle-one" {
		t.Errorf("unused %s, want only idle-one", got)
	}
}

// mentionKeys are the keys a tool call naming path leaves (as logs reads them).
func mentionKeys(path string) []string {
	var keys []string
	parts := strings.Split(strings.ToLower(strings.ReplaceAll(path, `\`, "/")), "/")
	for i, p := range parts[:len(parts)-1] {
		if p == "skills" || p == ".system" {
			keys = append(keys, p+"/"+parts[i+1])
		}
	}
	return keys
}

func idleItem(over bool) SetupItem {
	it := ccSkills(41, 0)
	if over {
		it = ccSkills(72, 22)
	}
	it.Idle = &SkillIdle{Days: 30, Sessions: 31, Listed: it.N, Unused: 5, Chars: 9000, Idle: 4410,
		Groups: []SkillGroup{{Source: "atlas", Listed: 3, Names: []string{"atlas:maps", "atlas:routes", "atlas:tiles"}}, {Names: []string{"gif-maker", "pdf-forms"}}}}
	return it
}

// The unused-skills row stands under the skill list whether or not the list is over its budget. Within the budget it is a
// note and changes neither the first screen nor the terminal; over it, the fix's details and its terminal fact say it too.
func TestSetupIdleRow(t *testing.T) {
	t.Parallel()
	R, recs := threeFixes()
	for lang, want := range map[string]struct{ row, all, pct, fact string }{
		"en": {"5 of 41 not used in the last 30 days", "Plugins with no skill used in the last 30 days: atlas (3 skills).", "49% of the list's text; list seen in 31 sessions", "5 of 72 not used in 30 days"},
		"ko": {"최근 30일 동안 41개 중 5개를 쓰지 않음", "최근 30일 동안 스킬을 하나도 쓰지 않은 플러그인: atlas(스킬 3개).", "목록 글자 수의 49%, 목록이 기록된 세션 31개", "30일 동안 72개 중 5개 안 씀"},
	} {
		base, s := setupStory(lang, R, recs, ccSkills(41, 0)), setupStory(lang, R, recs, idleItem(false))
		for form, out := range files(s) {
			has(t, lang+" "+form, out, want.row, want.all, want.pct, "/plugin disable")
		}
		has(t, lang, s.HTML(), `<li class="idle" id="setup-idle-claude">`)
		lacks(t, lang, s.HTML(), `class="over"`)
		if firstScreen(s) != firstScreen(base) || s.Terminal("") != base.Terminal("") {
			t.Errorf("%s: the first screen or the terminal changed", lang)
		}
		over := setupStory(lang, R, recs, idleItem(true))
		has(t, lang+" fix", over.setupEvidence(over.Setup[0]), want.all)
		lacks(t, lang+" fix", over.setupEvidence(over.Setup[0]), `href="#`) // a link would scroll behind the dialog
		has(t, lang+" fact", over.setupFact(over.Setup[0]), want.fact)
	}
	// none unused: a quiet row and no fold; one too new to count is named
	it := idleItem(false)
	it.Idle.Unused, it.Idle.Idle, it.Idle.Groups = 0, 0, nil
	h := setupStory("en", R, recs, it).HTML()
	has(t, "none unused", h, "none unused in the last 30 days")
	lacks(t, "none unused", h, `class="idle9"`, `class="idle"`, "not counted")
	it.Idle.New = 1
	has(t, "a newer one", setupStory("en", R, recs, it).HTML(), "list seen in 31 sessions; 1 newer skill not counted")
	// a plugin with one skill
	for lang, want := range map[string]string{"en": "atlas (1 skill).", "ko": "atlas(스킬 1개)."} {
		x := &SkillIdle{Days: 30, Groups: []SkillGroup{{Source: "atlas", Listed: 1, Names: []string{"atlas:maps"}}}}
		if got := strings.Join(setupStory(lang, nil, nil).idleGroups(x, false), " "); !strings.HasSuffix(got, want) {
			t.Errorf("%s: %q", lang, got)
		}
	}
}

// The unused-skills card: per tool, when half or more of the list went unused; last in Other things worth fixing, never
// among the first three fixes, never in the rating; none when the skill list is already a fix (it carries the count).
func TestIdleCard(t *testing.T) {
	t.Parallel()
	R, recs := threeFixes()
	item := func(tool string, unused, listed int, over bool) SetupItem {
		it := idleItem(over)
		it.Idle.Listed, it.Idle.Unused = listed, unused
		if tool == "codex" {
			return SetupItem{Tool: "codex", Kind: "idle", N: listed, Project: "invoice-sync", SeenAt: seen, Idle: it.Idle}
		}
		return it
	}
	base := setupStory("en", R, recs)
	for name, c := range map[string]struct {
		items []SetupItem
		cards []string
	}{
		"both tools, half or more": {[]SetupItem{item("claude", 21, 41, false), item("codex", 3, 6, false)}, []string{"f-setup-idle-claude", "f-setup-idle-codex"}},
		"under half":               {[]SetupItem{item("claude", 20, 41, false)}, nil},
		"the list is a fix":        {[]SetupItem{item("claude", 60, 72, true)}, nil},
	} {
		s := setupStory("en", R, recs, c.items...)
		var cards, others []string
		for _, f := range s.Idle {
			cards = append(cards, f.ID)
		}
		for _, f := range s.Others() {
			others = append(others, f.ID)
		}
		if !slices.Equal(cards, c.cards) || !slices.Equal(others[len(others)-len(cards):], c.cards) {
			t.Errorf("%s: cards %v, others %v", name, cards, others)
		}
		if s.St != base.St || len(cards) > 0 && !slices.Equal(sides(s.Top), sides(base.Top)) {
			t.Errorf("%s: the rating or the first fixes changed: %v", name, sides(s.Top))
		}
	}
}

// An over-budget skill list with half or more unused says so in the terminal wherever its fix lands: on its own line (Fix
// 1), or as an "also" line when it is not among the first three.
func TestIdleTerminalWhereverTheFix(t *testing.T) {
	t.Parallel()
	it := idleItem(true)
	it.Idle.Listed, it.Idle.Unused = 72, 40
	for name, R := range map[string]*leak.Report{
		"not in the first three": leakReport(100, habit("long_break", 9, 3), habit("mid_switch", 8, 3), habit("big_output", 7, 3)), "fix 1": leakReport(100, habit("long_break", 0.2, 1)),
	} {
		for lang, want := range map[string]string{"en": "40 of 72", "ko": "72개 중 40개"} {
			has(t, lang+" "+name, oneLine(setupStory(lang, R, judged(10, 0), it).Terminal("")), want)
		}
	}
}
