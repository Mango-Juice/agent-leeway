package pipeline

import (
	"cmp"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/logs"

	"golang.org/x/text/unicode/norm"
)

var mainRepos sync.Map // folder -> mainRepo

// mainRepo is the top folder of the main git repository a folder belongs to, or "". Read-only git call.
func mainRepo(cwd string) string {
	if v, ok := mainRepos.Load(cwd); ok {
		return v.(string)
	}
	top := findMainRepo(cwd)
	mainRepos.Store(cwd, top)
	return top
}

func findMainRepo(cwd string) string {
	if fi, err := os.Stat(cwd); err != nil || !fi.IsDir() {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", "-C", cwd, "rev-parse", "--show-toplevel", "--git-common-dir").Output()
	if err != nil {
		return ""
	}
	top, common, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	if common = strings.TrimSpace(common); !filepath.IsAbs(common) {
		common = filepath.Join(cwd, common)
	}
	if r, err := filepath.EvalSymlinks(common); err == nil {
		common = r
	}
	if filepath.Base(common) == ".git" {
		top = filepath.Dir(common)
	}
	if home := config.Home(); top == home || top == filepath.Dir(home) { // a repo spanning the home folder says nothing
		return ""
	}
	return top
}

// projectDir is the folder a thread's project is named by: its working folder, else (agy) the stored workspace.
func projectDir(x logs.Thread) logs.NS {
	if !x.Cwd.Truthy() && x.Workspace.Truthy() {
		return x.Workspace
	}
	return x.Cwd
}

// ProjectOf names a session's project: the main git repository folder name, else the folder name (NFC).
func ProjectOf(cwd logs.NS) string {
	if !cwd.Truthy() {
		return "unknown"
	}
	name := strings.TrimRight(cmp.Or(mainRepo(cwd.S), cwd.S), "/")
	name = name[strings.LastIndexAny(name, `/\`)+1:] // a path found in logs may come from another OS: both separators
	return norm.NFC.String(cmp.Or(name, cwd.S))
}
