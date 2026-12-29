# Development

Leeway (`agent-leeway`) is a single Go program. This page covers the layout, building, testing, and changing the judging models or rules.

## Layout

```
cmd/agent-leeway/        main (embeds time zone data)
cmd/genpackages/         writes the Homebrew formula and the Scoop manifest
internal/logs/           log discovery, streaming line reader (any line length, in-process zstd), Claude Code and
                         Codex parsers, per-file cache keyed by size and modification time
internal/pipeline/       sessions and prices, per-response waste, origin (direct vs automation), cache-rewrite table
internal/leak/           leak check, text and JSON output, compare, idle
internal/drift/          rubric, renderer, selection, estimate, CLI preflight, providers, concurrent judging,
                         grouping, summary
internal/proc/           child process trees: process group on Unix, job object on Windows
internal/report/         Markdown and HTML report
internal/advice/         advice catalogue: what to do about each finding, with sources
internal/agysetup/       size and state of the Antigravity CLI rule files, for "Your setup"
internal/secrets/        masks credentials in text shown to people
internal/config/         prices, paths and settings files
internal/install/        skill install and uninstall
internal/licenses/       builds THIRD_PARTY_LICENSES.txt
internal/cli/            commands
internal/assets/         embedded rubric (v2.2) and SKILL.md template
internal/messages/       all user-facing text
internal/meta/           name, version and every release location
internal/py/             reproductions of the Python behaviors the outputs depend on (see "Test")
internal/testfake/       stand-in judge and stored outputs used by tests (no model calls)
skills/agent-leeway/     the published skill (a test keeps it equal to the embedded template)
site/                    builds the example report site from made-up sessions
install/                 install.sh (macOS, Linux) and install.ps1 (Windows)
testdata/                synthetic logs, canned judge answers, stored outputs
.github/workflows/       ci, release, packages (Homebrew, Scoop) and pages (example site)
```

**Dependencies outside the Go standard library**

| Module | Used for |
|---|---|
| `github.com/klauspost/compress` (zstd) | Reading Codex's compressed `*.jsonl.zst` logs. Pure Go, no cgo |
| `golang.org/x/text` (unicode/norm) | NFC normalization of project names (macOS paths can be NFD) |
| `golang.org/x/sys` (windows) | Job objects, so a timeout or cancel ends a judge CLI and everything it started |

Licenses are listed in [NOTICE.md](../NOTICE.md).

## Build

```sh
go build -o agent-leeway ./cmd/agent-leeway
./agent-leeway --version
```

- Requires Go 1.27.4 or newer, as pinned in `go.mod`.
- Release builds use `CGO_ENABLED=0` and `-trimpath`, for darwin, linux and windows on amd64 and arm64. All six targets cross-compile from one machine.
- The version comes in at link time: `-ldflags "-X github.com/Mango-Juice/agent-leeway/internal/meta.Version=0.1.0"`. Release builds take it from the tag (GoReleaser drops the leading `v`), so a v0.1.0 build prints `agent-leeway 0.1.0`. A build without the flag prints `0.1.0-dev`.

**Release location.** The repository is `github.com/Mango-Juice/agent-leeway`, which is also the Go module path. The account name is kept in three places:
- `internal/meta/meta.go`
- the install scripts; a test fails if they disagree with `internal/meta`
- `.goreleaser.yaml`

**Releases**
1. In `CHANGELOG.md`, rename `[Unreleased]` to the version with its date and commit it.
2. Push a `v*` tag. `release.yml` runs the tests, builds the six archives and `checksums.txt` into a **draft** GitHub Release and attests the build provenance of every archive.
3. Read the draft and publish it by hand. That starts `packages.yml`, which commits the new Homebrew formula and Scoop manifest, and `pages.yml`, which rebuilds the example site.

**Environment variables for testing and development**

