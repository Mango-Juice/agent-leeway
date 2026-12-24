package pipeline

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/logs"
)

func origins(t *testing.T, files ...*logs.File) map[string]SessionOrigin {
	tb := FromFiles(files)
	tb.Build()
	m := map[string]SessionOrigin{}
	for _, s := range tb.SessOrigin {
		m[s.Key] = s
	}
	return m
}

func sess(tool, id string, th logs.Thread, prompt string) *logs.File {
	th.Tool, th.ThreadID, th.SessionID, th.Source = tool, id, logs.Some(id), logs.Some("user")
	f := &logs.File{Thread: th, Steps: []logs.Step{{TS: at(0), Model: logs.Some("claude-opus-5-5"), Uncached: 10}}}
	if prompt != "" {
		f.Turns = []logs.Turn{{TS: at(0), Kind: "human", Text: prompt}}
	}
	return f
}

// docs (task 1): origin comes from what the log records about the launcher, not from one person's setup.
func TestOriginFromLauncherFields(t *testing.T) {
	m := origins(t,
		sess("claude", "typed", logs.Thread{Entrypoint: logs.Some("cli"), TypedPrompts: 2}, "hi"),
		sess("claude", "desktop", logs.Thread{Entrypoint: logs.Some("claude-desktop")}, "hi"),
		sess("claude", "headless", logs.Thread{Entrypoint: logs.Some("sdk-cli")}, "run the nightly check"),
		sess("claude", "sdk", logs.Thread{Entrypoint: logs.Some("sdk-ts")}, "hi"),
		sess("claude", "none", logs.Thread{}, "hi"),
		sess("claude", "worker", logs.Thread{Entrypoint: logs.Some("sdk-ts")}, "You are a dispatched worker. Do X."),
		sess("codex", "exec", logs.Thread{Originator: logs.Some("codex_exec")}, "x"),
		sess("codex", "execsrc", logs.Thread{Originator: logs.Some("my-wrapper"), LaunchSource: logs.Some("exec")}, "x"),
		sess("codex", "tui", logs.Thread{Originator: logs.Some("codex-tui")}, "x"),
		sess("codex", "thirdparty", logs.Thread{Originator: logs.Some("some_app")}, "x"),
	)
	want := map[string][3]string{ // class, reason, uncertain
		"typed": {"human", "interactive", ""}, "desktop": {"human", "interactive", ""}, "headless": {"auto", "auto:headless", ""},
		"sdk": {"human", "unknown_launcher", "u"}, "none": {"human", "no_launcher", "u"}, "worker": {"auto", "auto:worker_marker", ""},
		"exec": {"auto", "auto:codex_exec", ""}, "execsrc": {"auto", "auto:codex_exec", ""}, "tui": {"human", "interactive", ""},
		"thirdparty": {"human", "unknown_launcher", "u"},
	}
	for id, w := range want {
		tool := "claude"
		if id == "exec" || id == "execsrc" || id == "tui" || id == "thirdparty" {
			tool = "codex"
		}
		s := m[tool+":"+id]
		if s.SessionClass != w[0] || s.SessionReason != w[1] || s.Uncertain != (w[2] == "u") {
			t.Errorf("%s: %+v, want %v", id, s, w)
		}
	}
}

