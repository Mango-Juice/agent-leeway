package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/install"
)

func cmdWriteSkill(args []string, out, errw io.Writer) int {
	p := filepath.Join("skills", config.Name, "SKILL.md")
	if os.MkdirAll(filepath.Dir(p), 0o755) != nil || os.WriteFile(p, install.SkillFor(install.RepoCopy, ""), 0o644) != nil {
		fmt.Fprintln(errw, "could not write", p)
		return 1
	}
	fmt.Fprintln(out, "wrote", p)
	return 0
}

func cmdAgyHook(args []string, out, errw io.Writer) int {
	if len(args) != 1 {
		return 2
	}
	in, _ := io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
	out.Write(drift.AgyHook(args[0], in))
	return 0
}
