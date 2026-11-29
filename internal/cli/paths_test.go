package cli

import (
	"encoding/json"
	"sort"
	"strings"
	"testing"
)

// scrubPaths replaces each path in s by its token (pairs: path, token, path, token, ...) in every form a command
// prints a path in, on any system: as it is, with forward slashes, and JSON-escaped (in --json a Windows path's
// backslashes are doubled). Longer forms go first, so a path that starts another one is not cut into it.
func scrubPaths(s string, pairs ...string) string {
	type form struct{ text, token string }
	var forms []form
	for i := 0; i+1 < len(pairs); i += 2 {
		p, tok := pairs[i], pairs[i+1]
		if p == "" {
			continue
		}
		for _, v := range []string{p, strings.ReplaceAll(p, `\`, "/")} {
			forms = append(forms, form{v, tok})
			if b, err := json.Marshal(v); err == nil {
				forms = append(forms, form{strings.Trim(string(b), `"`), tok})
			}
		}
	}
	sort.SliceStable(forms, func(a, b int) bool { return len(forms[a].text) > len(forms[b].text) })
	for _, f := range forms {
		s = strings.ReplaceAll(s, f.text, f.token)
	}
	return s
}

// The path helper on Windows-shaped and POSIX paths, so it is checked on every system.
func TestScrubPaths(t *testing.T) {
	win := `C:\Users\RUNNER~1\AppData\Local\Temp\TestX1\001\order\en\x`
	winLong := win + "x"
	for _, c := range []struct{ in, want string }{
		{`"markdown": "C:\\Users\\RUNNER~1\\AppData\\Local\\Temp\\TestX1\\001\\order\\en\\x\\report-1.md",`, `"markdown": "<dir>\\report-1.md",`},
		{`Report: C:\Users\RUNNER~1\AppData\Local\Temp\TestX1\001\order\en\x\report-1.md`, `Report: <dir>\report-1.md`},
		{`file:///C:/Users/RUNNER~1/AppData/Local/Temp/TestX1/001/order/en/x/report-1.html`, `file:///<dir>/report-1.html`},
		{`"C:\\Users\\RUNNER~1\\AppData\\Local\\Temp\\TestX1\\001\\order\\en\\xx\\r.md"`, `"<long>\\r.md"`},
		{`/tmp/a b/c/x/report.md and "/tmp/a b/c/x/r.json"`, `<p>/report.md and "<p>/r.json"`},
	} {
		if got := scrubPaths(c.in, win, "<dir>", winLong, "<long>", "/tmp/a b/c/x", "<p>"); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.in, got, c.want)
		}
	}
}
