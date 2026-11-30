package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The committed Formula/ and bucket/ files are exactly what the generator writes for the release they name, from
// that release's published checksums (testdata/packaging/checksums-v<version>.txt, downloaded from the release and
// verified). The packages workflow commits the three files together, so this holds after each release.
func TestCommittedPackagesMatchTheRelease(t *testing.T) {
	mb, err := os.ReadFile(filepath.Join("..", "..", "bucket", "agent-leeway.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cur struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(mb, &cur); err != nil || cur.Version == "" {
		t.Fatalf("bucket/agent-leeway.json has no version: %v", err)
	}
	v := cur.Version
	sumsFile := "testdata/packaging/checksums-v" + v + ".txt"
	b, err := os.ReadFile(filepath.Join("..", "..", sumsFile))
	if err != nil {
		t.Fatalf("%v (the packages workflow commits it with the formula and the manifest)", err)
	}
	sums, err := ParseChecksums(string(b))
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{"Formula/agent-leeway.rb": Formula(v, sums), "bucket/agent-leeway.json": Manifest(v, sums)} {
		got, err := os.ReadFile(filepath.Join("..", "..", path))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != want {
			t.Errorf("%s differs from the generator output; run go run ./cmd/genpackages -version v%s -checksums %s", path, v, sumsFile)
		}
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(Manifest(v, sums)), &m); err != nil {
		t.Fatalf("manifest is not JSON: %v", err)
	}
	f := Formula(v, sums)
	for _, h := range sums {
		if !strings.Contains(f, h) && !strings.Contains(Manifest(v, sums), h) {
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
// the downloaded archives against checksums.txt and makes no commit when nothing changed (a re-run is a no-op).
func TestPackagesWorkflow(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "packages.yml"))
	if err != nil {
		t.Fatal(err)
	}
	w := string(b)
	for _, s := range []string{"types: [published]", "permissions: {}", "contents: write", "sha256sum -c checksums.txt", "go run ./cmd/genpackages",
		`git config user.name "github-actions[bot]"`, "41898282+github-actions[bot]@users.noreply.github.com", "if git diff --cached --quiet; then"} {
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
	ok := t.TempDir()
	said.Reset()
	if err := writePackages(ok, map[string]string{"Formula/agent-leeway.rb": "f"}, &said); err != nil || !strings.Contains(said.String(), "wrote") {
		t.Errorf("a good folder: err %v, said %q", err, said.String())
	}
	if b, _ := os.ReadFile(filepath.Join(ok, "Formula", "agent-leeway.rb")); string(b) != "f" {
		t.Errorf("not written: %q", b)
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

// The "wrote" lines come in the same order on every run.
func TestWriteOrder(t *testing.T) {
	files := map[string]string{"Formula/agent-leeway.rb": "f", "bucket/agent-leeway.json": "b", "a/x": "x", "z/y": "y"}
	var first string
	for i := 0; i < 30; i++ {
		root := t.TempDir()
		var said strings.Builder
		if err := writePackages(root, files, &said); err != nil {
			t.Fatal(err)
		}
		got := strings.ReplaceAll(said.String(), root, "")
		if i == 0 {
			first = got
		} else if got != first {
			t.Fatalf("run %d:\n%s\nfirst:\n%s", i+1, got, first)
		}
	}
}

// packages.yml verifies each archive's build provenance attestation, with the permission to read it.
func TestPackagesWorkflowVerifiesAttestations(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "packages.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if w := string(b); !strings.Contains(w, `gh attestation verify "$f" -R "$GITHUB_REPOSITORY"`) || !strings.Contains(w, "attestations: read") {
		t.Error("packages.yml does not verify the archives' attestations")
	}
}

// workflowStep is the run: | body of the step named name: its lines indented deeper than the step's "- name:".
func workflowStep(t *testing.T, w, name string) string {
	t.Helper()
	lines := strings.Split(w, "\n")
	for i, l := range lines {
		if strings.TrimSpace(l) != "- name: "+name {
			continue
		}
		indent := len(l) - len(strings.TrimLeft(l, " "))
		var body []string
		in := false
		for _, m := range lines[i+1:] {
			if strings.TrimSpace(m) != "" && len(m)-len(strings.TrimLeft(m, " ")) <= indent {
				break // the next step, or the end of the steps
			}
			if in {
				body = append(body, m)
			} else if strings.TrimSpace(m) == "run: |" {
				in = true
			}
		}
		if len(body) == 0 {
			t.Fatalf("step %q has no run: | body", name)
		}
		return strings.Join(body, "\n")
	}
	t.Fatalf("no step %q", name)
	return ""
}

// packages.yml refuses a tag older than the version bucket/agent-leeway.json already has (a run by hand for an old
// tag would take users back), lets the same and newer tags through, and stops when it cannot read the version.
func TestPackagesWorkflowRefusesOlderTag(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the step runs in bash on Linux")
	}
	b, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "packages.yml"))
	if err != nil {
		t.Fatal(err)
	}
	step := workflowStep(t, string(b), "refuse a tag older than the current files")
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "bucket"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("no jq here (the runner has it)")
	}
	bucket := filepath.Join(dir, "bucket", "agent-leeway.json")
	try := func(body, tag string, ok bool) {
		t.Helper()
		if err := os.WriteFile(bucket, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("bash", "-c", step)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "TAG="+tag)
		out, err := cmd.CombinedOutput()
		if (err == nil) != ok {
			t.Errorf("%q, %s: passed %v, want %v\n%s", body, tag, err == nil, ok, out)
		}
	}
	for tag, ok := range map[string]bool{"v0.1.13": false, "v0.1.9": false, "v0.2.0": true, "v0.2.1": true, "v0.10.0": true} {
		try("{\n    \"version\": \"0.2.0\",\n    \"x\": 1\n}\n", tag, ok)
	}
	// the version as the last key, on one line, or missing: read, or the step stops (never passes unchecked)
	try("{\"x\": 1, \"version\": \"0.2.0\"}", "v0.1.13", false)
	try("{\"x\": 1, \"version\": \"0.2.0\"}", "v0.2.1", true)
	try("{\"x\": 1}", "v0.2.1", false)
	try("not json", "v0.2.1", false)
}
