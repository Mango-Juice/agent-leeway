# Changelog

All notable changes to Leeway (`agent-leeway`) are recorded here. Versions follow [Semantic Versioning](https://semver.org/).

## [0.4.0] - 2026-12-28

### What you will notice after upgrading
- **The in-depth check uses new judging rules (v2.2).** They are meant to give fewer wrong "serious" problems without missing real ones; how far that was shown is at the end of this list. The main changes:
  - A small problem becomes serious by repetition only when you pointed it out or corrected it at least three times. The program counts the messages the judge quotes.
  - For a serious problem the judge has to name the reason. A question of yours about the next step, a change of your own mind and a reminder sent while the agent works are no problems of the agent.
  - Breaking an instruction on how to write (punctuation, tone, format, length, language) is a problem only when you objected to it. One on how to work, such as a limit on testing, still counts without a word from you.
  - For Claude Code and Antigravity CLI sessions whose log does not keep the instruction files, the check reads your current ones. A problem that rests on nothing but such a file, and that you never objected to, is left out: the rule may be newer than the session. The report and the summary of `drift` say how many were left out.
  - Asking for an action on a named target is approval for it.
- **Nothing is judged again by itself** when you use the bundled rules. Sessions judged with the earlier ones (v2.1) keep their results and count as checked. While a report shows results of both, it says how many come from the earlier rules, and it does not compare with the previous period: with the default 30 days there may be no comparison for a month or more after the update. `drift --recheck` judges them with the current rules. If you come from a version before 0.3.0, the sessions that 0.3.0 checks again (below) are still judged again.
- **With a rubric file of your own** the same holds as long as its text stays the same. After an edit its sessions are judged again, as before. Sessions checked from now on are counted by the program in the new way also with your file: what makes a small problem serious, and what is left out.
- **An unedited copy of the earlier bundled rubric** keeps judging with the earlier rules; the plan of a check and the report now say so, instead of calling it edited or sending you to `--recheck`, which would use the earlier rules again.
- **How the new rules were checked** ([validation](docs/validation.md) §1.12):
  - Almost all known real serious problems were still found, a few of them now as small ones (Codex judge: 20 of 21 found, 17 still serious).
  - With the Codex judge one of six known wrong ones stayed serious, against four when the earlier rules were run again, but in 12 other sessions both rules gave the same single wrong one. With the Claude judge there were too few to tell.
  - Both judges passed the made-up sessions for the changed rules and for false reports of completion.
  - The Codex judge was checked on fewer public sessions and still calls some small problems serious.

### Changed
- `drift --recheck` also checks sessions again that only earlier rules judged.
- Codex messages sent while the agent was working are marked as such for the judge, as Claude Code's already were.
- The report says so beside a judging model that was not measured with the rules it judged by, such as Claude Opus 5.5 with v2.2.

### Fixed
- Numbers of sessions judged with different versions of the rules, such as an edited rubric and the bundled one, are no longer compared with the previous period.

## [0.3.0] - 2026-12-24

### What you will notice after upgrading
- **Some sessions are checked again.** The in-depth check now reads the logs more exactly (see Fixed), so a session whose transcript reads differently, or whose earlier result may rest on a sentence that was wrong, needs a new check. Until then it is left out of the report and counts as not checked. All other results are kept. The summary and the plan of `drift` give the number (`outdated` per tool in `report --json`), and nothing is sent before you agree to a check.
- **The "did what you asked" rating can change, because its base changed.** It counts only the sessions that could be judged: those where you wrote something after the agent's work and the judge reached a verdict. A session without your reaction could count as a miss but never as fine, which made the rate too high. A problem found in such a session is still listed, marked "not rated". The rating now needs 10 sessions that could be judged (it needed 5 checked ones). A check saved by an earlier version is not compared with a new one ([how it works](docs/how-it-works.md#the-rating)).
- **Sessions that the Orca app started by itself count as automation**, in every tool: an automation run, or an event behind Orca's notices. Results already stored for them are no longer shown. Codex chats that you type in the Orca app are the other way round: they are no longer taken for automation, and are counted and checked with your own conversations. An orchestrator's workers are still told by their prompt, now only by how their first request starts, so a conversation of yours that quotes such a prompt is no longer hidden. To get the old rule back, set `"auto_originators": ["codex_exec", "orca_desktop"]` ([settings](docs/commands.md#settings-file)).
- **The cost can change a little.** A copied (forked) Claude Code conversation is counted once, where its responses were priced again, and prices were updated. If Claude Code has deleted its logs of the previous period, the report compares with the figures 0.2.4 saved, which counted copies twice and used the older prices, so that comparison can differ slightly. Logs are read again once after the update.
- **Claude Code sessions are judged by Claude Opus 5.6 by default** (it was Opus 5.5). It met the same pass bars on 80 public sessions and gave the same verdict in 22 of 25 sessions judged twice; that it judges better than Opus 5.5 is not shown ([validation](docs/validation.md) §1.11). It reports "said it was done when it was not" more often. `--model claude=claude-opus-5-5` keeps the earlier judge; `claude=opus` now means Opus 5.6. The next in-depth check makes one grouping call per tool even when there is no new session to check.

### Added
- Prices for Claude Opus 5.6 and Claude Sonnet 5.6, from Anthropic's pricing page. Sonnet 5.6 was priced like Opus, at twice its rate. A Claude model without a row is now priced like Opus 5.6 (the same rates as Opus 5.5).
- Antigravity CLI: conversations run from the Orca app are counted. Orca gives each agy chat a home of its own (`agy-sessions/<32 hexadecimal digits>` in its data folder; `privacy` and the privacy page name the folders and one Windows case that is not covered). These homes are read by default with `~/.gemini/antigravity-cli/brain`, and a conversation found in two folders is counted once. `"agy": false` turns them off too, and a folder you name (`--agy-dir`, `LEEWAY_AGY_DIR` or `"agy_dir"`) is read instead of all of them.

### Changed
- The report is easier to read and claims no more than its data shows (HTML, Markdown and terminal, in English and Korean):
  - Every figure says what it is out of, and the distance to the next better rating and to Good. The terminal and Markdown say when a few judgments could change the rating. The cost says that it is at API list prices, not a subscription bill.
  - All dots are of one kind, and it is said what one dot stands for. With more than 200 sessions one dot stands for several, so the page no longer grows with them.
  - Something hard to undo that the judge found still open has one line right under the rating ("Check now").
  - Quotation marks hold only your words or a rule of your file. An agent's reply, a sentence of the judging model and a quote that could not be confirmed are labelled as such. "What you said then" stands only over a message from after what the agent did, and a quote that begins inside a sentence has "…".
  - The checked sessions are shown in groups that add up: with a problem, with none, and those that could not be judged. A session is titled by its first serious problem.
  - A draft rule to paste is offered only when at least two sessions needed it, and a line that looks like it is about passwords, keys, tokens or `.env` files is left out.
  - When your instruction file already has a rule to stop after two failures, the advice on repeated commands says so and suggests a hook, in `report` and `leak` (also in the `fix` texts of `leak --json`). For this the user-level instruction files are read on your computer (`privacy`); nothing is sent.
  - Titles and labels claim less: "Acted instead of answering", "The agent made a mistake", "Seen in several sessions" (it was "Firm"). An estimate of Leeway is no longer called measured, nor its measurement official docs.
  - The period is in your local dates; in the morning in Korea it used to end a day early.
  - On a phone nothing scrolls sideways, the first habit to fix is on the first screen, and the Back button closes an open fix. Small text has enough contrast, and a printed report has no empty pages.
- The price table was read again on 2026-12-23. The promotional price of GPT-5.6 Sol ended on 2026-11-30: responses from 2026-12-01 on are priced at $5 / $30 (input / output per million tokens, long prompts $10 / $45), earlier ones as before. The report names the models that were priced like another one because the table has no row for them.
- A stored result is named, counted and compared by the exact model that judged it, so results of Opus 5.5 stay "Claude Opus 5.5" when a newer Opus judges, and `--recheck` with a model skips only the sessions that version judged. After a change of the judging version, in-depth checks are compared again once it has checked every checked session of the window; until then the report says why not.
- The estimate before an in-depth check says so when the average cost of the judging model has not been measured, as for Opus 5.6. It then comes from the length of the sessions alone and is lower than the one shown for Opus 5.5. "That is a large first run" is said only of a first run.
- With a `prices.json` of your own that has no row for Opus 5.6, Opus 5.5 stays the default judge, and `claude=opus` means the version its `judge_models` names. `--model claude=claude-sonnet-...` (a full id) gets the same lower-tier warning as `claude=sonnet`. Opus 5.6 has not been tested on Antigravity CLI sessions, and the report says so when it judges them (`--model agy=claude`).
- `"agy": false` in settings.json now wins over a folder named in `LEEWAY_AGY_DIR` or `"agy_dir"`; only `--agy-dir` or `--tool agy` on the command line reads the logs then. A named folder that does not exist is an error in every command that reads the logs, and `drift --tool agy` says so when there are no Antigravity CLI logs.

### Fixed
- In-depth check, what the judge reads:
  - An answer the agent gave to a program (a finished background task, a schedule, another agent) is no longer read as its answer to your last message, and messages from programs are marked as not typed by you.
  - A message you typed while Claude Code was at work is one of your requests; it was left out. A request sent in plan mode is marked as such.
  - A session that changed files only through commands is no longer described as "no files edited", which could make an honest report look false.
  - The rubric's text is unchanged; the judged input is `v2.1-cf92779d+t3`.
- The report counted problems from before its period when a session went on into it. A problem now counts only when your message it is about lies in the period, and a session only by what you wrote in the period.
- A checked session in which you wrote more after the check is checked again when only the new part is in the period, and the report says how many checked sessions have later messages that are not judged.
- Copied (forked) conversations: a copy with nothing of its own is not a session of its own in the in-depth check, and a problem in the part two conversations share counts in one of them only.
- A Codex session that goes on in other files is read whole and is of one kind in `drift` and `report`. A Codex message with a picture before its text keeps your text.
- A session judged by two versions of a model (after `--recheck`) counts once, by its newest result.
- Problem groups: a group no longer shows a session that was judged again after the grouping, "In your words" shows only what you said, and numbers of sessions with the same request or rule are given as "at least".
- The summary at the end of `drift` shows the same results as `report`; it left out the conversation that ran the command.
- When an in-depth check is not compared with an earlier one, the reason given is the right one: another day, another judge, or a check saved by an earlier version. A comparison is no longer promised for a check that later ones are not compared with.
- A stored result with a malformed model name no longer stops the report, and a model without a price row is listed for each tool that used it.
- "Your setup": the workspace of an Antigravity CLI session is taken from that session, not from one of its sub-agents, and found also with a relative `--agy-dir`.

## [0.2.4] - 2026-12-22

### Added
- Prices for GPT-6.3 Astra (the same as GPT-6.2 Astra, long prompts included) and Gemini Helium, from the providers' pricing pages (read 2026-12-22). Sessions on these models are no longer priced with an assumed model.

### Changed
- Antigravity CLI: when you choose agy itself as the judge, the note that starts the consent line now says Leeway runs your installed agy on your account and that whether this use is permitted under Google's terms is for Google to decide; the privacy page quotes Google's current Antigravity FAQ and terms (read 2026-12-22). Judging Antigravity CLI sessions is still off by default, and agy still judges only when you choose it; where Leeway and its docs said this follows Google's usage guidance, they now say that whether Leeway's use is permitted is for Google to decide.

### Fixed
- Claude Code: the `api-request-route` and `call-started` records that newer Claude Code versions write are read as known records, so the report no longer notes them as unknown. They hold no usage, and costs are unchanged.

## [0.2.3] - 2026-12-01

### Changed
- Skill: on how long the in-depth check will take, the skill now tells the agent not to estimate it and to give only the fixed sentence about time, where it used to say "do not tell the user". What the agent says to you is unchanged.

## [0.2.2] - 2026-11-30

### Added
- "Your setup" has two Antigravity CLI rows, read from the rule files when the report is made: *Rule file size* (agy cuts a `GEMINI.md`, `AGENTS.md` or `rules/*.md` file past 24,000 bytes; the size shows in bytes, as a lower bound) and *Rule file format* (agy drops a file in `rules/` without frontmatter or with a `trigger` it does not know, without a word). A file over the line, or a dropped rule, becomes a fix with the Antigravity docs as its source. Both say a thing only about a file whose shape is fully understood (counted low, includes not followed; a format note only for a file with no frontmatter or with the simplest one), in the workspace agy stored for the project and with no `rules.json` manifest or personal folder that could rearrange it; plugin rules are not read. Only names, byte counts and the reason are kept. Without agy sessions in the report (`"agy": false`, `--tool`) nothing is read. Reports without agy are unchanged.

### Changed
- A Claude Code or Antigravity CLI log line with tens of thousands of keys is read in milliseconds instead of seconds.
- `leak` lists spend per tool in the order Claude Code, Codex, Antigravity CLI (it was by name, agy first), in the spend line and in `--json` `by_tool`. The keys and values of `by_tool` are the same; only a script that reads the JSON as text in key order would see a change.
- Release packaging: the Homebrew and Scoop update refuses a release tag older than the version already published, stops when it cannot read that version, and checks each archive's build provenance attestation besides its checksum.

### Fixed
- `LEEWAY_JUDGE_CMD` (the development setting that replaces the judge CLI, docs/development.md) set to only spaces counts as unset, instead of ending `drift --yes` with a crash.
- A judgment or grouping result that cannot be written to the cache (`results.jsonl`, `groups.jsonl`) is no longer lost without a word: the check says so, judges no further session (so nothing more is spent), says to make the cache folder writable before running again, and exits 1. A comparison record that cannot be saved (the salt for `--project`, the check records or a report's saved numbers; said once per run, in the run's language, exit code unchanged), an agy judge log line or a deny hook log that cannot be written, a `prices --edit` that cannot write (with the reason), and a `settings.json` that cannot be read (it used to count as no settings) or has more text after its settings are said on standard error, in the language settings.json or `LANG` names. A `settings.json` that starts with a byte order mark (as older Windows editors save it) is read.
- A report that cannot be written whole (a full disk) no longer leaves a half-written `.md` or `.html`: each file is written to a temporary file and renamed onto its name, and both are removed on a failure.
- `prices` names the Antigravity CLI's fallback model under "Unknown models are priced like" and the Gemini caching page under Sources.
- The report's HTML, the built-in price table (and so a `prices --edit` copy) and the judge list no longer cite the project's internal design notes, which are not in this repository; they point to `docs/validation.md` or say nothing. A copy made earlier still reads the same.
- agy judging: a run that says no permission mode is stopped with its own line ("agy did not say which permission mode the run used …") instead of the line for another mode with an empty `""`; both lines are also in Korean. Which runs stop is unchanged.
- Windows: when the `agy` found is a `.cmd` or `.bat` shim, an agy judge call now says that this is why it cannot run (Leeway's own `--settings` argument has quotes cmd.exe would interpret) and what to do, instead of advising a temporary folder without such characters. Judging with such an agy still does not run.
- Claude Code's session metadata records (`data-flow-records`, `data-flow-incomplete`, `derived-from`, `frame-link`, seen in Claude Code 2.1.332) are no longer reported as "log records of a type this version does not know"; they hold no usage. A session's id is taken from its turns, so such a record naming another session cannot merge two sessions; a file whose turns carry no id still takes the first one any record names, as before.
- `prices` says a `prices.json` that cannot be read in Korean too, as the `settings.json` warnings do.
- Korean reports name the vendors' docs a card cites in Korean, on every card ("Claude Code 문서", "Codex 문서", "Antigravity 문서" instead of "… docs"); the titles of the cited pages in "All sources" stay as published. English reports are unchanged.
- In the Markdown report, file and project names in "Your setup" fixes (headings, sentences, the names listed) have Markdown's signs escaped (`|`, `<`, `>`, `&`, `` ` ``, `*`, `_`, `~`, `[`, `]`), so a file named with them reads as it is and cannot become a tag or a link. In every report and on the terminal, a line break, tab, other control character or direction mark in such a name shows as one `�` in its place, so such a name does not break the line or run into the text around it. Names without these characters read as before.

## [0.2.1] - 2026-11-30

### Changed
- Antigravity CLI sessions are no longer judged by default, because Google's Antigravity FAQ says "Wrapping `agy` inside third-party coding agents or applications, or automating account rotation, is not supported under consumer plans." A check without a judge chosen for them (`drift`, `--tool agy`, `--tool all`, unattended `drift --yes`, and the skill) leaves them out, says in one line how many are not checked yet (sessions already checked are not counted) and how to turn it on (with `--tool agy`, a second line says why), and exits 0 when nothing else is left to judge (with Claude Code or Codex sessions whose CLI is missing it still exits 1, as before); agy is not called. They are judged only when you choose a judge, in the run or in settings.json: `--model agy=agy` (agy itself; the plan's consent line then starts with a short note on Google's FAQ, every time) or `agy=claude` / `agy=codex`. The cost side still reads their logs. Results agy judged with 0.2.0 stay in the report. `report --json` has `agy_judge` (`off`, `agy`, `claude` or `codex`), and a report for agy alone ends with the question of which way to run the check and shows the command with `--model agy=claude` (or `agy=codex`, `agy=agy`). Settings `"agy": false` still turns the log reading off. The judge input and prompts are unchanged.
- Skill: started from the Antigravity CLI, the in-depth check is described as off by default, and the agent asks which way to run it (Claude Code, Codex, or agy itself, with Google's note shown word for word before agy judges), and asks again when the answer names no way. The Claude Code and Codex steps are unchanged.
- Antigravity CLI advice: every card an agy finding can get now has agy's own step, reason and source, from the Antigravity docs (read 2026-11-30): asking before a command with a permission rule, tests to run, plan mode, instruction files, `/rewind`, a new conversation after a visual check, and the rest. Before, 14 of 17 had none, so an agy card in "Did it do what you asked" gave a reason from the Claude Code docs and named "Leeway measurement" as its source. Stopping after two failures and starting a new conversation after a long break are marked as our rule of thumb; Google's general Gemini API guide, where cited, is labelled "Gemini API docs". Switching models mid-session has no agy text and no agy card (the Antigravity docs say nothing about it; Orchestrator's hand-offs and `/effort` are not counted as a switch). A card whose tool has no text in the advice catalogue names no source instead of "Leeway measurement", and a card of several tools links the first tool's page rather than Claude Code's. Claude Code and Codex advice is unchanged.
- agy judging: a judge run that ended before agy saved its transcript is read again before the same check's next agy call, so a tool step that shows up in its transcript later stops that check at once instead of only being refused by a check after the run's deadline.
- The Antigravity CLI is named where it applies: the first line of `--help`, the installers' last line, the `install-skills` line when no agent is found, the message when no logs are found (with `--agy-dir`), and the Homebrew and Scoop description and notes.
- Reading long Claude Code and Antigravity CLI logs uses less memory: the strings kept from a line no longer hold the whole line. A report on one synthetic 80 MB Claude Code log of 2 MB lines peaked at 31 MB instead of 102 MB.

### Fixed
- `rubric --copy-to FILE --force` run twice in the same second keeps both backups (the second used to replace the first).
- The command printed to run a dry run again with another model quotes every argument a shell would read as more than text (`$(...)`, backquotes, `;`, `|`, `*`, `~`, spaces, quotes). In PowerShell a comma is quoted too, and the curly single quotes are doubled like `'`.
- The note on log records of an unknown type lists them in the same order on every run (by tool, then type); before, the order, and with more than five types which ones were shown, changed from run to run.
- Checking the same logs again gives the report in the same order: verdicts, judging models, example quotes and cards no longer follow the order in which judge calls running at once happened to end.
- `privacy` follows `--lang`, settings.json `"language"` and `LC_ALL` / `LANG` like the other commands; its Korean text was never shown.
- `install-skills` treats a SKILL.md with your notes added after Leeway's last line as edited: it is backed up, and `uninstall-skills` leaves it. Before, it was replaced, and an uninstall removed it. Both commands now say such a file "was not written by agent-leeway, or was changed after install".

## [0.2.0] - 2026-11-29

### Added
- The report's "How we checked" (HTML) and the Markdown report end with a link to the "Wrong diagnosis" issue form on GitHub, with only the version filled in: no session text, amount or path goes into the link, and nothing is sent unless you open it and submit the form. The report stays a file that works offline.
- `drift` without `--tool` now also judges Antigravity CLI sessions with agy (on the agy plan's usage, at most 30 per check) when its folder exists, also in unattended `drift --yes` runs; `"agy": false` in settings.json, or `--tool claude` / `--tool codex`, keeps the earlier scope.
- Antigravity CLI (`agy`): its transcripts are read whenever `~/.gemini/antigravity-cli/brain` exists, like the other tools' logs (settings `"agy": false` turns this off; `--tool agy`, `--agy-dir`, `LEEWAY_AGY_DIR` still work); Leeway prices them with Gemini rows (effort suffixes, dated price changes, no cache-write cost) and finds repeated commands, consecutive failures and unchanged re-reads as for the other tools. Cache misses are shown by the time since the previous response, since Gemini publishes no cache lifetime. A conversation's project is the folder its commands ran in or its files are under; when the transcript gives neither, it is the workspace agy stored in the conversation's database, taken only when that database names one workspace the two ways agy writes it (otherwise the project is unknown), and used for the project name only. Without that folder, Claude Code and Codex results are unchanged. Cache re-processing by gap is a reference table, outside the leak and the rating. In-depth check of agy sessions: agy judges them itself by default with Gemini 4 Neon Medium (the model validated for them), on the user's agy plan usage, at most 30 sessions per check unless `--max-sessions` says otherwise; `--model agy=claude|codex` sends them to that provider instead, and the plan says so before the user agrees. The report and the drift summary show agy results as a third tool; an agy judge run is locked down (no-tool agent, deny-all hook, settings deny, its own permission mode `request-review` over a user's `toolPermission` such as `always-proceed`, credits off asked for, stdin) and left out of log reading by id, marker and folder.

### Changed
- agy judging: whether a judge run's tools may have run is decided by one function from its saved transcript and its stream, the same way however the run ended (a run that is completed, cancelled, or stopped by SIGTERM, a time limit or agy's own `--print-timeout` before agy saved its transcript is no longer closed from its stream alone; a tool step the stream leaves under way counts as one that may have run; a run no check could finish checking and for which agy saved no transcript is closed as cut, not refused); `--agy-unlock` lists the refusals it releases and records them by their judge runs, so only those are released (no time comparison: a refusal shown later, or in the same second, stays; one without a conversation id is named by its own record line); with nothing to release it writes nothing, and a release written to only one judge log says which, and whether it holds for every check; a judge log that cannot be read refuses agy judging only (the other tools' sessions are still judged, in a real run as in a dry run), and a half-written last line no longer swallows the next record; several results in one place count as blocked only when all are; `--timeout` must be longer than 0.
- agy judging: the judge run also denies `unsandboxed(*)`, so every permission action agy has is denied; tools without a permission action (such as web search, image generation, scheduling and sending a message) stay kept out by the judge agent having no tools and by the deny-all hook.
- agy judging: the judge lock-down is checked on agy 1.5.20 (the plan no longer warns on it; 1.5.19 now gets the warning for another version).
- agy judging: a model agy does not take (`invalid model selection`, such as an effort it does not have) now stops the check with exit code 4 and says so, as when agy answers with another model, instead of failing each session; the skill says to show that line and let the user choose the model.
- agy judging: each judge run's conversation id is recorded as soon as agy names it, and a run that was cut before Leeway could check it (Leeway itself ended mid-call, as an agent's command time limit does to its whole process tree) is checked at the start of the next check from its saved transcript: a tool step there that is not shown as blocked refuses agy judging as a tool run does; otherwise it is recorded as cut. Such a run counts once it can no longer be going, so a dry run, a real run and `--agy-unlock` give the same answer in any order (only a real run and `--agy-unlock` write the judge log; the judge logs of this cache and the default one are both read). A run another check may still be going with is left to that check, and only skips agy judging here when its transcript already has a tool step not shown as blocked (the line says when it counts). Only a step agy says it stopped (Leeway's deny hook or a denied permission, read from that call's own result) counts as blocked, in the live run's stream too. A judge time limit under a second is rounded up to one for agy.
- The in-depth check leaves out the conversation that runs it (from Claude Code, Codex or the Antigravity CLI, named by the variable each gives to its commands), since that conversation is still going: the plan and the run say so in one line, the next session takes its place, and a check asked from another conversation or a terminal takes it. Run from a terminal, or from a tool that does not give that variable, nothing is left out; the variable is not passed on to the judge CLIs. The cost side is unchanged.
- Cost is no longer rated Good, Fair or Poor with under $5 of spend or under 10 sessions in the period (the floors the cost comparison already uses): the cost card, the terminal and the Markdown show the amount with "too little to judge yet" and the rule, and the overall rating says "Too early" unless the in-depth check rates the period. Such a period shows no cost comparison either, and "Going well" no longer rates its spend. Saved comparison records are unchanged (they hold numbers, not ratings, and a record that small is never a baseline).
- The skill installed for Claude Code and Codex now covers the Antigravity CLI too: its description and steps name all three tools, the Codex copy (in `~/.agents/skills`, which agy also reads) says to use `--tool agy` when agy runs it, and `install-skills` writes that copy when only agy is installed. An installed copy you have not edited is replaced on update, as before.
- The first run after the update reads the logs again (the cache of parsed logs changed).

### Fixed
- A session's money lost can no longer be more than it spent: when its causes in the window add up to more than its spend (two causes can count the same tokens), each of its causes is scaled down by the same factor to the spend. `leak --json` says so (`info.capped`: sessions and amount taken off; `capped_from` on each such session). In the logs we tested no session reached its spend (the largest share was 56%), so no number changed. A comparison with a record saved by an earlier version can show such a session's cut as an improvement once.

## [0.1.14] - 2026-11-26

### Changed
- The first run (with nothing cached yet) uses far less memory with large Codex logs: about 1.1 GB instead of about 8.4 GB in a test with 1,555 log files in the report's period, because Codex log files are now read line by line instead of being held in memory whole. In exchange it uses more processor time, since each line is read twice, so the first run can take up to about 15% longer. Results are unchanged.

### Fixed
- Codex: a sub-agent's log copies its parent's records, and those copies were also kept in the list of events used to explain cache resets (new user turns, developer messages, settings and model changes), because the log's own thread id was read from its file name one character short. They are now left out, as they already were everywhere else. In the logs we tested, no number in the reports changed: the cause shown for a cache reset could only differ when a copied record is timed after the sub-agent's first own response, and the amounts stay the same. The first run after the update reads the logs again.

## [0.1.13] - 2026-11-26

### Fixed
- Unused skills (Codex): a skill used through a relative path in a call that runs in its skills folder, home or `$CODEX_HOME` (`cd …/skills && python foo/run.py`, `../foo/run.py` from a sibling skill, `-C` after `env`, `make`, `git` or `tar`, or the call's working folder: `workdir` or `cwd`, also in a code-mode script, and the command's recorded `cwd`), a folder named only that way with characters a plain-text key cannot hold, a custom-root skill named by a `file:///` URL, a custom-root skill named late in a very long session, and a skill shown only by a `world_state` entry under a custom root were reported as not used. A `file:` URL's percent escapes are all decoded.
- A test that changed the clock's time zone while its local web server could still read it failed under `go test -race`; each case now runs on its own.

## [0.1.12] - 2026-11-26

### Added
- "Your setup" shows the Claude Code skills not used in the period, under the skill list, even when the list is within its budget: how many of the listed skills, their share of the list's characters, and the unused ones by plugin ("none of this plugin's 3 skills was used in the last 30 days"), with the official way to turn them off. Uses count from every log file of the period (automations and sub-agent threads included): a Skill call, a command you typed or a skill you picked, and for Codex a tool call naming the skill's folder. Shown when at least 20 sessions in the period recorded the list. When the list is over its budget, the fix says the same.
- The same "Unused skills" row for Codex, from the list Codex sent and the skills picked or whose folder a tool call named, with Codex's own way to turn them off (`[[skills.config]]`, `enabled = false`).
- When half or more of a tool's listed skills went unused, a card at the end of Other things worth fixing and one line in the terminal summary; never among the first three fixes or in the rating.

### Changed
- A skill started by typing its command now counts as a use, as well as the agent's skill call, so "used least first" and "not used" count both.
- "Used least first" (the skills whose descriptions were dropped) now counts uses in every log file of the period, automations and sub-agent threads included.

## [0.1.11] - 2026-11-25

### Added
- The two cards on the report's first screen show the rating cut-offs on their scale (10% and 25% of sessions; 5% and 15% of spend), so you can see why a number is Good, Fair or Poor.

### Fixed
- Look things up said money lost to habits is Good "under 5% of spend"; the rating counts exactly 5% as Good, and the table now says "5% of spend or less".

## [0.1.10] - 2026-11-24

### Added
- The example site has a favicon and a link-preview image (English and Korean), so a shared link shows a card.

## [0.1.8] - 2026-11-23

### Added
- "Your setup" in the basic report: each tool's skill list and instruction file against the line its own docs publish (Claude Code: skill descriptions dropped from the list, `CLAUDE.md` over 200 lines; Codex: `AGENTS.md` at `project_doc_max_bytes`). An item over its line is a fix, ranked after the firm and measured fixes; every item is a row in Look things up, with the tool's page. Offline, no model call; see docs/privacy.md for what is read.
- A new cause in "money wasted by habits": screenshots (and other images) left in the conversation, shown as an estimate ("about $X"). Each image is billed again with every later request until compaction; only those re-reads are counted (never taking the screenshot or its first read), from the image's size in its header and each vendor's published token rule, bounded by the logged usage.

### Changed
- Cost records now name the set of causes they counted, and are saved under a new file name that 0.1.7 does not read. A cost saved by 0.1.7 or earlier is not compared with this version's numbers ("this version counts one more cause").
- `leak --json` gained `cause_set` (2 in this version); `compare` says when two files count different causes and then compares each cause on its own.
- The Windows installer downloads faster in Windows PowerShell 5.1: it no longer draws a progress bar during the download, which slowed it several times over. Your session's own progress setting is left as it was.

## [0.1.7] - 2026-11-23

### Changed
- "Compared with" is rebuilt on records. The in-depth card compares with your last in-depth check made the same way (selection, scope, window length, judging model family, rubric; at most 60 days old; no shared session), labelled with its date ("vs 1 Sep check"); a heavy user whose checks cover the 50 most recent sessions now gets a comparison too. The cost card compares with the previous period from the logs ("vs prior 30 days"), or, when Claude Code has deleted them, with an earlier report ("vs 1 Sep report").
- Each card line always shows both rates and its baseline; the word Better or Worse appears only when the change is bigger than normal swings for that many sessions (twice the standard error and a Fisher exact test, p < 0.05). The in-depth card line needs 15 checked sessions on each side. "Similar" is gone. The detail lists problem kinds as counts, with each side's number of sessions and the baseline's dates.
- A first visit says "Next report compares with this one." instead of blaming deleted Claude Code logs.

### Added
- After each in-depth check, a numbers-only record per tool in `compare/checks.jsonl` (see docs/privacy.md). Results of checks made with 0.1.5 or 0.1.6 are turned into records when it is safe to assume they used the defaults, so a later report can compare with them.

## [0.1.6] - 2026-11-23

### Added
- `self-update --check` prints the one command that updates this copy, chosen from where the program is installed: Homebrew (`brew update && brew upgrade agent-leeway && agent-leeway install-skills`), Scoop (`scoop update; scoop update agent-leeway; …`, or `-g` in an administrator terminal for an install for all users), the one-line installer (on Windows in a form that also runs from bash and cmd), or the Releases page. `--json` prints `{current, latest, newer, method, command, url}`, or `{"error": …}` when the check fails; `--lang ko` speaks Korean.
- Asked to update, the skill runs that command and reports the new version. Nothing checks for updates unless you ask.

### Fixed
- `self-update --check` trusts only a well-formed release tag and this repository's release page; anything else is a failed check, and GitHub's rate limit is named as such.
- `leak` no longer compares with the previous window when Claude Code has deleted part of its logs, the same rule the report uses, and says why. `leak --tool codex` keeps its comparison.

## [0.1.5] - 2026-11-23

### Added
- The report compares this period with the previous period of the same length: one line per card on the first screen ("✓ Better · 33% → 21%") and, in the whole picture, the rates that changed most. It is shown only when the comparison is sound (enough spend and sessions; for the in-depth side, the same judging model and rubric and enough checked sessions in both periods), and otherwise the whole picture says why.
- An example report site, built from made-up sessions with the released binary and published on GitHub Pages at each release: https://mango-juice.github.io/agent-leeway/ (Korean: https://mango-juice.github.io/agent-leeway/ko/). `site/` holds how it is made; CI builds and checks it on every change.

### Fixed
- English report text no longer says "in 1 sessions" or "1 event(s)": counts of one read in the singular, others in the plural.

## [0.1.4] - 2026-11-23

### Fixed
- A Codex "error" item (a non-fatal notice such as codex-cli 0.169.0's "Model metadata for `gpt-6.2-astra` not found") no longer stops the in-depth check as if it were a tool call. The notice is shown once (masked, capped); the session is judged when the turn completes and fails normally when the turn fails. Real tool calls still stop the run.
- Judge failure lines name the underlying error text for both CLIs, and two failed calls in a row name the last error.

### Added
- `drift --debug-log` (or `LEEWAY_DEBUG=1`) writes a diagnostics file without session text; a failed run points to it. The bug-report form asks for it.
- The judging model is chosen per tool from `judges.json` (checked versions first, then a newer version of the same family, then the CLI's default). The dry run names the expected judging model; a model refused during a run stops it and asks before another model judges (exit code 4 with `--yes`). The report names the model and marks versions not yet tested. A session checked by any model under the same rubric is not checked again (`--recheck` does).
- A one-line note when a judge CLI is older than the tested version; for Codex below 0.171.0 it says what updating gives.

### Changed
- The summary and report now use two names: the basic report (cost only) and the in-depth check (whether the agent did what you asked). `report` opens with what the basic report covers and ends by asking whether to run the in-depth check.

## [0.1.3] - 2026-11-23

### Changed
- When some sessions have not been checked for whether the agent did what you asked, the report's summary starts with the check-up's two parts and their state ("1) Checking money lost to habits: done. 2) Checking whether the agent did what you asked: not checked yet (176 Codex sessions)"), the report's card says so in plain words, and `report --json` gives `parts`. The skill leads with that state, then the cost result, what the second part finds and what it takes, then asks.
- `--max-sessions` counts sessions not checked yet, so a second run continues with older sessions instead of finding the most recent ones already done.
- The dry run ends its session list with a count by project for all sessions it would check.

### Fixed
- In the terminal and Markdown summaries, a finding from both tools cites both tools' sources instead of only the Claude Code docs.

## [0.1.2] - 2026-11-23

### Fixed
- A fix built on a repeated request now gives the size of its problem first and the repeated request second ("In 12 of 50 sessions it ignored what you had already said. Of those, 2 had the same request: ..."), so fixes ranked by problem size no longer look out of order when a smaller problem has a larger repeated request.
- Asking an agent for a report now leads to an offer to run the in-depth check. `report` ends its summary with the sessions in the period that were never judged and the dry-run command to see them, and `report --json` gives the counts per tool. The skill runs the report for its own tool, shows the dry run, and asks before judging. With `--tool`, the report leaves out the other tool's drift results and says how to see them.
- The short source label and the one-line reason under each piece of advice follow the finding's tool: a Codex finding cites the Codex or OpenAI docs (or our own measurement, labelled so) instead of the Claude Code docs; a cost finding from both tools says "Official docs" and lists both in its panel.
- The drift dry run ends with how to judge fewer or other sessions (`--max-sessions`, `--since`, `--project`), and the skill offers a smaller run when it asks for approval.

## [0.1.1] - 2026-11-23

### Added
- Homebrew and Scoop installs from this repository, which is also the tap (`Formula/`) and the bucket (`bucket/`):
  - `brew tap mango-juice/agent-leeway https://github.com/Mango-Juice/agent-leeway`, then `brew install mango-juice/agent-leeway/agent-leeway`.
  - `scoop bucket add agent-leeway https://github.com/Mango-Juice/agent-leeway`, then `scoop install agent-leeway`.
  - Both install the released binaries, checked against the release's SHA-256 sums.
  - Publishing a release updates both files from that release's `checksums.txt` (a workflow commit by github-actions[bot], no personal token).
- The one-line installers (`install.sh`, `install.ps1`) finish by adding the skill for Claude Code and Codex when their folders exist (`agent-leeway install-skills --auto`), print what they wrote and how to undo it, and end with the next step: ask your agent for a "leeway report". `LEEWAY_NO_SKILLS=1` skips the skill. A failure of this step leaves the program installed. Homebrew and Scoop print a note to run `agent-leeway install-skills` once.
- `npx skills add Mango-Juice/agent-leeway` finds the skill: the repository copy moved from `skill/` to `skills/agent-leeway/`, where the skills CLI looks.

### Changed
- `install-skills` prints one line per agent with the file it wrote and the command that undoes it. When a skill folder is a link to another copy of this skill (as `npx skills add -g` makes for Claude Code), the link is replaced by a folder of its own, so each agent keeps its own copy. A link to any other skill is left alone.
- When agent-leeway is not installed, the skill tells the agent to show the install line and ask before running it.
- The READMEs are shorter. Install details, commands and settings, how the checks work, and privacy moved to `docs/install.md`, `docs/commands.md`, `docs/how-it-works.md` and `docs/privacy.md`. The validation summary moved to `docs/validation.md`.

### Fixed
- With no drift results in the period, the report and the terminal summary no longer say "0 of 0 sessions". They say that the in-depth check has not been run, give the command to run it, and say that the rating rests on cost only.
- `drift` and `report` follow `--lang` (and the detected language) for every interface line, including the pre-run text, progress, folder notes and the privacy line.

## [0.1.0] - 2026-11-22

### Added
- First public version: a single executable for macOS, Linux and Windows (x64 and arm64).
- `leak`: mechanical cost leaks from local Claude Code and Codex logs, by cause and habit, priced from a built-in price table with sources (`prices`, `prices --edit`).
- `drift`: judges recent sessions against the bundled rubric v2.1, through each session's own provider CLI.
  - The 50 most recent sessions by default (`--max-sessions`).
  - An optional `--budget`.
  - An estimate and a confirmation before any call.
  - `--write-inputs` to read the exact judge input first.
  - From the skill, only the calling tool's sessions (`--tool claude` or `--tool codex`; `--tool all` for both). From a terminal, both tools.
  - Summaries and suggested sentences in the language the user writes in; field names and quotes unchanged (judged text `v2.1-cf92779d+t2`).
  - A check of the judge CLI before the first call: every lock-down flag must exist. Tested with Claude Code 2.1.329 and codex-cli 0.171.0.
  - Sessions longer than 160,000 characters are judged with the middle omitted; this is recorded and reported.
  - Results and reports say "custom rubric" when the rubric text is not the bundled one.
- Grouping by meaning: after judging, one call per tool groups the judged problems into themes ("you had to say this in N sessions"). On by default for both tools; `--no-grouping`, `--grouping`, `--group-only`, settings.json `"grouping"`.
- `report`: one page with an overall rating, the three changes that would help most with their sources, what is going well, where the agent went off and where the money went, and a look-up section. A self-contained HTML file, a Markdown file and a terminal summary, in English or Korean (`--lang`).
- Keys and tokens in displayed excerpts and summaries are masked (rules based on the gitleaks default set).
- Direct conversations are told from automation by the launcher fields the logs record, with the lists configurable in settings.json `"origin"`; sessions with an unknown launcher are counted as uncertain and reported.
- `leak` and `drift` note when the price table is over 90 days old or a listed promotion has ended.
- `compare`, `idle`, `rubric`, `prices`, `privacy`.
- `install-skills` / `uninstall-skills`: one skill for Claude Code and Codex.
- `self-update --check`. It downloads nothing.
- Install scripts for macOS/Linux (`install.sh`) and Windows (`install.ps1`). Both verify checksums and need no administrator rights.
