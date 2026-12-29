package cli

import (
	"flag"
	"fmt"
	"io"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/install"
)

func skillFlags(name string, errw io.Writer) (*flag.FlagSet, *bool, *bool, *bool) {
	fs := newFlags(name, errw)
	claude := fs.Bool("claude", false, "Claude Code: "+install.Targets()[0].Dir)
	codex := fs.Bool("codex", false, "Codex: "+install.Targets()[1].Dir)
	dry := fs.Bool("dry-run", false, "show what would change; change nothing")
	return fs, claude, codex, dry
}

func cmdInstallSkills(args []string, out, errw io.Writer) int {
	fs, claude, codex, dry := skillFlags("install-skills", errw)
	auto := fs.Bool("auto", false, "for the installers: every agent found here; exit 3 (not 1) when none is found")
	if err := fs.Parse(args); err != nil {
		return helpRC(err)
	}
	if *auto && (*claude || *codex) {
		fmt.Fprintln(errw, "--auto picks the agents itself; leave out --claude and --codex")
		return 2
	}
	targets := install.Pick(*claude, *codex)
	if len(targets) == 0 {
		all := install.Targets()
		msg := fmt.Sprintf("No Claude Code, Codex or Antigravity CLI found on this computer (no %s, %s or %s folder)", all[0].Root, all[1].Root, all[1].AlsoRoot)
		if *auto {
			fmt.Fprintf(out, "Skills: not added. %s.\n", msg)
			return 3 // the installers tell this apart from an error
		}
		fmt.Fprintf(errw, "%s; pass --claude or --codex to install anyway.\n", msg)
		return 1
	}
	log, err := install.Install(targets, *dry)
	if rc := sayDone(log, err, out, errw); rc != 0 {
		return rc
	}
	if !*dry && !*auto {
		fmt.Fprintf(out, "Ask your agent for a \"leeway report\" (or a leak check). Remove with `%s uninstall-skills`.\n", config.Name)
	}
	return 0
}

func cmdUninstallSkills(args []string, out, errw io.Writer) int {
	fs, claude, codex, dry := skillFlags("uninstall-skills", errw)
	if err := fs.Parse(args); err != nil {
		return helpRC(err)
	}
	targets := install.Targets()
	if *claude || *codex {
		targets = install.Pick(*claude, *codex)
	}
	log, err := install.Uninstall(targets, *dry)
	return sayDone(log, err, out, errw)
}

// sayDone prints what was done, and the error that stopped it; it returns the exit code.
func sayDone(log []string, err error, out, errw io.Writer) int {
	for _, l := range log {
		fmt.Fprintln(out, l)
	}
	if err != nil {
		fmt.Fprintln(errw, err)
		return 1
	}
	return 0
}
