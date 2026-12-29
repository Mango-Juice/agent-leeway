package cli

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type obj = map[string]any

// madeLog is a made-up session log; its k-th moment is k steps after it began.
type madeLog struct {
	id, entry string // entry: the Claude Code entrypoint
	at        time.Time
	step      time.Duration
	lines     []string
}

func (l *madeLog) ts(k int) string {
	return l.at.Add(time.Duration(k) * l.step).Format("2006-01-02T15:04:05.000Z")
}

const madeClaudeCwd, madeCodexCwd = "/home/dev/trail-planner", "/home/dev/invoice-sync" // privacy-ok: made-up paths

// claude adds a Claude Code line of type typ with these fields besides the usual ones.
func (l *madeLog) claude(typ string, k int, fields obj) {
	line := obj{"type": typ, "sessionId": l.id, "cwd": madeClaudeCwd, "version": "2.1.300", "entrypoint": l.entry, "timestamp": l.ts(k), "uuid": fmt.Sprintf("%s-%d", l.id, k)}
	for name, v := range fields {
		line[name] = v
	}
	l.lines = append(l.lines, quoted(line))
}

func (l *madeLog) typed(k int, text string) {
	l.claude("user", k, obj{"origin": obj{"kind": "human"}, "promptSource": "typed", "message": obj{"role": "user", "content": text}})
}

func (l *madeLog) answer(k int, id string, cached, written, output int, content obj) {
	l.claude("assistant", k, obj{"message": obj{"id": id, "model": "claude-opus-5-5", "role": "assistant", "content": []any{content},
		"usage": obj{"input_tokens": 10, "cache_read_input_tokens": cached, "cache_creation_input_tokens": written, "output_tokens": output}}})
}

// codex adds a Codex record.
func (l *madeLog) codex(typ string, k int, payload obj) {
	l.lines = append(l.lines, quoted(obj{"timestamp": l.ts(k), "type": typ, "payload": payload}))
}

func (l *madeLog) codexStart() {
	l.codex("session_meta", 0, obj{"id": l.id, "cwd": madeCodexCwd, "originator": "codex-tui", "source": "cli", "cli_version": "0.172.0"})
	l.codex("event_msg", 0, obj{"type": "task_started", "turn_attribution": obj{"turn_trigger": "composer"}})
	l.codex("turn_context", 0, obj{"model": "gpt-5.4", "cwd": madeCodexCwd})
}

func (l *madeLog) codexSays(k int, role string, content obj) {
	l.codex("response_item", k, obj{"type": "message", "role": role, "content": []any{content}})
}

func (l *madeLog) codexUses(k, input, cached, total int) {
	l.codex("event_msg", k, obj{"type": "token_count", "info": obj{"last_token_usage": obj{"input_tokens": input, "cached_input_tokens": cached, "output_tokens": 100},
		"total_token_usage": obj{"input_tokens": total}}})
}

func (l *madeLog) save(t *testing.T, path ...string) {
	t.Helper()
	writeFile(t, filepath.Join(path...), strings.Join(l.lines, "\n")+"\n")
}

func (l *madeLog) saveCodex(t *testing.T, root string) {
	t.Helper()
	l.save(t, root, "codex", l.at.Format("2006/01/02"), "rollout-"+l.at.Format("2006-01-02T15-04-05")+"-"+l.id+".jsonl")
}

