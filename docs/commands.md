# Commands, options and settings

Every command prints its options with `-h`.

## Commands

| Command | What it does | Sends anything? |
|---|---|---|
| `agent-leeway leak` | Cost leaks by cause and habit, direct conversations vs automation, compared with the previous window | No |
| `agent-leeway drift` | Judges recent sessions for drift, then groups the problems by meaning. Asks before it starts | Session excerpts, to that session's own provider (Antigravity CLI sessions: only to the judge you choose for them, and nowhere without one) |
| `agent-leeway report` | The cost check plus the drift results judged so far, compared with the previous period (cost) and your last in-depth check (drift), as an HTML file, a Markdown file and a terminal summary | Only with `--run-drift` |
| `agent-leeway compare <before.json> <after.json>` | Compares two `leak --json` outputs by habit and automation | No |
| `agent-leeway idle [--days 3]` | Recent sessions whose prompt cache has probably expired, and what resuming would cost | No |
| `agent-leeway rubric` | Shows the rubric and its settings S1–S10, or copies it for editing | No |
| `agent-leeway prices` | Shows the price table (USD per million tokens, with sources and dates) | No |
| `agent-leeway privacy` | The folders it uses and what leaves this computer | No |
| `agent-leeway install-skills`, `uninstall-skills` | Add or remove the skill (`--claude`, `--codex`, `--dry-run`) | No |
| `agent-leeway self-update --check` | Says whether a newer release exists and prints the one command that updates this copy (Homebrew, Scoop, the installer, or a download link). `--json` for scripts | Asks GitHub for the latest release tag |

## Options of `leak`, `drift` and `report`

