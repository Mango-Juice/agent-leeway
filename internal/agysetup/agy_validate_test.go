package agysetup

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// agyCase is one rules/ file (named name, "a.md" when empty) with the files beside the plugin's root.
type agyCase struct {
	label, name, text string
	extra             map[string]string
	link              string // name is a link to this file in rules/ (written from extra)
}

// agyCases are the format and size cases checked against agy's own checker: the table cases above, then shapes of
// frontmatter, keys and values, lines, includes and links around them.
func agyCases() []agyCase {
	var out []agyCase
	add := func(label, text string) { out = append(out, agyCase{label: label, text: text}) }
	for _, c := range formatSaid {
		add("said "+c.name, c.text)
	}
	for _, c := range formatNotSaid {
		add(c.name, c.text)
	}
	// frontmatter around a known trigger
	for _, c := range []struct{ n, t string }{
		{"description names trigger", fm("trigger: glob", "description: the trigger is glob", "globs: src/x.go")},
		{"odd description", fm("trigger: always_on", "description: a: b: [")},
		{"unknown key", fm("trigger: always_on", "colour: blue")},
		{"glob singular key", fm("trigger: glob", "glob: src/x.go")},
		{"empty frontmatter", "---\n---\nbody\n"},
		{"spaces before --- (always_on)", "  ---\ntrigger: always_on\n---\nbody\n"},
		{"blank lines before (always_on)", "\n\n---\ntrigger: always_on\n---\nbody\n"},
	} {
		add(c.n, c.t)
	}
	// key, value and line shapes
	rv := []struct{ n, t string }{
		{"no space after colon", fm("trigger:always_on")},
		{"no space after colon, bad", fm("trigger:alwaysOn")},
		{"space-only lines before", "  \n \n" + fm("trigger: always_on")},
		{"tab before ---", "\t---\ntrigger: always_on\n---\nb\n"},
		{"html comment before", "<!-- c -->\n" + fm("trigger: always_on")},
		{"double BOM", "\ufeff\ufeff" + fm("trigger: always_on")},
		{"BOM CRLF model_decision", "\ufeff---\r\ntrigger: model_decision\r\ndescription: d\r\n---\r\nb\r\n"},
		{"comment-only fm, commented trigger", fm("# trigger: always_on")},
		{"comment-only fm", fm("# c")},
		{"quoted + comment", fm(`trigger: "always_on" # c`)},
		{"tab comment", fm("trigger: always_on\t# c")},
		{"tab after colon", fm("trigger:\talways_on")},
		{"closing with text", "---\ntrigger: always_on\n--- x\nb\n"},
		{"closing ...", "---\ntrigger: always_on\n...\nb\n"},
		{"Manual", fm("trigger: Manual")},
		{"GLOB", fm("trigger: GLOB")},
		{"always-on hyphen", fm("trigger: always-on")},
		{"always on space", fm("trigger: always on")},
		{"always_on dot", fm("trigger: always_on.")},
		{"empty dq", fm(`trigger: ""`)},
		{"tilde null", fm("trigger: ~")},
		{"null", fm("trigger: null")},
		{"true", fm("trigger: true")},
		{"blank line then indented value", "---\ntrigger:\n\n  always_on\n---\nb\n"},
		{"two blank lines then indented manual", "---\ntrigger:\n\n\n  manual\n---\nb\n"},
		{"blank line, indented glob, globs", "---\ntrigger:\n\n  glob\nglobs: \"*.go\"\n---\nb\n"},
		{"comment line then indented value", "---\ntrigger:\n# c\n  always_on\n---\nb\n"},
		{"empty then next key", fm("trigger:", "description: d")},
		{"desc quoted names trigger, no trigger", fm(`description: "trigger: always_on"`)},
		{"only --- line", "---\n"},
		{"--- --- no newline", "---\n---"},
		{"fm no body no newline", "---\ntrigger: always_on\n---"},
		{"Trigger + trigger", fm("Trigger: manual", "trigger: always_on")},
		{"nbsp before value", fm("trigger:\u00a0always_on")},
		{"nbsp only line before", "\u00a0\n" + fm("trigger: always_on")},
		{"CR-only line ends", "---\rtrigger: always_on\r---\rb\r"},
		{"unquoted star glob", fm("trigger: glob", "globs: *.go")},
		{"bad trigger + unquoted star", fm("trigger: alwaysOn", "globs: *.go")},
		{"triggers plural", fm("triggers: always_on")},
		{"description block then no trigger", fm("description: |", "  text")},
		{"value with quotes inside", fm(`trigger: always"_on`)},
		{"frontmatter after heading", "# T\n" + fm("trigger: always_on")},
		{"fullwidth colon", fm("trigger： always_on")},
		{"zero width space key", fm("\u200btrigger: always_on")},
		{"dup keys other", fm("trigger: always_on", "description: a", "description: b")},
		{"bad yaml other line, bad trigger", fm("trigger: alwaysOn", "description: ]x")},
		{"bad yaml other line, good trigger", fm("trigger: always_on", "description: ]x")},
		{"bad trigger, tab-indented line", fm("trigger: alwaysOn", "\tdescription: d")},
		{"bad trigger then indented continuation", fm("trigger: always", "  _on")},
		{"bad trigger then indented comment", fm("trigger: alwaysOn", "  # c")},
		{"empty trigger then indented comment", fm("trigger:", "  # c")},
		{"value with trailing CR only line", "---\ntrigger: always_on\r\n---\nb\n"},
		{"closing ---\\t", "---\ntrigger: always_on\n---\t\nb\n"},
		{"opening --- with trailing tab", "---\t\ntrigger: always_on\n---\nb\n"},
		{"key with trailing tab before colon", fm("trigger\t: always_on")},
		{"description with colon then bad trigger", fm("description: a: b", "trigger: alwaysOn")},
		{"yaml directive", "%YAML 1.2\n---\ntrigger: always_on\n---\nb\n"},
		{"long fm line", fm("trigger: always_on", "description: "+strings.Repeat("x", 5000))},
		{"description with tab inside", fm("trigger: alwaysOn", "description: a\tb")},
		{"only comment and blank fm", fm("# c", "")},
		{"escaped key x74", fm(`"\x74rigger": manual`)},
		{"escaped key x67", fm(`"trig\x67er": glob`)},
		{"description - x", fm("trigger: always_on", "description: - x")},
		{"description }x", fm("trigger: always_on", "description: }x")},
		{"description ,x", fm("trigger: always_on", "description: ,x")},
		{"description ? x", fm("trigger: always_on", "description: ? x")},
		{"globs twice", fm("trigger: glob", "globs: a", "globs: b")},
	}
	for _, c := range rv {
		add("edge: "+c.n, c.t)
	}
	for _, n := range []string{"upper.MD", ".hidden.md", "Readme.md", "readme.md", "agents.md", "Agents.md", "CLAUDE.md", "a.md.md", "a b.md", ".md", "CHANGELOG.md", "LICENSE.md", "index.md"} {
		out = append(out, agyCase{label: "edge name: " + n, name: n, text: "# no frontmatter\n"})
	}
	out = append(out, agyCase{label: "edge: empty file", text: ""}, agyCase{label: "edge: spaces file", text: "  \n "})
	// size
	big := lines(260, 100)
	size := []struct {
		n, t  string
		extra map[string]string
	}{
		{"S body 24,000", on + lines(240, 100), nil},
		{"S body 24,001", on + lines(240, 100) + "x", nil},
		{"S body 24,002", on + lines(240, 100) + "xx", nil},
		{"S body 24,003", on + lines(240, 100) + "xx\n", nil},
		{"S body 24,003 no trailing nl", on + lines(240, 100) + "xxx", nil},
		{"S body leading blank lines 24,003", on + "\n\n\n" + lines(240, 100), nil},
		{"S body trailing blank lines", on + lines(240, 100) + "\n\n\n", nil},
		{"S trailing spaces lines", on + strings.Repeat(strings.Repeat("x", 95)+"    \n", 241), nil},
		{"S 26 KB", on + big, nil},
		{"S one 25,000-byte line", on + strings.Repeat("x", 25000), nil},
		{"S Korean 28,000 bytes", on + strings.Repeat("가나다라마바사아자\n", 1000), nil},
		{"S CRLF 24,200 bytes", on + strings.Repeat(strings.Repeat("x", 98)+"\r\n", 242), nil},
		{"S CRLF 26,000 bytes", on + strings.Repeat(strings.Repeat("x", 98)+"\r\n", 260), nil},
		{"S glob 26 KB", "---\ntrigger: glob\nglobs: src/x.go\n---\n" + big, nil},
		{"S manual 26k", "---\ntrigger: manual\n---\n" + big, nil},
		{"S model_decision 26k", "---\ntrigger: model_decision\ndescription: d\n---\n" + big, nil},
		{"S BOM 26 KB", "\ufeff" + on + big, nil},
		{"S yaml error, good trigger, 26 KB", "---\ntrigger: always_on\ndescription: ]x\n---\n" + big, nil},
		{"S key twice, 26 KB", "---\ntrigger: always_on\ndescription: a\ndescription: b\n---\n" + big, nil},
		{"S trigger:always_on, 26 KB", "---\ntrigger:always_on\n---\n" + big, nil},
		{"S 2,000 includes of an empty file", on + strings.Repeat("@[x](../e.md)\n", 2000), map[string]string{"e.md": ""}},
		{"S 2,000 includes of a 1-byte file", on + strings.Repeat("@[x](../e.md)\n", 2000), map[string]string{"e.md": "x"}},
		{"S 1,000 includes, space in path", on + strings.Repeat("@[some label](../my e.md)\n", 1000), map[string]string{"my e.md": ""}},
		{"S include 26 KB", on + "@[x](../inc.md)\n", map[string]string{"inc.md": big}},
		{"S self include 13k", on + "@[s](a.md)\n" + lines(130, 100), nil},
		{"S escaped include", on + strings.Repeat(`\@[x](../e.md)`+"\n", 1500) + lines(10, 100), map[string]string{"e.md": ""}},
		{"S double at include", on + strings.Repeat("@@[x](../e.md)\n", 1800), map[string]string{"e.md": ""}},
		{"S inline code include", on + strings.Repeat("`@[x](../e.md)`\n", 1500), map[string]string{"e.md": ""}},
		{"S html comment include", on + strings.Repeat("<!-- @[x](../e.md) -->\n", 1100), map[string]string{"e.md": ""}},
		{"S 51 includes", on + strings.Repeat("@[x](../e.md)\n", 51) + big, map[string]string{"e.md": ""}},
	}
	for _, c := range size {
		out = append(out, agyCase{label: c.n, text: c.t, extra: c.extra})
	}
	// include and link cases, and keys YAML reads as other than a string
	inc := func(n, body string, extra map[string]string) {
		out = append(out, agyCase{label: "include: " + n, text: body, extra: extra})
	}
	half := lines(130, 100)
	inc("S same include twice 13k", on+"@[x](../h.md)\n@[x](../h.md)\n", map[string]string{"h.md": half})
	inc("S include unclosed-fm 26k", on+"@[x](../u.md)\n", map[string]string{"u.md": "---\ntrigger: x\n" + big})
	inc("S include toml-fm 26k", on+"@[x](../t.md)\n", map[string]string{"t.md": "+++\na = 1\n+++\n" + big})
	inc("S word@ include", on+"see@[x](../inc.md)\n", map[string]string{"inc.md": big})
	inc("S dot-slash include", on+"@[x](./i.md)\n", map[string]string{"rules/i.md": big})
	inc("S include dir", on+"@[x](../d)\n", map[string]string{"d/": ""})
	inc("S include fm after blank", on+"\n@[x](../f.md)\n", map[string]string{"f.md": "\n---\na: b\n---\n" + lines(245, 100)})
	inc("S include CRLF fm", on+"@[x](../c.md)\n", map[string]string{"c.md": "---\r\na: b\r\n---\r\n" + lines(250, 100)})
	inc("S include empty label", on+"@[](../inc.md)\n", map[string]string{"inc.md": big})
	inc("S include in fm-like body", on+"---\n@[x](../inc.md)\n---\n", map[string]string{"inc.md": lines(250, 100)})
	inc("S include tab-indented", on+"\t@[x](../inc.md)\n", map[string]string{"inc.md": big})
	inc("S include in fm (desc)", "---\ntrigger: always_on\ndescription: see @[x](../inc.md)\n---\n@[x](../inc.md)\n", map[string]string{"inc.md": big})
	inc("S include of include of self", on+"@[x](../j.md)\n"+half, map[string]string{"j.md": "@[y](rules/a.md)\n" + lines(10, 100)})
	inc("S include with title", on+"@[A title](../inc.md \"t\")\n", map[string]string{"inc.md": big})
	inc("S include anchor", on+"@[x](../inc.md#part)\n", map[string]string{"inc.md": big})
	inc("S include nonutf8", on+"@[x](../n.md)\n", map[string]string{"n.md": "\xff\xfe" + lines(255, 100)})
	inc("S body 24,100 and an include", on+lines(241, 100)+"@[x](../inc.md)\n", map[string]string{"inc.md": "x\n"})
	out = append(out, agyCase{label: "edge: S AGENTS.md fm+24.1k", name: "AGENTS.md", text: on + lines(241, 100)})
	out = append(out, agyCase{label: "edge: symlink inside, no fm", name: "l.md", link: "real.md", extra: map[string]string{"rules/real.md": "# no frontmatter\n"}},
		agyCase{label: "edge: symlink to good file", name: "l.md", link: "real.md", extra: map[string]string{"rules/real.md": on + "b\n"}},
		agyCase{label: "edge: symlink to good 26k file", name: "l.md", link: "real.md", extra: map[string]string{"rules/real.md": on + big}})
	for _, k := range []string{"true", "false", "null", "yes", "on", "y", "n", "NO", "1", "0x1f", "description"} {
		out = append(out, agyCase{label: "key " + k + ", good trigger, 26k", text: "---\ntrigger: always_on\n" + k + ": x\n---\n" + big})
		out = append(out, agyCase{label: "key " + k + ", no trigger", text: fm(k + ": x")})
	}
	for _, v := range []string{"true", "null", "~", "1", "1.5", "0x1f", "2026-01-01", "yes", "no"} {
		out = append(out, agyCase{label: "description " + v + ", good trigger, 26k", text: "---\ntrigger: always_on\ndescription: " + v + "\n---\n" + big})
		out = append(out, agyCase{label: "globs " + v + ", glob, 26k", text: "---\ntrigger: glob\nglobs: " + v + "\n---\n" + big})
	}
	out = append(out, agyCase{label: "S AGENTS.md 26k", name: "AGENTS.md", text: big},
		agyCase{label: "S AGENTS.md 24,003", name: "AGENTS.md", text: lines(240, 100) + "xx\n"},
		agyCase{label: "S AGENTS.md CRLF 26k", name: "AGENTS.md", text: strings.Repeat(strings.Repeat("x", 98)+"\r\n", 260)})
	return out
}

