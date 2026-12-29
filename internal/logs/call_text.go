package logs

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/py"

	"golang.org/x/text/unicode/norm"
)

// argText is a tool call's input as text: the string leaves of a JSON value (a string holding JSON decoded too).
func argText(v py.Value) string {
	var out []string
	var walk func(v py.Value, depth int)
	walk = func(v py.Value, depth int) {
		switch v.K {
		case py.Str:
			if t := strings.TrimSpace(v.S); depth < 4 && (strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[")) {
				if j, err := py.Loads(t); err == nil && (j.K == py.Obj || j.K == py.Arr) {
					walk(j, depth+1)
					return
				}
			}
			out = append(out, v.S)
		case py.Arr:
			for _, x := range v.A {
				walk(x, depth)
			}
		case py.Obj:
			for _, k := range v.O.Keys {
				walk(v.Get(k), depth)
			}
		}
	}
	walk(v, 0)
	return strings.Join(out, "\n")
}

// argTextRaw decodes a call's raw input: JSON when it parses, else code (a JavaScript-escaped script).
func argTextRaw(raw string) string {
	if j, err := py.Loads(raw); err == nil {
		return argText(j)
	}
	if u := jsUnescape(raw); u != raw {
		return raw + "\n" + u // also as written: a raw patch's C:\…\notes is a folder, not "\n"
	}
	return raw
}

// jsUnescape undoes a script's string escapes (\\, \", \/, \n, \t, \uXXXX), as its strings run.
func jsUnescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 >= len(s) {
			b.WriteByte(s[i])
			continue
		}
		switch c := s[i+1]; c {
		case '\\', '"', '/', '\'':
			b.WriteByte(c)
			i++
		case 'n', 't', 'r':
			b.WriteByte('\n')
			i++
		case 'u':
			if i+6 <= len(s) {
				if r, err := strconv.ParseUint(s[i+2:i+6], 16, 32); err == nil {
					b.WriteRune(rune(r))
					i += 5
					continue
				}
			}
			b.WriteByte(s[i])
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// runDirs are the folders a JSON tool input says its call runs in (workdir, cwd, working_directory).
func runDirs(v py.Value) []string {
	if v.K == py.Str {
		j, err := py.Loads(v.S)
		if err != nil {
			return nil
		}
		v = j
	}
	if v.K != py.Obj {
		return nil
	}
	var out []string
	for _, k := range []string{"workdir", "cwd", "working_directory", "workingDirectory"} {
		if x := v.Get(k); x.K == py.Str && x.S != "" {
			out = append(out, x.S)
		}
	}
	return out
}

var (
	cxURLEsc  = strings.NewReplacer("%2F", "/", "%2f", "/", "%5C", `\`, "%5c", `\`, "%20", cxSpace, `\u002f`, "/", `\u002F`, "/", `\u005c`, `\`, `\u005C`, `\`)
	cxHomeEsc = strings.NewReplacer("${home}", "~", "$home", "~", "%userprofile%", "~", "$env:userprofile", "~",
		"${codex_home}", "$codex_home", "%codex_home%", "$codex_home", "$env:codex_home", "$codex_home")
	cxSlashes = regexp.MustCompile(`/{2,}`)
)

// cxSpace stands for a space written inside a path ("\ ", %20), so the path stays one token; it is a space again
// in the keys.
const cxSpace = "\x1f"

// normArg is the one normalization before matching, in order: URL escapes (and a \u002f left in decoded text),
// a shell-escaped space, backslashes to slashes, runs of slashes to one, case (Windows paths), home notations.
func normArg(s string) string {
	s = norm.NFC.String(s) // macOS writes names decomposed (NFD)
	s = cxURLEsc.Replace(s)
	s = strings.ReplaceAll(s, `\ `, cxSpace)
	s = strings.ReplaceAll(s, `\`, "/")
	s = cxSlashes.ReplaceAllString(s, "/")
	s = strings.ToLower(s)
	return cxHomeEsc.Replace(s)
}

// cleanTok is a path token without "." parts and trailing punctuation, and whether it is absolute (from the root,
// a drive, home or $CODEX_HOME).
func cleanTok(tok string) (string, bool) {
	clean := strings.TrimRight(strings.Join(pathParts(strings.ReplaceAll(tok, cxSpace, " ")), "/"), "/.:,;")
	abs := clean == "~" || clean == "$codex_home" || strings.HasPrefix(clean, "/") || strings.HasPrefix(clean, "~/") ||
		strings.HasPrefix(clean, "$codex_home/") || (len(clean) > 2 && clean[1] == ':' && clean[2] == '/')
	return clean, abs
}

// pathParts are a path's parts without the "." ones.
func pathParts(p string) []string {
	return slices.DeleteFunc(strings.Split(p, "/"), func(part string) bool { return part == "." })
}

// pctDecode undoes a file URL's percent escapes (%XX; a malformed one is kept as written), as normArg would see
// the path: NFC, lower case, a space as cxSpace, a backslash as a slash.
func pctDecode(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	var b []byte
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			if v, err := strconv.ParseUint(s[i+1:i+3], 16, 8); err == nil {
				b = append(b, byte(v))
				i += 2
				continue
			}
		}
		b = append(b, s[i])
	}
	d := strings.ToLower(norm.NFC.String(string(b)))
	d = strings.ReplaceAll(strings.ReplaceAll(d, " ", cxSpace), `\`, "/")
	return cxSlashes.ReplaceAllString(d, "/")
}

// fileURLPath is the path of a normalized file URL (file:///C:/… is C:/…).
func fileURLPath(u string) string {
	p := strings.TrimPrefix(pctDecode(strings.TrimPrefix(u, "file:")), "/localhost")
	if len(p) > 3 && p[0] == '/' && p[2] == ':' && p[3] == '/' {
		p = p[1:]
	}
	return p
}
