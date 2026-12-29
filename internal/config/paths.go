package config

import (
	"cmp"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
)

// Home is the user's home folder (%USERPROFILE% on Windows).
func Home() string {
	h, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	return h
}

// dirOf is the folder an environment variable names, else the parts joined.
func dirOf(env string, parts ...string) string {
	return cmp.Or(os.Getenv(env), filepath.Join(parts...))
}

// IsDir says there is a folder at p.
func IsDir(p string) bool { fi, err := os.Stat(p); return err == nil && fi.IsDir() }

// LinksWithin says p, its links followed, is base or inside it.
func LinksWithin(p, base string) bool {
	real, err := filepath.EvalSymlinks(p)
	realBase, err2 := filepath.EvalSymlinks(base)
	if err != nil || err2 != nil {
		return false
	}
	rel, err := filepath.Rel(realBase, real)
	return err == nil && filepath.IsLocal(rel)
}

// ClaudeConfigDir is $CLAUDE_CONFIG_DIR or <home>/.claude.
func ClaudeConfigDir() string { return dirOf("CLAUDE_CONFIG_DIR", Home(), ".claude") }

// CodexHome is $CODEX_HOME or <home>/.codex.
func CodexHome() string { return dirOf("CODEX_HOME", Home(), ".codex") }

// ClaudeDir is where Claude Code transcripts are read from.
func ClaudeDir() string { return dirOf("LEEWAY_CLAUDE_DIR", ClaudeConfigDir(), "projects") }

// CodexDir is where Codex rollouts are read from (sessions).
func CodexDir() string { return dirOf("LEEWAY_CODEX_DIR", CodexHome(), "sessions") }

// AgyStandardDir is the folder agy saves its conversations in: <home>/.gemini/antigravity-cli/brain.
func AgyStandardDir() string {
	return filepath.Join(Home(), ".gemini", "antigravity-cli", "brain")
}

// agyOrcaRoot is the folder holding the agy homes of the Orca app, one per chat: agy-sessions in Orca's data folder,
// which is "orca" in the user's settings folder. The macOS place was seen on a real computer; the Windows and Linux
// ones follow from the app's code (it uses Electron's default data folder there).
func agyOrcaRoot() string {
	d, err := os.UserConfigDir()
	if err != nil {
		d = filepath.Join(Home(), ".config")
	}
	return filepath.Join(d, "orca", "agy-sessions")
}

// AgyOrcaPattern names the conversation folders of Orca's agy homes in one line, "*" standing for a home's name.
func AgyOrcaPattern() string { return filepath.Join(agyOrcaRoot(), "*", "brain") }

var agyOrcaHomeRE = regexp.MustCompile(`^[0-9a-f]{32}$`)

// IsAgyOrcaDir says whether dir is one AgyOrcaDirs can give.
func IsAgyOrcaDir(dir string) bool {
	home, root := filepath.Dir(dir), agyOrcaRoot()
	return dir == root || filepath.Base(dir) == "brain" && filepath.Dir(home) == root && agyOrcaHomeRE.MatchString(filepath.Base(home))
}

// AgyOrcaDirs are the conversation folders of Orca's agy homes, sorted: exactly <root>/<32 hex digits>/brain, looked
// up at that one depth; nothing else in a home is listed or opened. What is there but cannot be looked at is included
// (a home's folder, or the root itself when it cannot be listed), so that reading it says why.
func AgyOrcaDirs() []string {
	root := agyOrcaRoot()
	ents, err := os.ReadDir(root)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return []string{root}
	}
	var out []string
	for _, e := range ents {
		d := filepath.Join(root, e.Name(), "brain")
		if !IsAgyOrcaDir(d) || e.Type().IsRegular() {
			continue
		}
		if fi, err := os.Stat(d); err == nil && fi.IsDir() || err != nil && !errors.Is(err, fs.ErrNotExist) {
			out = append(out, d)
		}
	}
	return out
}

// AgyDefaultDirs are the Antigravity CLI conversation folders read when none is chosen: the standard one when it is
// there, and those of Orca's agy homes.
func AgyDefaultDirs() []string {
	var out []string
	if IsDir(AgyStandardDir()) {
		out = append(out, AgyStandardDir())
	}
	return append(out, AgyOrcaDirs()...)
}

// CacheDir is the local cache (never sent anywhere).
func CacheDir() string {
	return userDir("LEEWAY_CACHE", os.UserCacheDir, "XDG_CACHE_HOME", ".cache") // %LocalAppData% on Windows
}

// userDir is Leeway's folder of one kind: the one env names, else inside the system's on Windows, else inside the one
// xdg names or home's.
func userDir(env string, windows func() (string, error), xdg, inHome string) string {
	if v := os.Getenv(env); v != "" {
		return v
	}
	if runtime.GOOS == "windows" {
		if d, err := windows(); err == nil {
			return filepath.Join(d, Name)
		}
	}
	return filepath.Join(dirOf(xdg, Home(), inHome), Name)
}

// ReportDir is where report files are written.
func ReportDir() string { return dirOf("LEEWAY_REPORTS", CacheDir(), "reports") }

// ConfigDir holds settings.json.
func ConfigDir() string {
	return userDir("LEEWAY_CONFIG", os.UserConfigDir, "XDG_CONFIG_HOME", ".config") // %AppData% on Windows
}