// The verdicts side by side with agy's own checker, run locally only (LEEWAY_AGY_TESTS=1, agy on PATH): each case
// becomes the one rule of a plugin, checked with `agy plugin validate --json` in a temporary HOME (no conversation
// is made). Leeway may say less than agy, never more: a file it calls dropped must be one agy drops, a file it
// calls over must be one agy cuts. With LEEWAY_AGY_TABLE set to a file, the table is written there.
func TestAgyValidateAgrees(t *testing.T) {
	if os.Getenv("LEEWAY_AGY_TESTS") != "1" {
		t.Skip("set LEEWAY_AGY_TESTS=1 to check against agy plugin validate")
	}
	agy, err := exec.LookPath("agy")
	if err != nil {
		t.Skip("agy not on PATH")
	}
	home := t.TempDir()
	var b strings.Builder
	b.WriteString("| case | Leeway | agy plugin validate |\n|---|---|---|\n")
	more := 0
	for _, c := range agyCases() {
		name := c.name
		if name == "" {
			name = "a.md"
		}
		d := filepath.Join(t.TempDir(), "p")
		files := map[string]string{"plugin.json": `{"name":"p","version":"0.0.1","description":"t"}`, "rules/" + name: c.text}
		for k, v := range c.extra {
			files[k] = v
		}
		if c.link != "" {
			delete(files, "rules/"+name)
		}
		tree(files).write(t, d)
		if c.link != "" {
			if err := os.Symlink(c.link, filepath.Join(d, "rules", name)); err != nil {
				t.Skip(err)
			}
		}
		cmd := exec.Command(agy, "plugin", "validate", d, "--json")
		cmd.Env = append(os.Environ(), "HOME="+home)
		out, _ := cmd.Output()
		var v struct {
			Components struct{ Rules int } `json:"components"`
			Findings   []struct{ Severity, File, Message string }
		}
		if err := json.Unmarshal(out, &v); err != nil {
			t.Fatalf("%s: %v: %s", c.label, err, out)
		}
		agyDropped, cut := v.Components.Rules == 0, false
		for _, f := range v.Findings {
			if f.File == "rules/"+name && strings.Contains(f.Message, "is cut by") {
				cut = true
			}
		}
		// Leeway, as the report reads a workspace's .agents/rules/ (or AGENTS.md beside it)
		sc := &Scope{}
		r := &reader{}
		if name == "AGENTS.md" {
			r.instr(sc, filepath.Join(d, "rules"))
		} else {
			r.rules(sc, filepath.Join(d, "rules"), d)
		}
		l := "not judged"
		// only the case's own file: another file in rules/ (an included one) is its own row in agy's findings
		for _, x := range sc.Rules {
			if filepath.Base(x.Path) == name {
				l = map[bool]string{true: "dropped", false: "loaded"}[x.Dropped]
			}
		}
		for _, f := range sc.Files {
			if filepath.Base(f.Path) != name {
				continue
			}
			l += fmt.Sprintf(", %d bytes", f.Bytes)
			if f.Over() {
				l += " over"
			}
		}
		a := map[bool]string{true: "dropped", false: "loaded"}[agyDropped]
		if cut {
			a += ", cut"
		}
		fmt.Fprintf(&b, "| %s | %s | %s |\n", strings.ReplaceAll(c.label, "|", `\|`), l, a)
		if strings.HasPrefix(l, "dropped") && !agyDropped || strings.HasSuffix(l, "over") && !cut {
			more++
			t.Errorf("%s: Leeway says %q, agy %q", c.label, l, a)
		}
	}
	fmt.Fprintf(&b, "\nLeeway says more than agy: %d\n", more)
	if f := os.Getenv("LEEWAY_AGY_TABLE"); f != "" {
		_ = os.WriteFile(f, []byte(b.String()), 0o644)
	}
}
