package cli

import (
	"fmt"
	"io"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/leak"
)

func cmdIdle(args []string, out, errw io.Writer) int {
	fs := newFlags("idle", errw)
	var o logOpts
	addLogDirs(fs, &o)
	days := fs.Int("days", 3, "look at sessions used in the last N days")
	if err := fs.Parse(args); err != nil {
		return helpRC(err)
	}
	if *days <= 0 || *days > 3650 {
		fmt.Fprintln(errw, "--days must be between 1 and 3650")
		return 2
	}
	claude, codex, _ := o.dirs()
	say(out, leak.IdleReport(claude, codex, *days, config.Now()))
	return 0
}
