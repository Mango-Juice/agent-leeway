package cli

import (
	"cmp"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/messages"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

func cmdPrivacy(args []string, out, errw io.Writer) int {
	fs := newFlags("privacy", errw)
	var o logOpts
	addLogDirs(fs, &o)
	fs.StringVar(&o.lang, "lang", "", "language: en or ko (default: settings.json \"language\", then LC_ALL / LANG, then en)")
	if err := fs.Parse(args); err != nil {
		return helpRC(err)
	}
	if !config.ValidLanguage(o.lang) {
		fmt.Fprintf(errw, "--lang must be en or ko, not %q\n", o.lang)
		return 2
	}
	messages.SetLang(config.Language(o.lang)) // like the other commands: the flag, settings.json, then the system language
	claude, _, codexDirs := o.dirs()
	agyRead := len(o.agy()) > 0
	agy := o.agyChosen()
	switch {
	case agyRead && agy != "":
	case agyRead:
		homes := slices.DeleteFunc(config.AgyOrcaDirs(), func(d string) bool { return filepath.Base(d) != "brain" }) // not the root, given when it cannot be listed
		agy = py.Fill(messages.Cli["privacy_agy_places"], "dir", config.AgyStandardDir(), "orca", config.AgyOrcaPattern(), "n", len(homes))
	default:
		agy = py.Fill(messages.Cli["privacy_agy_off"], "dir", config.AgyStandardDir(), "orca", config.AgyOrcaPattern())
	}
	say(out, privacyLine(agyRead)) // with the agy logs read, it says where agy sessions are judged
	prices := config.Prices()
	say(out, py.Fill(messages.Cli["privacy_details"], "prices", cmp.Or(prices.Path, "built in, read "+prices.Read)))
	say(out, py.Fill(messages.Cli["privacy_paths"], "cache", config.CacheDir(), "reports", config.ReportDir(),
		"settings", config.SettingsPath(), "claude", claude, "codex", strings.Join(codexDirs, ", "), "agy", agy,
		"agyjudge", drift.AgyJudgeDirIn(config.CacheDir()), "agyhook", drift.AgyHookLog(drift.AgyJudgeDirIn(config.CacheDir())),
		"agylog", drift.AgyJudgeLogIn(config.CacheDir())))
	return 0
}
