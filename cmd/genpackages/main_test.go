package main

import (
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// read is a file of this repository.
func read(t *testing.T, path ...string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(append([]string{"..", ".."}, path...)...))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The committed Formula/ and bucket/ files are exactly what the generator writes for the release they name, from
// that release's published checksums (testdata/packaging/checksums-v<version>.txt, downloaded from the release and
// verified). The packages workflow commits the three files together, so this holds after each release.
func TestCommittedPackagesMatchTheRelease(t *testing.T) {
	const formula, manifest = "Formula/agent-leeway.rb", "bucket/agent-leeway.json"
	var cur struct{ Version string }
	if err := json.Unmarshal([]byte(read(t, manifest)), &cur); err != nil || cur.Version == "" {
		t.Fatalf("%s has no version: %v", manifest, err)
	}
	v := cur.Version
	sumsFile := "testdata/packaging/checksums-v" + v + ".txt" // the packages workflow commits it with the formula and the manifest
	sums, err := ParseChecksums(read(t, sumsFile))
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{formula: Formula(v, sums), manifest: Manifest(v, sums)} {
		if read(t, path) != want {
			t.Errorf("%s differs from the generator output; run go run ./cmd/genpackages -version v%s -checksums %s", path, v, sumsFile)
		}
	}
	for _, h := range sums {
		if !strings.Contains(Formula(v, sums)+Manifest(v, sums), h) {
			t.Errorf("hash %s used nowhere", h)
		}
	}
}

func TestChecksumsMustBeComplete(t *testing.T) {
	if _, err := ParseChecksums("b48017ccc107418fce85ddcb08a904a8dc9544fd094747b4e26fc5058a6c4786  agent-leeway_darwin_amd64.tar.gz\n"); err == nil {
		t.Error("missing archives must fail")
	}
	if _, err := ParseChecksums("nothex  agent-leeway_darwin_amd64.tar.gz\n"); err == nil {
		t.Error("a bad hash must fail")
	}
}

// packages.yml uses only the workflow's own token with contents: write, commits as github-actions[bot], checks
// the downloaded archives against checksums.txt and their build provenance attestations, and makes no commit when
// nothing changed (a re-run is a no-op).
func TestPackagesWorkflow(t *testing.T) {
	w := read(t, ".github", "workflows", "packages.yml")
	for _, s := range []string{"types: [published]", "permissions: {}", "contents: write", "sha256sum -c checksums.txt", "go run ./cmd/genpackages",
		`git config user.name "github-actions[bot]"`, "41898282+github-actions[bot]@users.noreply.github.com", "if git diff --cached --quiet; then",
		`gh attestation verify "$f" -R "$GITHUB_REPOSITORY"`, "attestations: read"} {
		if !strings.Contains(w, s) {
			t.Errorf("packages.yml lacks %q", s)
		}
	}
	if strings.Count(w, "permissions:") != 2 || strings.Contains(w, "id-token") || strings.Contains(w, "pull-requests") {
		t.Error("packages.yml asks for more permissions than contents: write")
	}
	if strings.Contains(strings.ReplaceAll(w, "github.token", ""), "secrets.") {
		t.Error("packages.yml must not use any secret besides the workflow's own token")
	}
}

// A file that cannot be written is an error, and nothing says it was written.
func TestWriteFailureIsAnError(t *testing.T) {
	root := filepath.Join(t.TempDir(), "notadir")
	if err := os.WriteFile(root, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	var said strings.Builder
	err := writePackages(root, map[string]string{"Formula/agent-leeway.rb": "f", "bucket/agent-leeway.json": "b"}, &said)
	if err == nil || strings.Contains(said.String(), "wrote") {
		t.Errorf("err %v, said %q", err, said.String())
	}
}

// Every file is written, and the "wrote" lines come in the same order on every run.
func TestWriteOrder(t *testing.T) {
	files := map[string]string{"Formula/agent-leeway.rb": "f", "bucket/agent-leeway.json": "b", "a/x": "x", "z/y": "y"}
	for range 30 {
		root := t.TempDir()
		var said strings.Builder
		if err := writePackages(root, files, &said); err != nil {
			t.Fatal(err)
		}
		if b, err := os.ReadFile(filepath.Join(root, "Formula", "agent-leeway.rb")); string(b) != "f" {
			t.Fatalf("not written: %q %v", b, err)
		}
		p := func(path string) string { return "wrote " + filepath.Join(root, path) + "\n" }
		if want := p("Formula/agent-leeway.rb") + p("a/x") + p("bucket/agent-leeway.json") + p("z/y"); said.String() != want {
			t.Fatalf("%s\nwant\n%s", said.String(), want)
		}
	}
}

// The package description names every tool Leeway reads and fits Homebrew's 80 characters.
func TestDescription(t *testing.T) {
	for _, w := range []string{"Claude Code", "Codex", "Antigravity CLI"} {
		if !strings.Contains(desc, w) {
			t.Errorf("desc lacks %s: %s", w, desc)
		}
	}
	if len(desc) > 80 {
		t.Errorf("desc is %d characters", len(desc))
	}
}

// workflowStep is the run: | body of the step named name: its lines indented deeper than the step's "- name:".
func workflowStep(t *testing.T, w, name string) string {
	t.Helper()
	lines := strings.Split(w, "\n")
	indent := func(l string) int { return len(l) - len(strings.TrimLeft(l, " ")) }
	at := slices.IndexFunc(lines, func(l string) bool { return strings.TrimSpace(l) == "- name: "+name })
	if at < 0 {
		t.Fatalf("no step %q", name)
	}
	step := lines[at+1:]
	if end := slices.IndexFunc(step, func(l string) bool { return strings.TrimSpace(l) != "" && indent(l) <= indent(lines[at]) }); end >= 0 {
		step = step[:end]
	}
	_, body, ok := strings.Cut(strings.Join(step, "\n"), "run: |\n")
	if !ok {
		t.Fatalf("step %q has no run: | body", name)
	}
	return body
}

// packages.yml refuses a tag older than the version bucket/agent-leeway.json already has (a run by hand for an old
// tag would take users back), lets the same and newer tags through, and stops when it cannot read the version.
func TestPackagesWorkflowRefusesOlderTag(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the step runs in bash on Linux")
	}
	step := workflowStep(t, read(t, ".github", "workflows", "packages.yml"), "refuse a tag older than the current files")
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("no jq here (the runner has it)")
	}
	const current = "{\n    \"version\": \"0.2.0\",\n    \"x\": 1\n}\n"
	for _, c := range []struct {
		manifest, tag string
		ok            bool
	}{
		{current, "v0.1.13", false}, {current, "v0.1.9", false}, {current, "v0.2.0", true}, {current, "v0.2.1", true}, {current, "v0.10.0", true},
		// the version as the last key, on one line, or missing: read, or the step stops (never passes unchecked)
		{`{"x": 1, "version": "0.2.0"}`, "v0.1.13", false}, {`{"x": 1, "version": "0.2.0"}`, "v0.2.1", true},
		{`{"x": 1}`, "v0.2.1", false}, {"not json", "v0.2.1", false},
	} {
		dir := t.TempDir()
		if err := writePackages(dir, map[string]string{"bucket/agent-leeway.json": c.manifest}, io.Discard); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("bash", "-c", step)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "TAG="+c.tag)
		if out, err := cmd.CombinedOutput(); (err == nil) != c.ok {
			t.Errorf("%q, %s: passed %v, want %v\n%s", c.manifest, c.tag, err == nil, c.ok, out)
		}
	}
}
