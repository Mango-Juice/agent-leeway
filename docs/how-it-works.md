# How it works

What the numbers in a report mean and where they come from. Options are in [commands.md](commands.md), what is read and sent in [privacy.md](privacy.md), and how well the judging was measured to work in [validation.md](validation.md).

## The cost check

`agent-leeway leak` is plain code and calls no model. It reads the local logs of Claude Code, Codex (compressed `*.jsonl.zst` files and `archived_sessions` included) and the Antigravity CLI, and finds:

- prompt-cache expiry after a long break
- cache rewrites after a mid-session change of model or tool
- repeated commands and consecutive failures
- re-reads of files that did not change
- oversized tool output
- screenshots and other images left in the conversation, an estimate ([below](#images))

Each leak is priced at API list price from a built-in table with sources ([commands.md](commands.md#prices)). The amounts are list-price equivalents, not your bill. When the causes of a session add up to more than it spent, because two of them count the same tokens, each is scaled down by the same factor.

Leaks are grouped by the habit that causes them. Cost gets a rating only from $5 of spend and 10 sessions in the window; with less, the report shows the amounts and says it is too little to judge yet.

**What is not in the logs is not counted.** Claude Code deletes transcripts after 30 days by default (`cleanupPeriodDays`); when a window reaches back past the oldest one, the output says so. An app can also run an agent with session saving off, as the Orca app does for some background chats. Leeway does not know such a chat ran.

### Images

An image stays in the context and is billed again with every later request until a compaction. Only these re-reads are counted, each at that request's cache-read price, for up to 200 later requests; taking the screenshot and its first read are not. The image's size comes from its header and its tokens from the vendor's published rule. The logs bound the estimate: an image never counts for more than its first request added or than a later request read from the cache. Images read by models without a known rule are left out.

### Copied (forked) Claude Code conversations

A forked session is a new log that begins with the other session's requests and responses, which were paid for once.

- **Cost.** Each response is counted in one log only. What a copy adds is measured from where it left off, so a cache that expired before its first new response is an expiry.
- **In-depth check.** A copy with nothing of its own is not judged. A copy that went on is judged whole, and a finding in the shared part counts once, in the original.
- Codex forks are not matched, so history that Codex copies into a new log can still be counted twice.

### Antigravity CLI (experimental)

Its logs are read like the other tools' whenever one of its folders exists ([which folders, and how to turn them off](privacy.md#antigravity-cli-sessions-experimental-log-reading)). The format is not documented; an unknown step type is counted and skipped.

- **Cache misses** are shown in a table of their own by the time since the previous response, outside the leaks and the rating: Gemini publishes no cache lifetime, so there is no ground to call them a habit.
- **The project** is worked out from the folder the commands ran in or the files the conversation touched, because the transcript does not record the workspace. It can be a subfolder, or unknown.
- **The in-depth check** is off until you choose a judge, for the run or in settings.json: `--model agy=agy`, `agy=claude` or `agy=codex`. At most 30 of its sessions are judged per check unless `--max-sessions` says otherwise. Its problems are not grouped by meaning.
- **Advice** comes from the Antigravity docs. Two texts are marked as our rule of thumb: stopping after two failures, and starting a new conversation after a long break.

## Direct conversations and automation

Habits are reported for the conversations you had yourself. Automated runs (scripts, `claude -p`, `codex exec`, orchestrator workers) are counted separately, and the in-depth check skips them unless you pass `--include-auto`.

- The launcher recorded in the log decides (Claude Code's `entrypoint`, Codex's `originator` and session source), with lists you can change ([settings](commands.md#settings-file)). The providers do not document these fields, so the defaults are the values seen in real logs.
- How the first request starts decides too: a worker phrase of an orchestrator (`worker_markers`), or the Orca app's notice of an automation or event. The same words further on, or in a later request, are taken as a quote.
- A launcher on neither list counts as a direct conversation and is marked uncertain. `leak` says how many such sessions there were and their spend.

## The in-depth check (`drift`)

`agent-leeway drift` uses a model as the judge, through your own CLI. A session goes only to its own provider: Claude Code sessions to `claude -p`, Codex sessions to `codex exec`.

- The judge follows [rubric.md](rubric.md) and must quote the transcript for every event. The program drops an event whose quote is not in the transcript, and works out the session's verdict from the events itself.
- Each moment you had to steer the agent back gets one of three causes: the agent broke an instruction or made its own mistake; the instruction was missing or ambiguous; or the record is not enough to tell. When the same instruction was missing in two or more sessions, you get a line to add to `CLAUDE.md` or `AGENTS.md`.
- Bugs you report are counted as defect reports, not as drift. A bug in exactly what the agent said it had checked is a false completion, and that counts as drift.
- What a program put into the conversation (a finished background task, a schedule, mail from another agent) is marked as not typed by you, and the judge cannot cite it.
- When the log does not keep the instruction files, your current ones are read (`--no-current-instructions` turns this off). An event that rests on nothing but a rule in them, and that you never objected to, is left out: the rule may be newer than the session.
- Sessions in any language can be judged. Quotes stay as written; summaries come in the language you mostly wrote in.
- A transcript over 160,000 characters is judged with its middle left out, and the report says how many were.
- The conversation that runs the check is still going, so it is left for a later check.
- A stored result whose session now reads differently, because the log or Leeway's reading of it changed, counts as not checked until the next check (`outdated` in `report --json`).

### Before and during a check

The plan shows how many sessions are in the window, how many will be judged, the expected judging model, the grouping calls and an estimate, and then asks. Without a terminal it refuses unless you pass `--yes`.

- It takes the most recent sessions not judged yet, 50 by default (`--max-sessions`), so a second run continues with older ones.
- It first checks that the CLI has every option the lock-down needs, and stops when one is missing. Tested with Claude Code 2.1.329 and codex-cli 0.171.0.
- It runs up to 3 calls at once (`--concurrency`), each for at most 30 minutes (`--timeout`). On timeout, Ctrl-C or termination, the judge and everything it started are ended.
- It starts no new call when the `--budget` would be exceeded, when a provider reports a usage limit, or after two failures in a row.
- Results are saved per session. Running the same command again judges only what is left.

### What it uses

One judge call per session, plus one grouping call per tool. On a subscription this counts against your plan's usage. With an API key it costs roughly $0.15 to $0.35 per session at list price: Claude Opus 5.5 $0.24–$0.32 and gpt-6.2-astra $0.15–$0.21 on the validation runs. The average of Claude Opus 5.6 has not been measured, so its estimate comes from the length of the sessions alone. The estimate is an upper one for the input; judging the same sessions again within the cache lifetime costs much less.

## Grouping

After judging, one more call per tool groups the judged problems into themes: requests you had to make in two or more sessions. The report then says, for example, "you had to say this in 3 sessions".

- The model names a theme; the program keeps it only if your own words state the request in at least two sessions. The quotes shown are your words from the logs.
- It is on for Claude Code and Codex. `--no-grouping`, `--grouping claude=off` or `"grouping"` in settings.json turn it off; `--group-only` groups what is already judged.
- `report` reads the stored themes and calls no model.

## Judging models

Claude Code sessions are judged by Claude Opus 5.6 by default and Codex sessions by GPT-6.2 Astra; both were checked with the current rules, v2.2 ([validation.md](validation.md) §1.12). Other models can judge, but their results have not been checked with our test set, and the report says so beside the model's name.

- **The choice, per tool:** the newest checked version; else a newer version of the same family; else the CLI's default model. `--model` or `"judge"` in settings.json overrides it. `opus` means the current checked version, an exact id (`claude=claude-opus-5-5`) that version.
- **No paying twice:** a session checked by any model of its tool, with the current rules or with the earlier ones this version still counts, is not checked again by itself. `drift --recheck` does it, leaving out what the current model already judged with the current rules.
- **Results keep their model:** each is named, counted and compared by the exact version that judged it. A session judged more than once counts by its newest result.
- **No silent switch:** when the CLI refuses the model, the run stops and asks before another one judges (with `--yes`: exit code 4 and the command to run). The refusal is remembered for 7 days per CLI version. When agy does not take the model or answers with another one, no next model is named: you choose one.
- **Older Codex CLIs:** before 0.171.0 Codex uses GPT-6.2 Astra with default settings and says "Model metadata for `gpt-6.2-astra` not found". Updating Codex gives the setup that was validated.
- A model without a row in the price table gets no dollar estimate.

## Your setup

The report checks what loads into every session against the line each tool's own docs publish, with no model call. An item over its line becomes a fix, ranked after every firm and measured one and at most one in the top three. Every item is also a row of "Your setup" in Look things up; a row whose log record is missing is left out.

| Row | What it counts |
|---|---|
| Claude Code skill list | Skills listed without a description, because the list went over its budget (about 1% of the context window). Those you set to `"name-only"` are not counted |
| Instruction file size | Lines of a `CLAUDE.md` as Claude Code loaded it, against 200; whether Codex cut `AGENTS.md` at `project_doc_max_bytes` (32 KiB unless you changed it) |
| Unused skills (Claude Code, Codex) | Listed skills that no session of the period used, with their share of the list's characters. It needs at least 20 sessions that recorded the list |
| Rule file size (Antigravity CLI) | `GEMINI.md`, `AGENTS.md` and rule files past the 24,000 bytes agy reads. The size is a lower bound |
| Rule file format (Antigravity CLI) | Files in `rules/` that agy drops without a word, because they have no frontmatter or an unknown `trigger` |

- **What counts as use of a skill:** the agent's skill call, a command you typed, a skill you picked and, for Codex, any tool call that names the skill's folder. All logs of the period count, automations and sub-agents included. A search that names the folder counts too, so when this is wrong it is usually wrong toward "used".
- **When half or more of a tool's skills went unused**, a card at the end of Other things worth fixing says so. It never enters the rating.
- **The Antigravity CLI rows** are read from the files when the report is made, for the workspace agy stored for each project and your personal files in `~/.gemini`. Only a file whose shape is understood for certain is judged; the row says how many were not. A project with a `rules.json` manifest is left out, because it can rearrange the rules.
- The Codex skill list is not checked against a budget: the log cannot tell a skill Codex left out from one you turned off.

## The rating

**Did what you asked** is the share of sessions with a serious miss: at most 10% is good, at most 25% fair, more is poor. **Money lost to habits** is the share of spend: at most 5% good, at most 15% fair. The overall rating is the worse of the two. The cut-offs are our rule of thumb.

- **Only sessions that could be judged count**: those where you wrote something after the agent's work and the judge reached a verdict. Without a reaction from you a session can come out as a miss but never as fine, which would make the rate too high. A problem found in such a session is still listed, marked "not rated". The first rating needs 10 sessions that could be judged.
- **Only the period counts.** A problem counts when your message it is about lies in the report's period, and an older session only when you wrote something in the period after the agent had worked.
- **What is left out is said**: problems that rest only on your current instruction files are not listed, and the report gives their number.
- **Near a cut-off.** When about 1 in 10 of the serious misses judged otherwise would change the rating, the terminal and Markdown say so; the page shows it by the marker on the scale.

## Compared with the previous period

Each card on the first screen shows the earlier rate next to this period's and names its baseline, for example "1 Sep check: 33%". Better or worse is said only when the change is bigger than normal swings for this many sessions. Lower is better on both sides. Windows shorter than a day are not compared.

| | Cost | In-depth check |
|---|---|---|
| Baseline | The previous period of the same length, from the logs. When Claude Code has deleted those, the most recent earlier report of the same length | Your last check made the same way: selection, scope, window length, judging model family and rules, sharing no session with this one |
| At most | 60 days old | 60 days old |
| Needs | $5 of spend and 10 sessions in each period | 15 sessions that could be judged on each side for the card, 10 for the detail list |
| A change counts when | The waste share moves at least 2 points, and more than the largest single session's waste | The difference is at least twice its standard error, and a two-sided Fisher exact test gives p < 0.05 |

- **When nothing is compared**, one line says why. On a first visit it is "Next report compares with this one."
- **Another judge or other rules** are not compared. With a newer version of the same model only the detail list is shown. When this period's sessions were judged by more than one model or with different rules, comparisons return once one of them has judged every session of the window, or after `--recheck`.
- **Another set of causes:** a cost record of 0.1.7 or earlier did not count screenshots, so it is not compared.
- **What is saved for this** is numbers only ([privacy.md](privacy.md)).
- Changes can reflect different work, and small ones can be chance.
