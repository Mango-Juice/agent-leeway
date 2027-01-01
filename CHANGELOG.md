# Changelog

All notable changes to Leeway (`agent-leeway`) are recorded here. Versions follow [Semantic Versioning](https://semver.org/).

## [0.4.4] - 2027-01-02

### Fixed
- HTML report: in a window about 860 to 1,280 px wide, a click on **Copy** could jump to another section instead of copying. An invisible label lay over the button.
- HTML and Markdown report: without an in-depth check, "How sessions were checked" no longer says that models read each session. After a check it speaks of the checked sessions only.
- HTML and Markdown report: the Antigravity CLI table of text re-read is left out when there is nothing in it.
- HTML report, easier to read: the scale on the first screen keeps its text size in narrow windows, and "Too early" no longer fills the screen. Sessions that unfold have an arrow. The explanation under a session and the title of the window with the examples are larger.
- HTML report, clearer contrast: the keyboard focus ring in the dark boxes, highlighted words in dark mode, and the first habit to fix when printed.
- HTML report, layout: a command no longer breaks inside an option, a Korean ending stays on the line of its number or bracket, the text beside a session's verdict wraps less on a phone, and uneven spacing is fixed.

## [0.4.3] - 2026-12-31

### Fixed
- The in-depth check is priced at the list prices in force at the time of each judge call. It ignored a price change with a date: from 2027-01-01 judging with Gemini 3.8 Flash would have been shown, and counted against `--budget`, at half its price. The estimate before a check uses the prices of that moment. Amounts already stored stay as they are.
- `idle` prices resuming a session at today's prices, too. No Claude or Codex price in the built-in table changes on a coming date, so this only matters with a price table of your own that has such a change.
- `agent-leeway prices` shows the prices in force today, and a change still to come with its date. It ignored such changes, so from 2027-01-01 it would have shown the old price of Gemini 3.8 Flash.

## [0.4.2] - 2026-12-30

### Changed
- Judging with agy (`--model agy=agy`): your own agy setup no longer reaches the judge. `GEMINI.md`, `AGENTS.md`, rule files, skill descriptions and MCP tool names used to be part of every judge run, and your agy hooks, those of plugins included, ran in it: they were given the text being judged and could add their own. All of this could change verdicts. Verdicts already stored stay as they are, and nothing marks which of them were affected.
- Judging with agy: if a hook still adds text to a judge run, Leeway does not use that answer. The check stops and says how to keep the hook out.
- Judging with agy: agy itself now also refuses the judge's requests to your MCP servers, even if Leeway's hook that denies every tool cannot run. That hook already stopped them. agy still starts the servers.
- Judging with agy: an agent named `leeway-judge` in a folder above Leeway's cache, when that folder is in the same repository, could take the judge's place and leave out the hook. The judge agent now has a random name.
- Judging with agy works with a relative `--cache` folder. The check used to stop after the first judge run.
- The warning about an older Antigravity CLI no longer says "Antigravity CLI CLI".
- Judging with agy: the locks that keep a judge run from using tools were checked on agy 1.6.5, so the plan no longer warns about that version. One of them, agy's permission mode, had no effect on file edits and commands because agy starts in auto mode; Leeway now turns auto mode off. No tool ran in a judge run with all locks on.

## [0.4.1] - 2026-12-30

### Fixed
- When `drift --recheck` does not reach every session, its plan no longer suggests `--recheck` as if it had not been given. It says how many sessions keep their earlier result and that another `--recheck` judges them.
- `idle` prices a long Codex session by its own model. When the last turn was long, it did not find the model and used the price of a much more expensive one.
- `idle` marks a price taken from another model, when the log names no model or the price table does not know it: `assumed price, that of ...`.
- `idle` names a session by the project it started in, as `leak` does, also when the session moved to a subfolder. If the log begins with a very long record (over 256 kB, such as a pasted picture), a Claude Code session is named by the folder it was in last, and a Codex session is shown as `unknown`.
- When saving a result of the in-depth check was cut off midway, for example by a full disk, the next result is no longer lost with it.
- "Your setup" in the report: when a project's `CLAUDE.md` and your personal one are both over the line, the report now names your personal file. It said "Also over the line: ." with no name.
- When the stored results of earlier in-depth checks cannot be read, for example for lack of permission, `drift` says why and stops before it judges anything. It used to take them for missing and could judge, and charge for, the same sessions again. `report` says that it leaves them out.
- The same holds for the stored groupings of problems, but only for a run that may group: `drift --no-grouping` checks as usual and says that the earlier groupings are left out. `drift --dry-run` shows the plan and says that a real run would stop.

### Removed
- The hidden command `debug-dump`, which wrote the program's intermediate tables to compare two versions of it. No report used it.
- The report no longer compares with an in-depth check made by 0.1.6 or earlier. Those versions kept no record of a check, and the report rebuilt one from its results. The results themselves are still shown, and records already rebuilt still count. Without one, a check is compared only once there is an earlier one, made after the upgrade, that shares no session with it: with the default 30 days there may be no comparison for a month or more after the upgrade.

## [0.4.0] - 2026-12-28

### What you will notice after upgrading
- **The in-depth check uses new judging rules (v2.2).** They are meant to give fewer wrong "serious" problems without missing real ones; how far that was shown is at the end of this list. The main changes:
  - A small problem becomes serious by repetition only when you pointed it out or corrected it at least three times. The program counts the messages the judge quotes.
  - For a serious problem the judge has to name the reason. A question of yours about the next step, a change of your own mind and a reminder sent while the agent works are no problems of the agent.
  - Breaking an instruction on how to write (punctuation, tone, format, length, language) is a problem only when you objected to it. One on how to work, such as a limit on testing, still counts without a word from you.
  - For Claude Code and Antigravity CLI sessions whose log does not keep the instruction files, the check reads your current ones. A problem that rests on nothing but such a file, and that you never objected to, is left out: the rule may be newer than the session. The report and the summary of `drift` say how many were left out.
  - Asking for an action on a named target is approval for it.
- **Nothing is judged again by itself** when you use the bundled rules. Sessions judged with the earlier ones (v2.1) keep their results and count as checked. While a report shows results of both, it says how many come from the earlier rules, and it does not compare with the previous period: with the default 30 days there may be no comparison for a month or more after the update. `drift --recheck` judges them with the current rules. If you come from a version before 0.3.0, the sessions that 0.3.0 checks again (below) are still judged again.
- **Logs are read again once** on the first run after the update, so that run takes longer. It costs nothing.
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

## Earlier versions

Their full notes are in [the changelog as of 0.4.0](https://github.com/Mango-Juice/agent-leeway/blob/v0.4.0/CHANGELOG.md).

- **0.2.4** (2026-12-22): prices for GPT-6.3 Astra and Gemini Helium.
- **0.2.3** (2026-12-01): wording of the skill.
- **0.2.2** (2026-11-30): "Your setup" rows for Antigravity CLI rule files; results that cannot be written are said and stop the check.
- **0.2.1** (2026-11-30): Antigravity CLI sessions are judged only with a judge you choose.
- **0.2.0** (2026-11-29): Antigravity CLI logs; no cost rating under $5 of spend or 10 sessions; the running conversation is not judged.
- **0.1.14** (2026-11-26): far less memory with large Codex logs.
- **0.1.12**, **0.1.13** (2026-11-26): unused skills in "Your setup".
- **0.1.10**, **0.1.11** (2026-11-24, 2026-11-25): rating cut-offs on the first screen's cards; icon and link preview of the example site.
- **0.1.8** (2026-11-23): "Your setup"; the cost of screenshots left in the conversation.
- **0.1.5** to **0.1.7** (2026-11-23): comparison with the previous period and with the last in-depth check; `self-update --check` names the update command.
- **0.1.1** to **0.1.4** (2026-11-23): Homebrew and Scoop; `drift --debug-log`; the judging model chosen per tool.
- **0.1.0** (2026-11-22): first public version.