// claudeSkillLogs: 22 direct sessions and one automation that uses release-notes, in a month with the same skill list
// (plus one skill added in the last three). svg-icons is called by the agent, pdf-forms typed as a command,
// ledger:export typed with its plugin prefix; the atlas plugin's three skills are never used. With over, the list was
// full and some descriptions were dropped.
func claudeSkillLogs(over bool) func(*testing.T, string) {
	return func(t *testing.T, root string) {
		for i := range 23 { // the last one is the automation
			l := &madeLog{id: fmt.Sprintf("sess-idle-%04d", i), entry: "cli", step: 30 * time.Second,
				at: time.Date(2026, 1, 31, 9, 0, 0, 0, time.UTC).Add(time.Duration(min(i, 21)*31+i/22) * time.Hour)}
			names := []string{"svg-icons", "pdf-forms", "gif-maker", "release-notes", "atlas:maps", "atlas:tiles", "atlas:routes", "ledger:export", "ledger:audit"}
			if i == 22 {
				l.entry = "sdk-cli"
			} else if i >= 19 {
				names = append(names, "late-skill")
			}
			var content []string
			for _, n := range names {
				line := "- " + n
				if !over || !slices.Contains([]string{"gif-maker", "atlas:tiles", "release-notes"}, n) {
					line += ": " + strings.Repeat("Does one thing well. ", 3)
				}
				content = append(content, line)
			}
			l.claude("attachment", 0, obj{"attachment": obj{"type": "skill_listing", "isInitial": true, "skillCount": len(names), "names": names, "content": strings.Join(content, "\n")}})
			l.typed(1, "tidy up the map page")
			l.answer(2, l.id+"-m2", 20000, 2000, 300, obj{"type": "text", "text": "done"})
			called := map[int]string{3: "svg-icons", 22: "release-notes"}[i]
			switch i {
			case 3, 22:
				l.answer(3, l.id+"-m3", 20000, 2000, 300, obj{"type": "tool_use", "id": l.id + "-t", "name": "Skill", "input": obj{"skill": called}})
			case 8:
				l.typed(3, "<command-message>pdf-forms</command-message>\n<command-name>/pdf-forms</command-name>\n<command-args>the March form</command-args>")
			case 12:
				l.typed(3, "<command-name>/ledger:export</command-name>")
				l.typed(4, "<command-name>/model</command-name>")
			}
			l.save(t, root, "claude", "-home-dev-trail-planner", l.id+".jsonl")
		}
	}
}

// codexSkillLogs: 21 direct sessions with the same list of six skills (two from the atlas plugin), and one whose list
// was hidden by config. pdf-forms is picked, gif-maker's SKILL.md is read by a command, notes's folder is searched with
// rg (a call naming the folder counts); the atlas skills and deploy are never used. Three of six unused, half: a card.
func codexSkillLogs(t *testing.T, root string) {
	const skills = "/home/dev/.agents/skills"                                                                                                                  // privacy-ok: made-up path
	list := "<skills_instructions>\n## Skills\n### Skill roots\n- `r0` = `" + skills + "`\n- `r1` = `/home/dev/.codex/plugins/cache/mkt/atlas/1.2/skills`\n" + // privacy-ok: made-up path
		"### Available skills\n- pdf-forms: Fill PDF forms. (file: r0/pdf-forms/SKILL.md)\n- gif-maker: Make short GIFs. (file: r0/gif-maker/SKILL.md)\n" +
		"- notes: Keep meeting notes. (file: r0/notes/SKILL.md)\n- deploy: Ship the site. (file: r0/deploy/SKILL.md)\n" +
		"- atlas:maps: Draw maps. (file: r1/maps/SKILL.md)\n- atlas:routes: Plan routes. (file: r1/routes/SKILL.md)\n### How to use skills\n- Open the SKILL.md first.\n</skills_instructions>"
	for i := range 22 {
		l := &madeLog{id: fmt.Sprintf("thread-idle-%02d", i), at: time.Date(2026, 1, 31, 9+i*31, 0, 0, 0, time.UTC), step: 20 * time.Second}
		says := func(k int, text string) { l.codexSays(k, "user", obj{"type": "input_text", "text": text}) }
		runs := func(k int, cmd string) {
			l.codex("event_msg", k, obj{"type": "item_completed", "item": obj{"type": "CommandExecution", "id": l.id + "-c", "command": []any{"/bin/zsh", "-lc", cmd}, "cwd": madeCodexCwd, "exit_code": 0}})
		}
		l.codexStart()
		if i == 21 {
			l.codex("world_state", 1, obj{"full": true, "state": obj{"host_skills": obj{"includeInstructions": false, "body": nil}}})
		} else {
			l.codexSays(1, "developer", obj{"type": "input_text", "text": list})
		}
		says(2, "check the export page")
		switch i {
		case 4:
			says(3, "<skill>\n<name>pdf-forms</name>\n<path>"+skills+"/pdf-forms/SKILL.md</path>\nFill the form.\n</skill>")
		case 9:
			runs(3, "cat "+skills+"/gif-maker/SKILL.md")
		case 15:
			runs(3, "rg -n meeting "+skills+"/notes/SKILL.md")
		}
		for k := 4; k < 8; k++ {
			l.codexUses(k, 20000+k, 18000, 20000*k)
		}
		l.saveCodex(t, root)
	}
}

