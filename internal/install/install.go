// Package install puts the agent-leeway skill where Claude Code, Codex and the Antigravity CLI look for skills, and
// removes it.
//
//	Claude Code: <CLAUDE_CONFIG_DIR or ~/.claude>/skills/agent-leeway/SKILL.md
//	Codex:       ~/.agents/skills/agent-leeway/SKILL.md   (Codex custom prompts were removed in 0.118.0)
//	agy:         the same ~/.agents/skills copy (read by agy 1.5.16 and later)
//
// One SKILL.md serves both. It only tells the agent to run `agent-leeway <command>` from PATH; it contains no
// shell scripts. A SKILL.md that was not written by agent-leeway, or was changed after install, is backed up before
// it is replaced and is never removed by uninstall.
package install

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/assets"
	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/meta"
)

// marker identifies a SKILL.md written by agent-leeway.
const marker = "<!-- agent-leeway skill "

// Skill renders the SKILL.md text for this build (install lines and version filled in).
func Skill() []byte { return SkillFor(meta.Version, "claude") }

// SkillForAgent is the copy installed for one agent (claude or codex): it judges that agent's sessions by default.
func SkillForAgent(agent string) []byte { return SkillFor(meta.Version, agent) }

// RepoCopy is the version-independent copy published in the repository (skills/agent-leeway/SKILL.md, where the skills CLI looks),
// for people who install skills with `npx skills add`.
const RepoCopy = "repository copy"

// SkillFor renders SKILL.md with the given version text for one agent ("claude" or "codex"; "" = the repository
// copy, used by either agent). The copy passes its own agent to --tool, so the drift check judges only the
// calling tool's sessions by default. Its last line records the SHA-256 of everything above it, so a copy the user
// edited is recognized as theirs (backed up, never deleted).
func SkillFor(version, agent string) []byte {
	tool, name, cli, note := agent, map[string]string{"claude": "Claude Code", "codex": "Codex"}[agent], map[string]string{"claude": "`claude -p`", "codex": "`codex exec`"}[agent], ""
	switch agent {
	case "":
		tool, name, cli = "claude", "Claude Code", "`claude -p`"
		note = " If you are Codex, use `--tool codex` instead of `--tool claude` in these commands; if you are Antigravity CLI (agy), use `--tool agy`."
	case "codex": // ~/.agents/skills is read by the Antigravity CLI too (agy 1.5.16 and later)
		note = " If you are Antigravity CLI (agy), use `--tool agy` instead of `--tool codex` in these commands."
	}
	r := strings.NewReplacer("{{INSTALL_SH}}", meta.InstallSh(), "{{INSTALL_PS1}}", meta.InstallPs1(), "{{VERSION}}", version,
		"{{AGENT}}", tool, "{{AGENT_NAME}}", name, "{{AGENT_CLI}}", cli, "{{AGENT_NOTE}}", note)
	text := r.Replace(string(assets.SkillTemplate))
	// {{AGY}}...{{/AGY}}: what only the Antigravity CLI does (in-depth check off by default for its sessions); the
	// Claude Code copy is never read by agy, so it leaves these parts out
	if agent == "claude" {
		text = agyPart.ReplaceAllString(text, "")
	}
	text = strings.NewReplacer("{{AGY}}", "", "{{/AGY}}", "").Replace(text)
	i := strings.LastIndex(text, marker)
	sum := sha256.Sum256([]byte(text[:i]))
	return []byte(strings.Replace(text, "{{HASH}}", hex.EncodeToString(sum[:]), 1))
}

var agyPart = regexp.MustCompile(`(?s)\{\{AGY\}\}.*?\{\{/AGY\}\}`)

// Target is one agent's skill location.
type Target struct {
	Agent string // "claude", "codex" or "agy"
	Dir   string // .../skills/agent-leeway
	Root  string // the agent's own folder; its presence means the agent is installed
	// AlsoRoot is another agent that reads the same location (the Antigravity CLI for ~/.agents/skills); its folder
	// also selects the target
	AlsoRoot string
}

// Targets lists the skill locations.
func Targets() []Target {
	home := config.Home()
	return []Target{
		{Agent: "claude", Dir: filepath.Join(config.ClaudeConfigDir(), "skills", config.Name), Root: config.ClaudeConfigDir()},
		{Agent: "codex", Dir: filepath.Join(home, ".agents", "skills", config.Name), Root: config.CodexHome(), AlsoRoot: AgyHome()},
	}
}

// AgyHome is the Antigravity CLI's own folder. agy (1.5.16 and later) reads skills from ~/.agents/skills, the
// Codex location, so the Codex copy serves it too (that copy tells agy to pass --tool agy).
func AgyHome() string { return filepath.Join(config.Home(), ".gemini", "antigravity-cli") }

// Pick returns the targets for the chosen agents; none chosen = every agent found on this computer.
func Pick(claude, codex bool) []Target {
	var out []Target
	for _, t := range Targets() {
		if (claude && t.Agent == "claude") || (codex && t.Agent == "codex") {
			out = append(out, t)
		} else if !claude && !codex {
			if isDir(t.Root) || (t.AlsoRoot != "" && isDir(t.AlsoRoot)) {
				out = append(out, t)
			}
		}
	}
	return out
}

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