| Variable | Used by | Effect |
|---|---|---|
| `LEEWAY_RELEASE_BASE` | `install.sh`, `install.ps1` | Download the archive and `checksums.txt` from this URL instead of GitHub Releases. The install tests point it at a local release |
| `LEEWAY_VERSION` | install scripts | Install this tag instead of the latest release |
| `LEEWAY_INSTALL_DIR` | install scripts | Install into this folder |
| `LEEWAY_RELEASE_API` | `self-update --check` | Ask this URL for the latest release instead of the GitHub API |
| `LEEWAY_JUDGE_CMD` | `drift` | Replace the judge CLIs with a local program (the tests' fake judge). `drift` warns when it is set |
| `LEEWAY_CLAUDE_DIR`, `LEEWAY_CODEX_DIR` | all log readers | Read logs from these folders |

## Test

```sh
go vet ./...
go test ./...
```

- **No test calls a model.** Judges are stand-ins (`internal/testfake`), installed as fake `claude`, `codex` and `agy` executables in a PATH folder whose name contains a space. `TestProbeRealCLIs` makes one real call per CLI and runs only on request.
- **The install scripts.** `install.sh` is tested against a local fake release. `install.ps1` is tested on the Windows runners by `.github/scripts/test-install-ps1.ps1`, under Windows PowerShell 5.1 and PowerShell 7.
- **CI** runs vet and tests on Linux, macOS and Windows (x64 and arm64), runs the `install.ps1` test, builds the example site and cross-builds all six targets.

**Fixtures** (`testdata/`) are fully synthetic. They contain no real session:
- `logs/`: Claude Code, Codex and Antigravity CLI logs in several languages, including compressed Codex files.
- `judge/`, `judge-ko/`: canned judge answers.
- `expected-go/`: the outputs the tests compare with, computed with a fixed clock (2026-01-20T00:00Z) in the time zone Asia/Seoul and with the current prices: transcripts, estimates, results and reports. `go test ./internal/leak ./internal/drift ./internal/cli -update` rewrites them; the report's are written by the `cli` tests. Read the diff before you commit it: an amount that is wrong would be stored as expected. The rules for wasted money are also checked by hand-made sums in `internal/pipeline/waste_test.go`.
- `rule-cases/`, `false-completion/`, `grouping-check/`: the sets a new judging model or new rules are run on; each has a README.
- `rubric-v2.1-b636272b.md` is the rubric file v2.1 exactly as validated; `rubric-v2.1-cf92779d.md` is the one bundled with 0.1.0 to 0.3.0, for the tests of an old copy in use.

The program was ported from a Python research implementation that is not in this repository. `internal/py` reproduces the Python behaviors the outputs depend on: string length in code points, `json.dumps`, `repr` and `str.format` spellings, Python's and numpy's rounding, Unicode `\s` and `\d`, and `errors='replace'` decoding.

## Judging models

`internal/assets/judges.json` lists, per tool, the preferred model families (with an exact id pattern that excludes tier variants) and the exact versions that passed our fixed test set. It is edited by hand; the program never fetches it.

**When a new model version appears in a supported CLI:**
1. Run the fixed test set with it: the planted-truth set of the grouping check (`testdata/grouping-check`), the false-completion set (`testdata/false-completion`, 40 made-up sessions as Claude Code and as Codex logs; its README says how to run and count it) and the public validation subset described in [validation.md](validation.md), with `--model <tool>=<new id>`. A pass over the validation subset cost about $7 at list prices in the last recheck; the grouping check adds one grouping call per tool.
2. If it meets the pass bars in validation.md, add it to `checked` in `judges.json` with the date, the version of the rules it passed with (`rules`) and where the result is written down, and add one line to validation.md. For Claude, set `judge_models` in `prices.json` to the same version (a test compares the two).
   Leave `StoredJudgeModels` (`internal/config/prices.go`) alone: it says what the short keys in stored results stand for (`claude:opus` is Opus 5.5 for good), and a newer version is stored under its full id. Do not carry `measured_judge_usd_per_session` over to a new version; add a row when it has been measured.
3. Release checklist: check `codex debug models` and the Claude Code model docs for new versions of the preferred families before each release, and run step 1 for any new one.

**Diagnostics.** `drift --debug-log` (or `LEEWAY_DEBUG=1`) writes `<cache>/debug/judge-<time>.log`: per judge call the CLI and its version, the arguments, exit status, stderr (masked) and the event types and error messages of its output, never the prompt, the session or the answer.

## Changing the rules

The version id of the rules is a hash of the whole rubric file and `TaskRevision` (`internal/drift/prompt.go`), so every edit of either gives a new one.
1. Edit `internal/assets/rubric.md`, copy it to `docs/rubric.md`, and raise `TaskRevision` when `const Task` or the transcript changes. The names and values of S1–S10 are part of each stored result's settings: a reworded row makes every stored judgment count as made with other settings.
2. Run `testdata/rule-cases` (44 made-up sessions, mistakes and counter-cases for each rule; its README says how to count) and `testdata/false-completion` with the judging model, then the public validation subset.
3. Decide which stored judgments still count, set `CurrentRules` and make `earlierRules` the list of their ids, both in `internal/drift/rules_version.go` (whoever is on the list counts for the new rules, so go through all of it), and update the text hash in `rubric_judged_text_test.go`. Tests fail until both are done. Add the new id to `publishedRules` in `earlier_rules_test.go` too, and take none out that was published: the test there fails when judgments of a published version would be judged again. In `internal/assets/judges.json`, add the version ("v2.3") to `rules` of each model that passed with it; the report marks the others as not measured with it. An id that is not listed is judged again, at the user's cost. Whenever `TaskRevision` changes, also decide which revisions count for the new one (`countsForRevision`): that is what keeps the results of users who have a rubric file of their own.

## Stand-in judge and fixed clock

- **`LEEWAY_JUDGE_CMD`** replaces the judge CLIs with a local program. Its contract is relied on outside the tests (the example report site in the development repository is judged this way), so keep it stable: the command gets `{"tier", "system", "prompt"}` as JSON on stdin and prints `{"text": ..., "usage": {...}}` on stdout; a non-zero exit is a failed call with stderr as the message.
- **`LEEWAY_NOW`** (an RFC 3339 time) fixes the clock for `leak`, `drift` and `report`. With the same logs and the same time, a report is byte-identical, which the example build uses.
