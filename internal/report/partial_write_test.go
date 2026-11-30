//go:build unix

package report

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A report that cannot be written whole (here the file size limit stops the HTML half way, as a full disk would)
// leaves no .md or .html behind, finished or not, and no temporary file. The write runs in a child test process,
// as the limit is per process and the other report tests run in parallel.
func TestFailedReportLeavesNoFile(t *testing.T) {
	if d := os.Getenv("LEEWAY_PARTIAL_DIR"); d != "" {
		lim := syscall.Rlimit{Cur: 4096, Max: 4096}
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &lim); err != nil {
			t.Skip("no file size limit here:", err)
		}
		_, _, err := Write("# r", strings.Repeat("<p>r</p>", 4096), d, time.Date(2026, 1, 20, 0, 0, 0, 0, time.UTC))
		if err == nil {
			t.Fatal("a write past the file size limit did not fail")
		}
		return
	}
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestFailedReportLeavesNoFile$", "-test.count=1")
	cmd.Env = append(os.Environ(), "LEEWAY_PARTIAL_DIR="+dir)
	if out, err := cmd.CombinedOutput(); err != nil || strings.Contains(string(out), "SKIP") {
		t.Fatalf("child: %v\n%s", err, out)
	}
	left, _ := filepath.Glob(filepath.Join(dir, "*"))
	hidden, _ := filepath.Glob(filepath.Join(dir, ".*"))
	if left = append(left, hidden...); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
}
