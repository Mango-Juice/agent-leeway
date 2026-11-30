// Package report builds the combined report: a Model of the numbers, and a Story that says what to show and in
// what order, rendered as a Markdown file, an HTML file and a terminal summary. Files are written locally; nothing is uploaded.
package report

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// Build renders the story as Markdown and HTML (the language is the model's).
func Build(s *Story) (md, html string) { return s.Markdown(), s.HTML() }

// Write saves both files as report-<local time>.md/.html (UTF-8, no BOM), readable only by the user (they
// quote the user's own prompts). An existing name gets a numeric suffix; nothing is overwritten and a link
// planted at the name is not followed. Each file is written whole to a temporary file first and then renamed onto
// its name, so a write that fails (a full disk) leaves neither a half-written report nor its temporary file.
func Write(mdText, htmlText, dir string, now time.Time) (string, string, error) {
	if dir == "" {
		dir = config.ReportDir()
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", "", err
	}
	tm, err := writeTemp(dir, mdText)
	if err != nil {
		return "", "", err
	}
	defer os.Remove(tm) // gone after the rename; still there when something failed
	th, err := writeTemp(dir, htmlText)
	if err != nil {
		return "", "", err
	}
	defer os.Remove(th)
	stem := now.Local().Format("report-2006-01-02T1504")
	for i := 1; i < 1000; i++ {
		name := stem
		if i > 1 {
			name = fmt.Sprintf("%s-%d", stem, i)
		}
		pm, ph := filepath.Join(dir, name+".md"), filepath.Join(dir, name+".html")
		// the names are claimed with empty files of our own (O_EXCL: nothing existing, no planted link), then the
		// written files are renamed over them (a rename replaces a name, it does not follow a link put there since)
		if err := claim(pm); os.IsExist(err) {
			continue
		} else if err != nil {
			return "", "", err
		}
		if err := claim(ph); os.IsExist(err) {
			os.Remove(pm)
			continue
		} else if err != nil {
			os.Remove(pm)
			return "", "", err
		}
		err := os.Rename(tm, pm)
		if err == nil {
			err = os.Rename(th, ph)
		}
		if err != nil {
			os.Remove(pm)
			os.Remove(ph)
			return "", "", err
		}
		return pm, ph, nil
	}
	return "", "", fmt.Errorf("too many reports named %s in %s", stem, dir)
}

// writeTemp writes text whole to a new private temporary file in dir; on a failure the file is removed.
func writeTemp(dir, text string) (string, error) {
	f, err := os.CreateTemp(dir, ".report-*.tmp") // mode 0600
	if err != nil {
		return "", err
	}
	_, err = f.WriteString(py.ReplaceSurrogates(text, "\uFFFD"))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// claim makes an empty private file at p, failing when anything is there.
func claim(p string) error {
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	return f.Close()
}
