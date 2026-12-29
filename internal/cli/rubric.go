package cli

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/assets"
	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/messages"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

func cmdRubric(args []string, out, errw io.Writer) int {
	fs := newFlags("rubric", errw)
	path := fs.String("rubric", "", "rubric file (default: the bundled rubric)")
	copyTo := fs.String("copy-to", "", "copy the rubric to this file for editing")
	force := fs.Bool("force", false, "with --copy-to: replace an existing file (it is backed up first)")
	if err := fs.Parse(args); err != nil {
		return helpRC(err)
	}
	p := drift.RubricPath(*path)
	if *copyTo != "" {
		if err := copyRubric(p, *copyTo, *force, out); err != nil {
			say(errw, err.Error())
			return 1
		}
		return 0
	}
	rb, err := drift.LoadRubric(p)
	if err != nil {
		say(errw, err.Error())
		return 1
	}
	say(out, py.Fill(messages.Cli["rubric_file"], "path", cmp.Or(p, "(bundled)"), "ver", rb.Version))
	v := rb.Settings.Value()
	for i, k := range v.O.Keys {
		say(out, "  "+k+": "+v.O.Vals[i].Get("name").S+" = "+v.O.Vals[i].Get("value").S)
	}
	return 0
}

// copyRubric copies the rubric file ("" = the bundled one) for editing; an existing copy is replaced only with force.
func copyRubric(from, to string, force bool, out io.Writer) error {
	b := assets.Rubric
	if from != "" {
		var err error
		if b, err = os.ReadFile(from); err != nil {
			return err
		}
	}
	if _, err := os.Lstat(to); err == nil {
		if !force {
			return errors.New(py.Fill(messages.Cli["rubric_exists"], "path", to))
		}
		bak, err := backupName(to, time.Now())
		if err != nil {
			return err
		}
		if err := os.Rename(to, bak); err != nil {
			return err
		}
		say(out, py.Fill(messages.Cli["rubric_backed_up"], "path", bak))
	}
	f, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err := cmp.Or(err, f.Close()); err != nil {
		return err
	}
	say(out, py.Fill(messages.Cli["rubric_copied"], "path", to))
	return nil
}

// backupName is the name a file is moved to before it is replaced: the time to the second, and a number after it
// when that name is taken (a second backup in the same second must not replace the first). It always ends: a name
// that cannot be looked up for another reason than not being there (too long, say) is returned as it is, so the
// rename that follows reports that error, and when 1000 names are all taken it is an error (no backup is replaced).
func backupName(p string, now time.Time) (string, error) {
	base := p + ".bak-" + now.Format("20060102-150405")
	for i := 1; i <= 1000; i++ {
		bak := base
		if i > 1 {
			bak = fmt.Sprintf("%s-%d", base, i)
		}
		if _, err := os.Lstat(bak); err != nil {
			return bak, nil // free, or an error the rename will say
		}
	}
	return "", fmt.Errorf("no free backup name for %s (%s-2 to -1000 are taken)", p, base)
}