| Option | Meaning |
|---|---|
| `--since 30d` | Window: `30d`, `2w`, `12h` and so on |
| `--tool claude\|codex\|agy\|all` | Which tool's sessions (`agy` is the Antigravity CLI). Default `all` from a terminal; the skill passes the calling tool. In `report` it limits only the drift part |
| `--lang en\|ko` | Language of the summary and report (`privacy` takes it too). Default: settings `"language"`, then `LC_ALL` / `LANG`, then English |
| `--claude-dir`, `--codex-dir`, `--agy-dir` | Read logs from another folder (`idle` and `privacy` take these too). The Antigravity CLI folder can also be set with `LEEWAY_AGY_DIR` or `"agy_dir"` in settings.json; it is read instead of the default ones (the standard folder and the agy homes of the Orca app, [which folders](privacy.md#antigravity-cli-sessions-experimental-log-reading)) |
| `--no-archived` | Skip Codex `archived_sessions` |
| `--refresh` | Ignore the cache and read the logs again |
| `--workers N` | Parallel log readers |
| `--cache DIR` | Another cache folder |

`leak` also takes `--json`, `--no-prev` (no comparison with the previous window) and `--top 5` (sessions to list). In `--json`, a session whose causes added up to more than its spend, and were scaled down to it, has `capped_from`, and `info.capped` counts such sessions and the amount taken off.

## Options of `drift` (and `report`)

| Option | Meaning |
|---|---|
| `--dry-run` | Show which sessions would be judged and the estimate. Sends nothing |
| `--write-inputs DIR` | Write the exact judge input of each session, and the system prompt, to read before agreeing |
| `--recheck` | Check sessions again with the current model and rules, even if another model or earlier rules already judged them. What this model already judged with these rules is left out. By default a session is checked once |
| `--debug-log` | Write a diagnostics file of the judge calls under the cache folder (`debug/judge-<time>.log`): the CLI and its version, the exact arguments, exit status, the last lines of stderr, and the type of each output event with any error message. It holds no prompt, no session text and no answer; the home folder is shown as `~`, and e-mail addresses and secrets are replaced, so it is safe to attach to an issue. Verbose-logging variables such as `RUST_LOG` are cleared for judge calls. The path is printed. `LEEWAY_DEBUG=1` does the same. When a run fails without it, the last line suggests it |
| `--yes` | Skip the confirmation (needed when there is no terminal) |
| `--max-sessions 50` | Judge at most this many sessions not judged yet, most recent first. `0` = all in the window. The conversation that runs the command (asked from Claude Code, Codex or the Antigravity CLI) is still going, so it is left out and the next session takes its place; a check asked from another conversation or a terminal takes it. A tool that does not give its commands that variable leaves nothing out |
| `--budget USD` | Optional limit in API list-price dollars, checked before each call. No default |
| `--project TEXT` | Only projects whose name contains this text |
| `--include-auto` | Also judge automated sessions |
| `--model claude=opus,codex=gpt-6.2-astra` | Judging models, overriding the automatic choice (see [how-it-works.md](how-it-works.md#judging-models)). A session is judged only by its own provider. Antigravity CLI sessions are not judged unless you choose a judge for them: `agy=agy` has agy judge them itself (Gemini 4 Neon Medium, at most 30 per check by default; the plan's consent line starts with a check note that Leeway runs your installed agy on your account and that Google decides whether this use is permitted), `agy=claude` or `agy=codex` sends them to that provider. Without a choice the check says in one line how many it left out that are not checked yet (with `--tool agy`, a second line says why), and exits 0 when nothing else is left to judge (also with `--tool agy`) |
| `--agy-unlock` | After agy judging was refused because a tool may have run in a judge run (also one cut before it was checked) or a judge run ran in another permission mode: list the refusals shown now and release exactly those (check why first), recorded in this cache and the default one. With nothing to release it says so and writes nothing. Judges nothing, and not with `--dry-run` |
| `--concurrency 3` | Judge calls at the same time |
| `--timeout 30m` | Time limit per call. The call and everything it started are ended |
| `--rubric FILE`, `--settings FILE` | Another rubric file, or a JSON file that overrides S1–S10 |
| `--no-current-instructions` | Do not add your current `CLAUDE.md` and `AGENTS.md` to Claude Code sessions |
| `--no-grouping`, `--grouping claude=off` | Skip the grouping step, for both tools or one |
| `--group-only` | Judge nothing; group the sessions already judged |

`report` also takes `--run-drift` (judge first), `--out DIR` (default: `reports` in the cache folder) and `--quote-chars 160` (longest excerpt).

`report` compares each card with its own baseline and says which: the cost side with the previous period of the same length ("vs prior 30 days"), or, when Claude Code has deleted those logs, with an earlier report ("vs 1 Sep report"); the in-depth side with your last in-depth check made the same way ("vs 1 Sep check"). The page shows the earlier rate next to this period's, the terminal and Markdown both; the icon or the word for better or worse is shown only when the change is bigger than normal swings for this many sessions (twice the standard error, and a Fisher exact test with p < 0.05). Nothing is compared when:

- the window is under a day;
- cost: the previous period spent under $5, or either period had fewer than 10 sessions, or this period spent under $5 (too little to rate cost), or the logs are gone and no report of the same length from the last 60 days ended before this period;
- in-depth: no earlier check with the same selection, scope, window length, judging model family and rubric from the last 60 days shares no session with this one; or this report's `--project`, `--include-auto` or window differs from the check that made its results; or this period's sessions were checked with more than one model, or one was judged again after its check was saved; or the earlier check was saved by a version that did not keep how many sessions could be judged; or either side has fewer than 10 sessions that could be judged (the card line needs 15).

The whole picture then says why in one line. Details: [how-it-works.md](how-it-works.md#compared-with-the-previous-period).

## Settings file

Optional: `~/.config/agent-leeway/settings.json`, or `%APPDATA%\agent-leeway\settings.json` on Windows.

```json
{"judge": {"claude": "claude:opus", "codex": "codex:gpt-6.2-astra", "agy": "agy:gemini-4-neon-medium"},
 "language": "ko",
 "grouping": {"claude": true, "codex": true},
 "rubric": "/path/to/my-rubric.md",
 "rubric_settings": {"S1": "4"},
 "origin": {"auto_entrypoints": ["sdk-cli"], "interactive_originators": ["codex_cli_rs", "codex-tui"]}}
```

`"agy": false` stops reading the Antigravity CLI logs even when their folders exist (the agy homes of the Orca app included), and `"agy_dir"` names one folder to read instead of the default ones. `false` wins over a folder named there or in `LEEWAY_AGY_DIR`; only `--agy-dir` or `--tool agy` on the command line reads them for that one command.

The `"origin"` lists decide what counts as automation ([how-it-works.md](how-it-works.md#direct-conversations-and-automation)). `worker_markers` are the words an orchestrator starts its worker's first request with. A list you give replaces that list's defaults. A list you leave out keeps them.

## Prices

`agent-leeway prices` shows the built-in table. `agent-leeway prices --edit` copies it to the settings folder as `prices.json`, which then replaces the built-in table. When the table is more than 90 days old, or a promotional price in it has ended, `leak` and `drift` print one line saying so.

## The rubric

The judge follows [rubric.md](rubric.md). To change it:

1. `agent-leeway rubric --copy-to my-rubric.md` (`--force` replaces an existing file and backs it up first).
2. Edit the copy.
3. Pass `--rubric my-rubric.md`, or set `"rubric"` in settings.json.

- Part A has settings S1–S10, for example how many of your messages have to point out the same small problem before it counts as serious (default 3). Override them with `rubric_settings` in settings.json, or `--settings FILE` for one run.
- Part B is exactly what the judge sees.
- Part C gives each rule's evidence grade and sources. Rules marked "design choice" or "maintainer default" have no literature behind them.

Results judged with your own rubric are marked "custom rubric". An unedited copy of an earlier bundled rubric is not; as long as you use one, the plan of a check that has sessions to judge says that you judge with the earlier rules, and so does the report. `--recheck` judges with the rubric in use, so take the setting out first to judge with the current rules.

**Exit codes of `drift`.** 0: done (or nothing to judge). 1: a run that stopped on failures, a usage limit or a setup problem. 2: a usage error. 4: the judge CLI refused the expected judging model (unknown to it, or not allowed for your account). Nothing more was judged with another model; the output names the next model and the exact command to judge with it after you agree. When agy judges and does not take the model or answers with another one, it names no next model: you choose one with `--model agy=`.