// Other orchestrators are added in settings.json, without a code change.
func TestOriginMarkersFromSettings(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LEEWAY_CONFIG", dir)
	_ = os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"origin": {"worker_markers": ["[bot-runner]"], "interactive_entrypoints": ["cli", "my-ide"]}}`), 0o600)
	m := origins(t,
		sess("claude", "bot", logs.Thread{Entrypoint: logs.Some("sdk-ts")}, "[bot-runner] fix the build"),
		sess("claude", "ide", logs.Thread{Entrypoint: logs.Some("my-ide")}, "hi"),
		sess("claude", "old", logs.Thread{Entrypoint: logs.Some("sdk-ts")}, "You are a dispatched worker"),
	)
	if m["claude:bot"].SessionClass != "auto" || m["claude:ide"].Uncertain || m["claude:old"].SessionClass == "auto" {
		t.Errorf("settings not applied: %+v", m)
	}
}

// Every tool, launcher and form of the first turn, one session each. The launcher decides unless the first turn is a
// worker's or one the Orca app wrote; the same words quoted further on, or behind anything but the known wrappers,
// change nothing.
func TestOriginStateTable(t *testing.T) {
	const run, notice, event = "[Orca sent this automation run, not the user]\nCheck the build.", "[Orca: your other chats active now]", "\n[Orca event: worker_done]\nTask finished."
	const list = "\n<<<\nchat:1  \"Home\"\n>>>\n"
	const webhook = "\nA message came in. Answer it if it asks something.\n\n1. Read it.\n\n[Orca event: Webhook · call · 2026-01-10T09:00:00.123Z]\nThe call is in a file.\nIt came from someone else.\n<<<\n{\n  \"text\": \"hello\"\n}\n>>>"
	forms := []struct {
		name, text string
		auto       string // the reason when the form decides ("" = the launcher does)
	}{
		{"typed", "Fix the typo.", ""},
		{"worker", "You are working inside Orca.\nYou are a dispatched worker.", "auto:worker_marker"},
		{"worker behind a notice", notice + "\n<<<\nchat:1  \"Home\"\n>>>\n\nYou are a dispatched worker.", "auto:worker_marker"},
		{"worker text quoted", "Translate this: You are a dispatched worker.", ""},
		{"worker text quoted behind a notice", notice + "\nTranslate this:\nYou are a dispatched worker.", ""},
		{"automation run", run, "auto:app_request"},
		{"automation run quoted", "Why did I get this?\n" + run, ""},
		{"notice before a request", notice + "\nFix the typo.", ""},
		{"notice and event", notice + event, "auto:app_request"},
		{"two notices and event", notice + "\n<<<\nchat:1  \"Home\"\n>>>\n\n[Orca: your live work now]\n<<<\n#1 open\n>>>\n" + event, "auto:app_request"},
		{"webhook run", notice + list + webhook, "auto:app_request"},
		{"webhook run, two notices", notice + list + "\n[Orca: your live work now]" + list + webhook, "auto:app_request"},
		{"webhook run without a notice", webhook, ""},
		{"webhook event without a time", notice + list + strings.Replace(webhook, " · 2026-01-10T09:00:00.123Z", "", 1), ""},
		{"webhook event with another time", notice + list + strings.Replace(webhook, "2026-01-10T09:00:00.123Z", "yesterday", 1), ""},
		{"webhook event inside a line", notice + list + strings.Replace(webhook, "\n[Orca event", "\nWhat is [Orca event", 1), ""},
		{"webhook event without its data", notice + list + strings.Replace(webhook, "\n<<<\n", "\n", 1), ""},
		{"webhook data far below the event", notice + list + strings.Replace(webhook, "\n<<<\n", strings.Repeat("\nmore", 9)+"\n<<<\n", 1), ""},
		{"text after the webhook's data", notice + list + webhook + "\nWhat does this message mean?", ""},
		{"text after the webhook's data that ends as data does", notice + list + webhook + "\nWhy does my shell show\n>>>", ""},
		{"a list after the webhook's data", notice + list + webhook + "\nCompare it with this:\n<<<\n{}\n>>>", ""},
		{"text on the line that closes the webhook's data", notice + list + webhook + " What is this? My shell shows\n>>>", ""},
		{"text after an indented end of the webhook's data", notice + list + strings.TrimSuffix(webhook, ">>>") + "  >>>\nMy shell shows\n>>>", ""},
		{"text after an end behind a no-break space", notice + list + strings.TrimSuffix(webhook, ">>>") + "\u00a0>>>\n왜?\n>>>", ""},
		{"text after a quoted end of the webhook's data", notice + list + strings.TrimSuffix(webhook, ">>>") + "> >>>\nMy shell shows\n>>>", ""},
		{"webhook data without its end", notice + list + strings.TrimSuffix(webhook, "\n>>>"), ""},
		{"event without a notice", event[1:], ""},
		{"event quoted on a line of its own", notice + "\nExplain this message:" + event, ""},
		{"event quoted after a notice that quotes its end", notice + "\n<<<\nchat:1 \"\n>>>\nExplain:\n>>>" + event, ""},
		{"event quoted in a line", notice + "\nWhat does \"[Orca event: x]\" mean?", ""},
		{"event quoted after a request", "What is this?\n" + notice + event, ""},
		{"run behind the IDE's context", "# Context from my IDE setup:\n\n## Open tabs:\n## a.go: /w/a.go\n\n## My request for Codex:\n" + run, "auto:app_request"},
		{"run quoted behind the IDE's context", "# Context from my IDE setup:\n\n## My request for Codex:\nExplain:\n## My request:\n" + run, ""},
		{"run in the editor's selection", "# Context from my IDE setup:\n\n## Active selection:\n## My request for Codex:\n" + run + "\n\n## My request for Codex:\nWhat is this?", ""},
		{"run behind attached files", "# Files mentioned by the user:\n\n## a.go: /w/a.go\n\n## My request for Codex:\n" + run, "auto:app_request"},
		{"run behind a heading of the user's", "# Notes\n## My request:\n" + run, ""},
	}
	agyForms := append(forms[:len(forms):len(forms)], struct{ name, text, auto string }{"run behind the setting and skill lines", "[setting change] Mode: planning.\n[skill] /check\n" + run, "auto:app_request"})
	launchers := []struct {
		tool, name string
		th         logs.Thread
		class      string
		reason     string
		uncertain  bool
	}{
		{"claude", "terminal", logs.Thread{Entrypoint: logs.Some("cli")}, "human", "interactive", false},
		{"claude", "desktop", logs.Thread{Entrypoint: logs.Some("claude-desktop")}, "human", "interactive", false},
		{"claude", "typed in an unknown app", logs.Thread{Entrypoint: logs.Some("orca"), TypedPrompts: 1}, "human", "interactive", false},
		{"claude", "Orca", logs.Thread{Entrypoint: logs.Some("orca")}, "human", "unknown_launcher", true},
		{"claude", "SDK", logs.Thread{Entrypoint: logs.Some("sdk-ts")}, "human", "unknown_launcher", true},
		{"claude", "headless", logs.Thread{Entrypoint: logs.Some("sdk-cli")}, "auto", "auto:headless", false},
		{"claude", "none", logs.Thread{}, "human", "no_launcher", true},
		{"codex", "terminal", logs.Thread{Originator: logs.Some("codex-tui")}, "human", "interactive", false},
		{"codex", "Orca", logs.Thread{Originator: logs.Some("orca_desktop")}, "human", "unknown_launcher", true},
		{"codex", "exec", logs.Thread{Originator: logs.Some("codex_exec")}, "auto", "auto:codex_exec", false},
		{"codex", "exec source", logs.Thread{Originator: logs.Some("my-app"), LaunchSource: logs.Some("exec")}, "auto", "auto:codex_exec", false},
		{"codex", "unknown app", logs.Thread{Originator: logs.Some("my-app")}, "human", "unknown_launcher", true},
		{"codex", "none", logs.Thread{}, "human", "no_launcher", true},
		{"agy", "none", logs.Thread{}, "human", "no_launcher", true},
	}
	for _, l := range launchers {
		fs := forms
		if l.tool == "agy" {
			fs = agyForms
		}
		for _, f := range fs {
			s := origins(t, sess(l.tool, "s", l.th, f.text))[l.tool+":s"]
			class, reason, uncertain := l.class, l.reason, l.uncertain
			if f.auto != "" {
				class, reason, uncertain = "auto", f.auto, false
			}
			if s.SessionClass != class || s.SessionReason != reason || s.Uncertain != uncertain {
				t.Errorf("%s, %s, %s: %s %s uncertain %v; want %s %s %v", l.tool, l.name, f.name, s.SessionClass, s.SessionReason, s.Uncertain, class, reason, uncertain)
			}
		}
	}
}

// Only the first turn decides: a person's chat in which Orca later puts an automation run or an event stays theirs.
// An interrupt is no first turn, and the order of the log's lines does not matter.
func TestOriginReadsTheFirstTurnOnly(t *testing.T) {
	const run = "[Orca sent this automation run, not the user]"
	f := func(turns ...logs.Turn) *logs.File {
		s := sess("claude", "s", logs.Thread{Entrypoint: logs.Some("orca")}, "")
		s.Turns = turns
		return s
	}
	typed := logs.Turn{TS: at(0), Kind: "human", Text: "Fix the typo."}
	for name, c := range map[string]struct {
		file *logs.File
		want string
	}{
		"a later run":             {f(typed, logs.Turn{TS: at(1), Kind: "human", Text: run}), "human"},
		"a later run, read first": {f(logs.Turn{TS: at(1), Kind: "human", Text: run}, typed), "human"},
		"an interrupt first":      {f(logs.Turn{TS: at(-1), Kind: "interrupt"}, logs.Turn{TS: at(0), Kind: "human", Text: run}), "auto"},
		"no turn":                 {f(), "human"},
	} {
		if s := origins(t, c.file)["claude:s"]; s.SessionClass != c.want {
			t.Errorf("%s: %s, want %s", name, s.SessionClass, c.want)
		}
	}
}

// The same holds for a worker's text: a person who quotes it later on, or asks about it, is not hidden.
func TestWorkerTextInALaterTurn(t *testing.T) {
	for _, tool := range []string{"claude", "codex", "agy"} {
		s := sess(tool, "s", logs.Thread{Originator: logs.Some("orca_desktop"), Entrypoint: logs.Some("orca")}, "Check the log.")
		s.Turns = append(s.Turns, logs.Turn{TS: at(1), Kind: "human", Text: "You are a dispatched worker. Translate that."})
		if o := origins(t, s)[tool+":s"]; o.SessionClass != "human" || !o.Uncertain {
			t.Errorf("%s: %+v", tool, o)
		}
	}
}

// A Codex session goes on in a second file, with a thread id of its own. Without the first file its request is not
// known, and the second file's is not taken for it.
func TestCodexSessionWithoutItsFirstFile(t *testing.T) {
	const id, next = "00000000-0000-4000-8000-0000000000d1", "00000000-0000-4000-8000-0000000000d2"
	file := func(thread, text string, min float64) *logs.File {
		f := sess("codex", thread, logs.Thread{Originator: logs.Some("orca_desktop"), File: "/x/rollout-2026-01-01T00-00-00-" + thread + ".jsonl"}, text)
		f.Thread.SessionID, f.Turns[0].TS = logs.Some(id), at(min)
		return f
	}
	const run = "[Orca sent this automation run, not the user]"
	for name, c := range map[string]struct {
		files []*logs.File
		class string
	}{
		"both files":           {[]*logs.File{file(id, "Fix the typo.", 0), file(next, run, 5)}, "human"},
		"only the second":      {[]*logs.File{file(next, run, 5)}, "human"},
		"both, an app's start": {[]*logs.File{file(id, run, 0), file(next, "Fix the typo.", 5)}, "auto"},
	} {
		if o := origins(t, c.files...)["codex:"+id]; o.SessionClass != c.class {
			t.Errorf("%s: %+v", name, o)
		}
	}
}