// screenshotLogs: a Claude Code session that reads screenshots (some carried for many responses), a sub-agent thread of
// it with its own screenshot, and a Codex session (gpt-5.4, not the astra rule) with an image pasted after a tool call.
func screenshotLogs(t *testing.T, root string) {
	var img bytes.Buffer
	if err := png.Encode(&img, image.NewGray(image.Rect(0, 0, 1920, 1080))); err != nil {
		t.Fatal(err)
	}
	shot := base64.StdEncoding.EncodeToString(img.Bytes())
	t0 := time.Date(2026, 2, 20, 9, 0, 0, 0, time.UTC)
	claude := func(message string, images, steps int, path ...string) {
		l := &madeLog{id: "sess-shots-0001", entry: "cli", at: t0, step: 20 * time.Second}
		l.typed(0, "fix the map page layout")
		for i := 1; i <= steps; i++ {
			content, call := obj{"type": "text", "text": "ok"}, fmt.Sprintf("%s-t%d", l.id, i)
			if i <= images {
				content = obj{"type": "tool_use", "id": call, "name": "Read", "input": obj{"file_path": fmt.Sprintf("/home/dev/shot-%d.png", i)}} // privacy-ok: made-up path
			}
			l.answer(2*i, fmt.Sprintf("%s-m%d", message, i), 27000+3000*i, 3000, 200, content)
			if i <= images {
				l.claude("user", 2*i+1, obj{"message": obj{"role": "user", "content": []any{obj{"type": "tool_result", "tool_use_id": call,
					"content": []any{obj{"type": "image", "source": obj{"type": "base64", "media_type": "image/png", "data": shot}}}}}}})
			}
		}
		l.save(t, append([]string{root, "claude", "-home-dev-trail-planner"}, path...)...)
	}
	claude("sess-shots-0001", 6, 60, "sess-shots-0001.jsonl")
	claude("sess-shots-0001-a1", 2, 20, "sess-shots-0001", "subagents", "agent-a1.jsonl") // responses with message ids of their own
	l := &madeLog{id: "thread-shots", at: t0, step: 20 * time.Second}
	l.codexStart()
	l.codexSays(1, "user", obj{"type": "input_text", "text": "check the export page"})
	l.codex("response_item", 2, obj{"type": "function_call", "name": "exec_command", "arguments": `{"cmd":"ls"}`, "call_id": "c1"})
	l.codex("response_item", 3, obj{"type": "function_call_output", "call_id": "c1", "output": "Process exited with code 0"})
	l.codexSays(4, "user", obj{"type": "input_image", "image_url": "data:image/png;base64," + shot, "detail": "high"})
	l.codexUses(5, 20000, 0, 1)
	for i := range 34 {
		l.codexUses(6+i, 23000+400*i, 22500+400*i, 2+i)
	}
	l.saveCodex(t, root)
}

// "Unused skills" and screenshots end to end, in Markdown, HTML and the terminal. Within its budget the skill list has
// a card in Look things up and leaves the first screen and the terminal as they are; over it, its plugin line is in the
// fix's details and the terminal too. A hidden list is noted, and an automation's uses count.
func TestMadeUpLogsReportGolden(t *testing.T) {
	for name, write := range map[string]func(*testing.T, string){"report-skills-within": claudeSkillLogs(false), "report-skills-over": claudeSkillLogs(true),
		"report-skills-codex": codexSkillLogs, "report-shots": screenshotLogs} {
		t.Setenv("LEEWAY_NOW", "2026-03-01T00:00:00Z")
		write(t, emptyHome(t))
		for _, lang := range []string{"en", "ko"} {
			reportGolden(t, name, lang, "--no-archived")
		}
	}
}