// ours: the file carries our marker line, everything above it is exactly what was written, and nothing follows
// it (notes the user added after it make the file theirs, so it is backed up, not replaced or removed).
func ours(b []byte) bool {
	i := bytes.LastIndex(b, []byte(marker))
	if i < 0 {
		return false
	}
	line := string(b[i:])
	j := strings.Index(line, "sha256:")
	if j < 0 || len(line) < j+7+64 {
		return false
	}
	end := strings.Index(line, "-->")
	if end < 0 {
		return false
	}
	if tail := line[end+3:]; tail != "" && tail != "\n" && tail != "\r\n" {
		return false
	}
	sum := sha256.Sum256(b[:i])
	return line[j+7:j+7+64] == hex.EncodeToString(sum[:])
}

// AgentName is "Claude Code" or "Codex".
func AgentName(agent string) string {
	return map[string]string{"claude": "Claude Code", "codex": "Codex"}[agent]
}

// targetName names a target in the install lines: "Codex", "Codex and Antigravity CLI" when agy is installed too,
// or "Antigravity CLI" when only agy is.
func targetName(t Target) string {
	if t.AlsoRoot == "" || !isDir(t.AlsoRoot) {
		return AgentName(t.Agent)
	}
	if !isDir(t.Root) {
		return "Antigravity CLI"
	}
	return AgentName(t.Agent) + " and Antigravity CLI"
}

// Install writes SKILL.md for each target. dryRun only reports. Returns one line per action: what was written
// and where, and how to undo it.
//
// A target folder that is a symbolic link (the skills CLI links ~/.claude/skills/agent-leeway to its copy in
// ~/.agents/skills) would make both agents share one file, so: a link to a copy of this skill is replaced by a
// folder of its own (the link only; what it points to stays), and a link to anything else is left alone.
// A copy of this skill is any SKILL.md that carries its own valid marker line, including the repository copy.
func Install(targets []Target, dryRun bool) ([]string, error) {
	var log []string
	for _, t := range targets {
		name := targetName(t)
		undo := fmt.Sprintf("undo: %s uninstall-skills --%s", config.Name, t.Agent)
		body := SkillForAgent(t.Agent)
		p := filepath.Join(t.Dir, "SKILL.md")
		if fi, err := os.Lstat(t.Dir); err == nil && fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 { // a Windows junction is ModeIrregular
			dest, _ := os.Readlink(t.Dir)
			if b, err := os.ReadFile(p); err != nil || !ours(b) {
				log = append(log, fmt.Sprintf("%s: %s is a link to %s, which holds a skill that was not written by %s, or was changed after install; left as is", name, t.Dir, dest, config.Name))
				continue
			}
			log = append(log, fmt.Sprintf("%s: %s was a link to %s (another copy of this skill); it gets a folder of its own", name, t.Dir, dest))
			if !dryRun {
				if err := os.Remove(t.Dir); err != nil {
					return log, err
				}
			}
		}
		old, err := os.ReadFile(p)
		verb := "added"
		switch {
		case err == nil && bytes.Equal(old, body):
			log = append(log, fmt.Sprintf("%s: the skill is already up to date: %s (%s)", name, p, undo))
			continue
		case err == nil && !ours(old):
			bak := p + ".bak-" + time.Now().Format("20060102-150405")
			log = append(log, fmt.Sprintf("%s: %s was not written by %s, or was changed after install; backed up to %s", name, p, config.Name, bak))
			if !dryRun {
				if err := os.Rename(p, bak); err != nil {
					return log, err
				}
			}
		case err == nil:
			verb = "updated"
		}
		if dryRun {
			log = append(log, fmt.Sprintf("%s: would write the skill to %s", name, p))
			continue
		}
		if err := os.MkdirAll(t.Dir, 0o755); err != nil {
			return log, err
		}
		tmp := p + ".tmp"
		if err := os.WriteFile(tmp, body, 0o644); err != nil {
			_ = os.Remove(tmp)
			return log, err
		}
		if err := os.Rename(tmp, p); err != nil {
			_ = os.Remove(tmp)
			return log, err
		}
		log = append(log, fmt.Sprintf("%s: %s the skill: %s (%s)", name, verb, p, undo))
	}
	return log, nil
}

// Uninstall removes SKILL.md files written by agent-leeway (and the folder when it is left empty).
func Uninstall(targets []Target, dryRun bool) ([]string, error) {
	var log []string
	for _, t := range targets {
		p := filepath.Join(t.Dir, "SKILL.md")
		b, err := os.ReadFile(p)
		if err != nil {
			log = append(log, fmt.Sprintf("%s: nothing to remove (%s)", t.Agent, p))
			continue
		}
		if !ours(b) {
			log = append(log, fmt.Sprintf("%s: %s was not written by %s, or was changed after install; left in place", t.Agent, p, config.Name))
			continue
		}
		log = append(log, fmt.Sprintf("%s: remove %s", t.Agent, p))
		if dryRun {
			if bak := newestBackup(p); bak != "" {
				log = append(log, fmt.Sprintf("%s: restore your earlier SKILL.md from %s", t.Agent, bak))
			}
			continue
		}
		if err := os.Remove(p); err != nil {
			return log, err
		}
		if bak := newestBackup(p); bak != "" {
			if err := os.Rename(bak, p); err != nil {
				return log, err
			}
			log = append(log, fmt.Sprintf("%s: restored your earlier SKILL.md from %s", t.Agent, bak))
			continue
		}
		if ents, err := os.ReadDir(t.Dir); err == nil && len(ents) == 0 {
			_ = os.Remove(t.Dir)
		}
	}
	return log, nil
}

// newestBackup is the latest SKILL.md.bak-<time> made by install-skills ("" when none).
func newestBackup(p string) string {
	m, _ := filepath.Glob(p + ".bak-*")
	if len(m) == 0 {
		return ""
	}
	sort.Strings(m) // the time stamp sorts by date
	return m[len(m)-1]
}
