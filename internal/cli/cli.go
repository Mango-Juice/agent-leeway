// Package cli is the command line: `agent-leeway <command> [options]`.
package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/messages"
	"github.com/Mango-Juice/agent-leeway/internal/meta"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

type command struct {
	name, help string
	hidden     bool
	run        func(args []string, out, errw io.Writer) int
}

// commands are in the order the help shows them.
var commands = []command{
	{name: "leak", help: "leak check: cost leaks by cause and habit, direct vs automation (no model calls)", run: cmdLeak},
	{name: "drift", help: "in-depth check: judge sessions with the rubric through each provider's official CLI (asks first)", run: cmdDrift},
	{name: "report", help: "combined leak + drift report (terminal summary + Markdown/HTML files)", run: cmdReport},
	{name: "compare", help: "compare two `leak --json` outputs", run: cmdCompare},
	{name: "idle", help: "recent sessions whose prompt cache has probably expired, and what resuming would cost", run: cmdIdle},
	{name: "rubric", help: "show the rubric file and settings S1..S10, or copy it for editing", run: cmdRubric},
	{name: "prices", help: "show the price table (USD per million tokens, with sources), or copy it for editing", run: cmdPrices},
	{name: "privacy", help: "where data lives and what leaves this computer", run: cmdPrivacy},
	{name: "install-skills", help: "add the agent-leeway skill to Claude Code and/or Codex (--claude, --codex; the Codex copy in ~/.agents/skills also serves Antigravity CLI)", run: cmdInstallSkills},
	{name: "uninstall-skills", help: "remove the agent-leeway skill (only files it wrote)", run: cmdUninstallSkills},
	{name: "self-update", help: "--check: say whether a newer release exists (downloads nothing)", run: cmdSelfUpdate},
	{name: "debug-write-skill", hidden: true, run: cmdWriteSkill}, // write skills/agent-leeway/SKILL.md (the repository copy)
	{name: "agy-judge-hook", hidden: true, run: cmdAgyHook},       // the deny-all PreToolUse hook of Leeway's agy judge folder (run by agy)
}

// Main runs one command and returns the exit code.
func Main(args []string, out, errw io.Writer) int {
	messages.SetLang("en") // drift and report switch to their --lang after parsing flags
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		usage(out)
		return 0
	}
	if args[0] == "--version" || args[0] == "version" {
		fmt.Fprintf(out, "%s %s\n", config.Name, meta.Version)
		return 0
	}
	for _, c := range commands {
		if c.name == args[0] {
			if err := config.SettingsError(); err != nil && !c.hidden { // before --lang is parsed: settings or LANG
				key := "settings_unreadable"
				if errors.Is(err, config.ErrSettingsTrailing) {
					key = "settings_trailing"
				}
				say(errw, py.Fill(messages.CliIn(config.Language(""), key), "path", config.SettingsPath(), "err", err.Error()))
			}
			return c.run(args[1:], out, errw)
		}
	}
	fmt.Fprintf(errw, "unknown command %q (see `%s --help`)\n", args[0], config.Name)
	return 2
}

func usage(w io.Writer) {
	fmt.Fprintf(w, "%s: occasional check-up of your AI coding agent logs (Claude Code, Codex, Antigravity CLI): mechanical cost leaks and intent drift.\n\n", meta.DisplayName)
	fmt.Fprintf(w, "usage: %s <command> [options]   (%s <command> -h for its options; %s --version)\n\ncommands:\n", config.Name, config.Name, config.Name)
	for _, c := range commands {
		if !c.hidden {
			fmt.Fprintf(w, "  %-18s %s\n", c.name, c.help)
		}
	}
}

// newFlags is a command's flag set: it says what is wrong with an option on errw.
func newFlags(name string, errw io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(errw)
	return fs
}

// helpRC: -h is a successful request for help (exit 0); a bad option is a usage error (exit 2).
func helpRC(err error) int {
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	return 2
}

func say(w io.Writer, s string) { fmt.Fprintln(w, py.ReplaceSurrogates(s, "�")) }
