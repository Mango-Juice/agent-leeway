package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/config"
)

// A prices.json that cannot be read is said in the user's language, the built-in table used. The table is read
// once per process, so each run is a child process.
func TestPricesWarningInLanguage(t *testing.T) {
	fixtureEnv(t)
	p := config.PricesPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	exe, _ := os.Executable()
	for lang, want := range map[string]string{"en_US.UTF-8": "Warning: " + p + " could not be read (", "ko_KR.UTF-8": "경고: " + p + "를 읽지 못했습니다("} {
		c := exec.Command(exe)
		c.Env = append(os.Environ(), "LEEWAY_CLI_ARGS=prices", "LC_ALL="+lang, "LEEWAY_FAKE_MODE=")
		var out, errs bytes.Buffer
		c.Stdout, c.Stderr = &out, &errs
		if err := c.Run(); err != nil || !strings.Contains(errs.String(), want) || !strings.Contains(out.String(), "Price table (built in)") {
			t.Errorf("%s: %v\n%s", lang, err, errs.String())
		}
	}
}
