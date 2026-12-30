// Package messages holds all user-facing text. Templates have places like {name} and {usd:,.2f}, which
// py.Format fills. A translation replaces the values only.
package messages

var Automation = map[string]string{
	"auto:heartbeat":     "Codex automation (heartbeat turns injected into an existing thread)",
	"auto:goal":          "Codex goal auto-continuation",
	"auto:codex_exec":    "non-interactive codex exec runs",
	"auto:agent_opened":  "sessions opened by an agent",
	"auto:worker_marker": "worker sessions started by an orchestrator (worker marker in the prompt)",
	"auto:app_request":   "sessions whose first request an app wrote (an Orca automation run or event)",
	"auto:headless":      "headless claude -p runs",
	"auto:originator":    "Codex sessions started by another program",
}

var AutoTips = map[string]string{
	"expiry":      "Each run continues the same thread after a long gap, so the expired context is cached again ({times}, ${usd:,.2f}). Run each time in a new thread, or pass the needed context as a short summary file.",
	"loops":       "Within a run, the same command repeated or failed again {times} (${usd:,.2f}). Poll less often or check once, and tell the automation to give up until the next run after a failure.",
	"reset_known": "Model, reasoning effort or tools changed during runs ({times}, ${usd:,.2f}). Pin model and effort in the automation settings.",
	"other":       "Re-reads and long outputs ${usd:,.2f}: fix which files to read and how to summarize output in the automation prompt.",
}

var Causes = map[string][2]string{
	"expiry":        {"Cache expired (resumed after a long break)", "Resumed {n} times after a gap longer than the prompt-cache lifetime (Claude Code: 5 minutes or 1 hour, as each cache write records; Codex: 30 minutes on GPT-5.6 and later). After a long break, leave a short summary and start a new session instead."},
	"reset_known":   {"Cache rewritten mid-session (after a model/settings/tool change)", "The cache was rewritten right after {detail} ({n} times). Choose model, reasoning effort and tools when the session starts and do not change them midway."},
	"reset_unknown": {"Cache rewritten mid-session (cause unknown)", "{n} rewrites with no preceding event in the log; most likely server-side cache eviction. Nothing to fix (amount recorded only)."},
	"repeat":        {"Same command repeated (3rd run onward)", "{n} calls ran a command for at least the third time. If it is status polling, have the agent wait for a completion signal. Your instructions should say to stop before running the same command a third time: add the rule if it is not there, enforce it with a hook if it is."},
	"fail":          {"Consecutive failures", "{n} calls failed right after another failure. A rule to stop and report the cause after two failures in a row is meant to break the loop: add it to your instructions if it is not there, enforce it with a hook if it is."},
	"reread":        {"Unchanged file read again", "{n} calls re-read the same range of a file that had not changed. Put the key file locations and layout in the first request."},
	"oversize":      {"Oversized tool output (over 10k tokens)", "{n} tool outputs over 10k tokens entered the context and were re-read by every later response. Have logs and test output tailed or summarized."},
	"image":         {"Screenshots left in the conversation", "Screenshots and other images stayed in the context and were re-read by every later response until compaction ({n} in all). Taking them is fine; once the visual check is done, compact or start a new session."},
}

var Cli = map[string]string{
	"since_format":     "--since format: 30d, 2w, 12h",
	"rubric_exists":    "{path} already exists; nothing was changed. Use another name, or add --force to replace it (the old file is kept as a backup).",
	"rubric_backed_up": "Kept the previous file as {path}.",
	"rubric_copied":    "Copied the rubric to {path}. Edit it, then pass --rubric {path} or set \"rubric\" in the settings file.",
	"rubric_file":      "Rubric file: {path} ({ver})",

	"leak_prev_gone":     "Claude Code deleted its older logs, so there is no comparison with the previous window.",
	"leak_prev_gone_agy": "The Antigravity CLI logs do not reach back over the previous window, so there is no comparison with it.",
	// self-update --check
	"upd_no_replace":    "{name} does not replace itself. Run `{name} self-update --check`: it prints the one command that updates this copy.",
	"upd_failed":        "Could not check for a newer version: {err}",
	"upd_current":       "{name} {cur} is up to date.",
	"upd_newer":         "A newer version is available: {vs} (you have {cur}). Release notes: {url}",
	"upd_newer_short":   "A newer version is available: {vs} (you have {cur}).",
	"upd_run_installer": "To update, run the installer again (it also refreshes the skills):",
	"upd_run_pkg":       "To update, run (it also refreshes the skills):",
	"upd_lag_homebrew":  "The Homebrew formula is updated a few minutes after a release is published. If Homebrew still says agent-leeway is up to date, try again a little later.",
	"upd_lag_scoop":     "The Scoop manifest is updated a few minutes after a release is published. If Scoop still says agent-leeway is up to date, try again a little later.",
	"upd_run_admin":     "To update, run this in a terminal opened as administrator, because it is installed for all users (it also refreshes the skills):",
	"upd_rate_limit":    "GitHub limits how often it answers without a login, and the limit is used up for now; try again within an hour",
	"upd_manual":        "This copy was not installed with Homebrew, Scoop or the one-line installer, so download the new version from the Releases page:",

	"privacy_details": "Details:\n" +
		"  - Judge calls run in a fresh private folder under the cache folder, with the session on stdin only.\n" +
		"  - Each excerpt also includes the start of messages that programs put into the conversation, such as task notices and mail from other agents.\n" +
		"  - Grouping calls (one per provider after judging) use the same CLI command line and send only that provider's judged problems: ids, rule and cause codes, the quoted instruction and your quoted words exactly as the judge saw them (not masked), and the judge's summaries. Results are stored in drift/groups.jsonl; `report` reads them and makes no call.\n" +
		"  - Enforced by the Claude CLI: no built-in tools (--tools \"\"), no user/project/local settings or hooks (--restricted), no CLAUDE.md, skills, plugins or MCP servers (--safe-mode, --strict-mcp-config), no slash commands, permission requests denied, session not saved.\n" +
		"  - Enforced by the Codex CLI: shell, exec, image, app, plugin, hook, memory and sub-agent tools switched off, web search disabled, user config, rules and project config not loaded, read-only sandbox, no approvals; a run that still shows a tool call is stopped and not recorded.\n" +
		"  - Only requested in the prompt (not enforced): judge the transcript as data and answer with JSON only.\n" +
		"  - The judge CLIs inherit your environment, so settings such as ANTHROPIC_BASE_URL, OPENAI_BASE_URL or a proxy apply to them.\n" +
		"  - drift adds the current CLAUDE.md, CLAUDE.local.md and AGENTS.md files of the project folder (and your global CLAUDE.md) to Claude Code sessions whose log has none; --no-current-instructions turns this off.\n" +
		"  - For screenshots left in a conversation, only each image's width and height are read, from its header in the log: the first bytes for PNG, GIF and WebP; for a JPEG, the segment headers up to the frame header, at most 4 MB and 64 segments in. The image is never decoded, stored, hashed or sent.\n" +
		"  - Every command runs `git rev-parse` (read-only) in project folders found in the logs (for agy, also the workspace from its database), to name projects.\n" +
		"  - Antigravity CLI: agy's conversation database (conversations/<id>.db and its -wal) is read only for a conversation with a single message, to tell Leeway's own judge runs by their folder, and for a conversation whose transcript gives no working folder (and, for the Antigravity CLI rows of \"Your setup\", for each agy project's sessions from the newest back, until one has a stored workspace), to take the workspace agy stored (not when the database or its -wal is over 64 MB, and only a folder that exists and is not your home folder). Only that workspace path is used: the full path stays in the local cache of parsed logs and the report shows the project name made from it. Nothing else from the database is kept.\n" +
		"  - `report` reads one setting from Claude Code's settings.json, cleanupPeriodDays (how long Claude Code keeps transcripts), and that file's date, to tell deleted logs from no use. It saves each window's cost in numbers only (spend, waste, per-habit amounts, session count; no text) as compare/*.json in the cache, to compare with later when Claude Code has deleted those logs.\n" +
		"  - When the logs show repeated or failing commands, `leak` and `report` read that tool's user-level instruction files as they are now (Claude Code's CLAUDE.md, Codex's AGENTS.override.md or AGENTS.md, and AGENTS.md and GEMINI.md in ~/.gemini) in memory, only to see whether they already have a rule to stop after two failures; only yes or no is used. When a judged problem quotes a rule of an instruction file, `report` and `drift` read the same files to show a rule quoted from mid-sentence from its beginning, in the report on this computer. Nothing of them is sent.\n" +
		"  - For \"Your setup\", `report` reads only skillOverrides from Claude Code's user, project and local settings.json, and only the project_doc_max_bytes line of Codex's config.toml. For the Antigravity CLI rows it reads, when the report is made, the workspace agy stored for each agy project (from the conversation database, as above). From there up to the repository root and in ~/.gemini it reads AGENTS.md, GEMINI.md and rules/*.md whole in memory, to count their bytes and read the frontmatter at the top of each file in rules/, and sees whether a rules.json is there; from the repository root's .gemini/config.json, read whole, it uses only the value personal_customization_dir, fills in your user name and sees whether that folder exists. Included files are not opened. Only file names, byte counts and why a file was flagged are kept, in the report only. From the logs it uses skill counts, the names of skills listed without a description, the names of the skills you invoked and how many times, CLAUDE.md line counts and paths, and the AGENTS.md size and whether it ends with a line break; for Codex, the listed skills' names and folders, and from tool-call inputs the folder names after a skills or .system folder and the folders holding a SKILL.md or scripts (only names of letters, digits and . _ - + @), and unsalted 64-bit hashes of the folder paths they pass through and of the folder a call runs in joined with up to the first three parts of a relative path in it (to recognize a skill's whole path; a known path can be hashed and compared). No command or other text is kept. These stay in the local cache of parsed logs and in your report, never in the comparison records.\n" +
		"  - After each in-depth check, drift appends a numbers-only record per tool to compare/checks.jsonl in the cache. A record holds counts, the judging model and rubric, the window, how sessions were chosen, the scope, and the dates and session ids of the checked sessions (stored as they are; the results cache already holds them). One project is stored as a hash of its name with a random salt made once per install (compare/salt), never the name. Each report also saves its cost in numbers (with the largest single session's share) as compare/*.json. No text, no paths; records older than 400 days are deleted.\n" +
		"  - LEEWAY_JUDGE_CMD, when set, replaces the judge CLIs with a local program (drift says so); LEEWAY_RELEASE_API changes where `self-update --check` asks.\n" +
		"  - Prices come from a local table ({prices}); nothing is fetched.",
	"privacy_agy_off":       "{dir} and {orca}, the agy homes of the Orca app (not read: no such folder exists, or settings.json says \"agy\": false; --tool agy reads them)",
	"privacy_agy_places":    "{dir} and {orca}, the agy homes of the Orca app ({n} found now; * is 32 hexadecimal characters, one home per chat). In those homes only the conversations' transcripts and databases are read, no other file",
	"privacy_paths":         "Cache: {cache}\nReports: {reports}\nSettings: {settings}\nClaude Code logs: {claude}\nCodex logs: {codex}\nAntigravity CLI logs (experimental): {agy}\nagy judging (only when agy is chosen as the judge, --model agy=agy or settings.json \"judge\"): its run folder {agyjudge} (an agent that is given no tools, and a hook that denies every tool; blocked tool attempts in {agyhook}), each run's checks in {agylog} (ids and counts, no text); every judge run is also saved in agy's own conversation list",
	"folder_read":           "Read {tool} logs: {dir} ({n:,} session files, {w:,} touched in this window)",
	"folder_absent":         "No {tool} logs at {dir} (folder not found; {tool} is skipped).",
	"folder_missing":        "The {tool} log folder {dir} does not exist. Check --claude-dir / --codex-dir / --agy-dir, settings.json and CLAUDE_CONFIG_DIR / CODEX_HOME / LEEWAY_AGY_DIR.",
	"folder_unreadable":     "The {tool} log folder {dir} cannot be read: {err}",
	"folder_sub_unreadable": "  {n} subfolders could not be read and were skipped.",
	"no_logs":               "No Claude Code, Codex or Antigravity CLI session files were found. If your logs are elsewhere, pass --claude-dir / --codex-dir / --agy-dir (or set CLAUDE_CONFIG_DIR / CODEX_HOME as your agents do).",
	"none_in_window":        "No session file was touched in this window; the newest is from {date}. Try a longer --since, e.g. --since 90d.",
	"claude_retention":      "Note: Claude Code deletes transcripts after 30 days by default (cleanupPeriodDays); the oldest one here is from {date}, so the part of the window (or of the comparison window) before it has no Claude Code data.",
	"reading":               "Reading {n:,} log files (the first run takes longer; later runs use the cache) ...",
	"skip_more":             "  ... and {n} more",
	"skip_unreadable_n":     "Skipped {n} log files that could not be opened.",
	"broken_lines":          "Note: {n} log lines were not JSON objects (often a session still being written) and were skipped.",
	"unknown_records":       "Note: {n} log records of a type this version does not know were ignored ({kinds}). A newer agent version may log differently; please report it.",
	"settings_unreadable":   "Warning: {path} could not be read ({err}); its settings may not apply.",
	"prices_unreadable":     "Warning: {path} could not be read ({err}); the built-in table is used.",
	"settings_trailing":     "Warning: {path} has more text after its settings; only the first JSON object is used.",
	"compare_unsaved":       "Warning: a comparison record could not be saved ({msg}); until the cache folder can be written, later reports may not compare with this run.",
	"usage_format_changed":  "Warning: {n} Codex logs record token usage only in a newer format this version does not read; their spend is missing from the totals.",
}

var Compare = map[string]string{
	"head":         "Leak per $100 of spend by cause (before -> after). USD at API list prices.",
	"windows":      "Windows: from {a} / from {b} · spend ${ta:,.2f} -> ${tb:,.2f}",
	"line":         "  {x:7.2f} -> {y:7.2f}  ({d:+.2f})  count {na:,} -> {nb:,}  {label}",
	"total":        "  {x:7.2f} -> {y:7.2f}  ({d:+.2f})  total",
	"habits":       "By habit, all sessions (direct and automation): per $100 of spend (before -> after)",
	"lengths":      "Window lengths: {a:.1f} days -> {b:.1f} days",
	"warn_lengths": "Warning: the windows have different lengths; compare the per-$100 rates, not the spend.",
	"warn_overlap": "Warning: the windows overlap, so the same responses count in both.",
	"habit_line":   "  {x:7.2f} -> {y:7.2f}  ({d:+.2f})  {label}",
	"origin":       "{name}: spend ${a:,.2f} -> ${b:,.2f}, leak per $100 {x:.2f} -> {y:.2f} ({d:+.2f})",
	"auto_line":    "    ${a:,.2f} -> ${b:,.2f}  {label}",
	"warn_causes":  "The two files count different causes (this version counts one more cause), so the total and the habits are not compared; the lines above compare each cause on its own.",
	"caveat":       "Note: a change in how you work (kind of task, model, session length) moves these numbers regardless of habits.",
}

var Drift = map[string]string{
	"no_cli":                 "Warning: the {tool} CLI was not found; {tool} sessions cannot be checked.",
	"wrong_provider":         "{tool} sessions are judged only by a {tool} model (got {tier}).",
	"lower_tier":             "Warning ({tier}): {msg}",
	"none":                   "No direct-conversation sessions with requests in this window.",
	"head":                   "In-depth check · {n} sessions ({scope}, most recent first{limit}) · rubric {ver}",
	"scope_direct":           "direct conversations",
	"scope_all":              "direct conversations and automations",
	"limit":                  ", at most {n}",
	"resumed":                "{n} sessions already checked are skipped (resuming).",
	"est_unpriced":           "  {tier}: {n} sessions, price unknown (the model has no row in the price table)",
	"est_line":               "  {tier}: {n} sessions, estimated ${usd:.2f}{ref}",
	"preflight_failed":       "Judge CLI check failed, nothing was sent: {msg}",
	"no_cli_any":             "No judge CLI is available for the {n} selected sessions: install and log in to `claude` (Claude Code) or `codex` (Codex), then run this again.",
	"no_cli_skipped":         "  {n} {tool} sessions are left out: the {tool} CLI was not found.",
	"judge_cmd_set":          "Warning: LEEWAY_JUDGE_CMD is set ({cmd}): sessions go to that local program, not to the providers' CLIs.",
	"budget_unpriced":        "The budget cap (${b:.2f}) cannot be enforced for {tier}: its model has no price in the price table. Choose a listed model, add a row to prices.json, or pass --budget 0 to run without a cap.",
	"est_upper":              "  These are upper estimates for the input: nothing is assumed to come from the provider's prompt cache. Judging the same sessions again soon after costs less, because the cache is reused.",
	"plan_line":              "{n} sessions in the window; the {m} most recent not checked yet will be checked (one judge call per session). On a subscription this counts against your plan's usage; with an API key it costs about ${usd:.2f} at list prices.",
	"cut_max":                "Only the {k} most recent of the {total} sessions not checked yet are taken (--max-sessions {k}; ties by session id). Check more with --max-sessions N, or --max-sessions 0 for all {total}.",
	"cut_budget":             "--budget ${b:.2f} (API list-price equivalent) stops the run after about {m} of the {todo} sessions to check, most recent first (ties by session id). Raise it with --budget USD, or leave it out for no dollar limit.",
	"earlier_rules":          "Of the {of} sessions already checked, {n} were judged with earlier rules ({v}). They keep their results and are not judged again. To judge them with the current rules, see the cost first: {cmd}",
	"earlier_rules.one":      "Of the {of} sessions already checked, {n} was judged with earlier rules ({v}). It keeps its result and is not judged again. To judge it with the current rules, see the cost first: {cmd}",
	"earlier_rules_left":     "Of the {of} sessions already checked, {n} keep their result of earlier rules ({v}): this run does not reach them. To judge them too, run --recheck again after it.",
	"earlier_rules_left.one": "Of the {of} sessions already checked, {n} keeps its result of earlier rules ({v}): this run does not reach it. To judge it too, run --recheck again after it.",
	"plan_again":             "Of all sessions still to check, {n} were checked before, but Leeway now reads their logs more accurately, so they need a new check.",
	"plan_again.one":         "Of all sessions still to check, {n} was checked before, but Leeway now reads its log more accurately, so it needs a new check.",
	"includes_notes":         "Each excerpt also includes the start of messages that programs put into the conversation, such as task notices and mail from other agents.",
	"includes_instructions":  "Each excerpt includes the instruction files found in the log (CLAUDE.md, AGENTS.md). For Claude Code sessions without them, the current CLAUDE.md, CLAUDE.local.md and AGENTS.md files of the project folder and your global CLAUDE.md are added (--no-current-instructions turns this off).",
	"start_smaller":          "That is a large first run. To start smaller: --max-sessions 10, --budget 2 or --project <name>.",
	"list_line":              "  {date} {tool:11} {project}: about {ktok:,.0f}k tokens ({kb:,.0f} KB)",
	"by_project":             "By project, all {n} sessions to check: {list}",
	"by_project_one":         "{project} {n}",
	"by_project_rest":        "{k} other projects: {n}",
	"list_more":              "  ... and {n} more",
	"inputs_written":         "Wrote the exact judge input of {n} sessions to {dir} (one file per session, plus system-prompt.md). Nothing was sent.",
	"none_judged":            "No session has been checked yet.",
	"est_no_ref":             " (from the length of the sessions alone; the average cost of this model has not been measured)",
	"est_ref":                " (at least ${ref:.3f} per session: the validation-run average)",
	"est_total":              "  Estimated total ${usd:.2f} at API list prices, billed to whatever account the CLI is logged in with (plan quota on a subscription, money on an API key){budget}",
	"est_budget":             ", budget cap ${b:.2f}",
	"nothing":                "No new sessions to check.",
	"state_on":               "on",
	"state_off":              "off",
	"fable_refused":          "Fable-class models are not used for judging; choose another model.",
	"group_only_conflict":    "--group-only and --no-grouping cannot be used together",
	"group_nothing":          "Grouping, {tool}: nothing to group (fewer than two sessions with problems); no call.",
	"group_unchanged":        "Grouping, {tool}: the judged problems are unchanged since the last grouping; no call.",
	"group_budget":           "Grouping, {tool}: skipped, it would go over the budget of ${b:.2f}.",
	"group_limit":            "Grouping, {tool}: stopped by a usage limit; the report uses the problems one by one.",
	"group_not_run":          "Grouping, {tool}: not run ({msg}).",
	"group_failed":           "Grouping, {tool}: failed ({msg}); the report uses the problems one by one.",
	"group_unsaved":          "Grouping, {tool}: the result could not be saved ({msg}); the report uses the problems one by one.",
	"group_done":             "Grouping, {tool}: {n} theme(s) across sessions.",
	"group_done_dropped":     "Grouping, {tool}: {n} theme(s) across sessions, {d} dropped by the checks.",
	"stale_prices":           "Note: the price table is {days} days old (read {read}); compare `agent-leeway prices` with the providers' pages, or update agent-leeway.",
	"ended_promo":            "Note: the promotional price of {model} in the price table ended on {date}; check `agent-leeway prices`, or update agent-leeway.",
	"grouping_state":         "Grouping by meaning after judging: {state}. Turn a tool off or on with --grouping claude=off (or settings.json \"grouping\").",
	"grouping_none_on":       "Grouping is off for every judged tool; nothing to do. Turn it on with --grouping claude=on or --grouping codex=on.",
	"by_tool":                "Sessions in the window: Claude Code {claude} · Codex {codex}",
	"left_out":               "{n} {tool} session(s) in the window are not judged in this run (--tool all includes them).",
	"copies_left_out":        "Left out: {n} session(s) that only repeat another session of this check (a copied or forked conversation with nothing of its own).",
	"copies_unplaced":        "{n} finding(s) of a copied (forked) conversation could not be placed in its log, so they may be counted in the other conversation too.",
	"caller_left_out":        "This conversation is still going, so it is left out of this check; a later check takes it.",
	"grouping_plan":          "After judging, {n} grouping call(s) ({tools}), about ${usd:.2f} in total: each provider gets only its own sessions' judged problems (the quotes and summaries the judge already saw) and groups them by meaning. --no-grouping skips this.",
	"grouping_plan_unpriced": "After judging, {n} grouping call(s) ({tools}), no dollar estimate (a model has no list price): each provider gets only its own sessions' judged problems (the quotes and summaries the judge already saw) and groups them by meaning. --no-grouping skips this.",
	"dry_run":                "--dry-run: estimate only, nothing checked.",
	"scope_change":           "To check fewer or other sessions: --max-sessions N (how many, most recent first), --since 7d (the period), --project <name> (one project).",
	"need_yes":               "Confirmation needed: run in an interactive terminal or add --yes.",
	"ask":                    "Proceed? [y/N] ",
	"cancelled":              "Cancelled.",
	"judged":                 "{n} checked, actual cost ${usd:.2f}{reason}",
	"stopped":                " · stopped: {reason}",
	"resume_hint":            "Run the same command again to continue; sessions already judged are skipped.",
	"resume_hint_unsaved":    "Once the cache folder can be written again, run the same command to continue; sessions already judged are skipped.",
	"stop_budget":            "budget cap ${b:.2f} reached",
	"stop_limit":             "the provider answered with a usage-limit response; stopped immediately ({msg})",
	"stop_cancel":            "cancelled (calls that were running are not recorded; rerun to continue)",
	"cli_note":               "  note from the {tool} CLI: {msg}",
	"cli_older":              "{tool} CLI {v} is older than {tested}, the version this was tested with. If checking fails, update it.",
	"debug_on":               "Diagnostics for this run: {path}",
	"debug_at":               "Diagnostics (CLI version, arguments, exit status, error messages; no session text): {path}",
	"debug_hint":             "For a bug report, run the same command again with --debug-log: it writes a diagnostics file without session text.",
	"cli_older_codex":        "Codex CLI {v} is older than {tested} and has no catalog entry for GPT-6.2 Astra. It still uses that model, with default settings. Updating Codex (codex update) gives the setup that was validated.",
	"stop_model":             "the judge CLI refused the model {model}: {msg}",
	"judge_model":            "Expected judging model: {name}",
	"model_cli_default":      "the {tool} default model",
	"model_next":             "The CLI did not accept the model, so the check stopped; the {done} sessions already checked are kept. Next model: {name}. To see what it would check: {cmd}",
	"plan_line_unpriced":     "{n} sessions in the window; the {m} most recent not checked yet will be checked (one judge call per session). On a subscription this counts against your plan's usage; there is no list price for this model, so no dollar estimate.",
	"group_refused":          "Grouping, {tool}: the CLI did not accept {model}; grouping skipped (the checked sessions are kept).",
	"no_model_left":          "No judging model is left to try for {tool} sessions: the CLI refused each one. Choose one with --model (for example --model codex=<model>); refusals are forgotten after 7 days.",
	"judge_model_tool":       "Expected judging model for {tool} sessions: {name}",
	"model_newest":           " (newest)",
	"stop_config":            "the judge CLI could not be run safely: {msg}",
	"stop_unsaved":           "a judgment could not be saved ({msg}); no further session is judged, so nothing more is spent (that call's cost is counted)",
	"stop_fail":              "two judge calls failed in a row; last error: {err} (check the cause, then rerun to continue)",
	"progress":               "  {i}/{n} {tool} {project}: {verdict} (${usd:.3f})",
	"failed":                 "  failed: {tier} ({err})",
	"result":                 "In-depth check: {n} sessions · {verdicts} · {defects} defect reports · judged by {models}{extra}",
	"result_partial":         " · {n} judged with the middle omitted (too long)",
	"result_custom":          " · custom rubric",
	"instr_current_warning":  "instructions read from the current files; they may differ from what applied when the session ran",
	"truncated":              "\n...(middle omitted)...\n",

	"stored_unreadable": "A file with the results of earlier checks cannot be read ({msg}). Going on could mean paying again for sessions " +
		"already checked, so nothing was checked. Fix the file's permissions, or move it away to start over, then run again.",
	"stored_unreadable_report": "A file with the results of earlier in-depth checks cannot be read ({msg}); the report leaves out what is in it.",
	"groups_unreadable": "The file with the groupings of earlier checks cannot be read ({msg}). Going on could mean having to pay again for a grouping already made, " +
		"so nothing was checked. Fix the file's permissions, or move it away to group again, then run again. --no-grouping checks without grouping.",
	"groups_unreadable_dry": "The file with the groupings of earlier checks cannot be read ({msg}): a real run stops before it checks anything, as it could pay again for a " +
		"grouping. Fix the file's permissions or move it away first. --no-grouping checks without grouping.",
	"groups_left_out": "The groupings of earlier checks cannot be read ({msg}) and are left out.",

	// Antigravity CLI (agy) judging. It is off by default: Antigravity CLI sessions are judged only when the user
	// chooses a judge for them, --model agy=agy (agy itself, Gemini 4 Neon Medium, on the user's agy plan) or
	// agy=claude / agy=codex (that provider), on the command line or in settings.json "judge". Each choice has its
	// consent text, shown in the plan before the confirmation; judging with agy itself starts it with agy_notice.
	"agy_off":          "{n} Antigravity CLI session(s) were not checked. Judging with agy itself is off by default (to turn it on: --model agy=agy).",
	"agy_off_why":      "The in-depth check of Antigravity CLI sessions is off by default; whether Leeway's use is permitted is for Google to decide. If you like, they can be judged with Claude Code or Codex (excerpts of your conversations go to that company), or judging with agy itself can be turned on.",
	"agy_notice":       "Check: Leeway runs your installed agy on your account. Whether this use is permitted under Google's terms is for Google to decide. https://antigravity.google/docs/faq",
	"agy_untested":     "agy {v} is not the version the judge lock-down was checked on ({tested}); its tool blocking may differ. Every call is still checked, and a tool that runs stops the check.",
	"by_tool_agy":      "Sessions in the window: Claude Code {claude} · Codex {codex} · Antigravity CLI {agy}",
	"by_tool_agy_only": "Sessions in the window: Antigravity CLI {agy}",
	"agy_consent_agy": "The {n} Antigravity CLI session(s) are judged by agy itself, on your own agy login, so they use your agy plan's usage. " +
		"Leeway asks agy to turn AI credits off for these runs and stops at the first credit or quota message. Tools are set to be blocked; " +
		"if a run shows that a tool ran, its result is dropped and the check stops. Each judge run stays in your agy conversation list; " +
		"Leeway leaves it out when it reads your logs.",
	"agy_consent_ext": "The {n} Antigravity CLI session(s) go to {provider}: to be judged, excerpts of your Gemini conversations (your " +
		"requests, the agent's last replies, counts of its commands and edited file names) are sent to {provider} through your {cli} " +
		"login, under that company's terms.",
	"plan_line_agy": "{n} sessions in the window; the {m} most recent not checked yet will be checked (one judge call per session). " +
		"They use your agy plan's usage; at API list prices that is about ${usd:.2f}.",
	"plan_line_mixed": "{n} sessions in the window; the {m} most recent not checked yet will be checked (one judge call per session). " +
		"The {k} checked with {cli}: on a subscription this counts against your plan's usage; with an API key it costs about ${usd:.2f} at list prices. " +
		"The {a} checked by agy use your agy plan's usage; at API list prices that is about ${ausd:.2f}.",
	"est_total_mixed": "  Estimated total ${usd:.2f}: the {cli} part, ${a:.2f} at API list prices, is billed to whatever account the CLI is logged in with " +
		"(plan quota on a subscription, money on an API key); the agy part, ${b:.2f} converted at API list prices, is judged on your agy plan's usage (AI credits off, as asked){budget}",
	"cli_both":                  "Claude Code and Codex",
	"est_total_agy":             "  Estimated total ${usd:.2f}, converted at API list prices. agy judges on your agy plan's usage (AI credits off, as asked){budget}",
	"cut_agy":                   "Antigravity CLI sessions: only the {k} most recent of the {total} not checked yet are taken (the default for agy; --max-sessions N sets another number, 0 = all).",
	"includes_instructions_agy": "Each Antigravity CLI excerpt includes the current GEMINI.md and AGENTS.md of ~/.gemini and of the project folder (--no-current-instructions turns this off).",
	"agy_blocked_tool":          "agy judging is refused: a tool may have run in the agy judge run {id} of {at} (agy {v}). It stays refused on this agy version until you allow it again with --agy-unlock, after checking why.",
	"agy_blocked_cut":           "agy judging is refused: the agy judge run {id} was not checked when it ended (the check that ran it did not record how it ended, for example because Leeway was ended mid-run or agy saved its transcript late; it could no longer be going after {at}), and its saved transcript has a tool step that is not shown as blocked (agy {v}). It stays refused on this agy version until you allow it again with --agy-unlock, after checking why.",
	"agy_pending_tool":          "agy judging is skipped in this run: an agy judge run started at {at} may still be going in another check, and its transcript already has a tool step that is not shown as blocked. That check records it. It can no longer be going after {deadline}; if it is still not recorded then, a later check reads its transcript again and refuses agy judging if a step there still may have run. Run this one again after that check ends.",
	"agy_cut_unrecorded":        "agy judge runs that an ended Leeway left unchecked could not be recorded, so the check stopped (nothing was judged):",
	"agy_blocked_perm":          "agy judging is refused: the agy judge run {id} of {at} ran in permission mode \"{perm}\", not request-review (agy {v}). It stays refused on this agy version until you allow it again with --agy-unlock, after checking why.",
	"agy_unlocked":              "agy judging is allowed again for these (recorded in the judge logs of this cache and the default one).",
	"agy_unlock_dry":            "--agy-unlock only records which refusals are released and judges nothing, so it is not used with --dry-run. Run it on its own, then the dry run.",
	"agy_unlock_none":           "Nothing to release: no agy judging refusal is left unreleased (nothing was written).",
	"agy_unlock_list":           "--agy-unlock releases these {n} refusal(s), each by its judge run:",
	"agy_unlock_item":           "  {id}  {at}  {kind}  agy {v}",
	"agy_unlock_unwritten":      "The release could not be written to {path}: {msg}",
	"agy_unlock_in_default":     "It was recorded in {paths}, the default cache's judge log, which every check reads, so the release holds for every check; this cache's judge log does not have it (above).",
	"agy_unlock_partial":        "It was recorded only in {paths}, not in the default cache's judge log: a check with another cache still refuses until it is written there too.",
	"agy_refusal_tool":          "a tool may have run",
	"agy_refusal_cut":           "cut, a tool step not shown as blocked",
	"agy_refusal_perm":          "another permission mode",
	"agy_log_unreadable":        "agy judging is refused: a judge log cannot be read ({msg}); a refusal in it would be missed. Fix its permissions or move it away, then run again.",
	"timeout_positive":          "--timeout must be longer than 0 (a time limit for each judge call).",
	"agy_no_effort":             "The agy judge model {model} has no thinking effort in its name; agy logs and bills a model by that full name. Name it with the effort, for example --model agy=agy:{model}-medium.",
	"agy_model_not_taken":       "agy did not take the model {model}, so the check stopped; the {done} sessions already checked are kept. To go on, choose the model yourself (--model agy=agy:<model>, agy=claude or agy=codex) and run the dry run again.",
	"agy_model_other":           "agy answered with another model than the one asked for, so the check stopped; the {done} sessions already checked are kept. To go on, choose the model yourself (--model agy=agy:<model>, agy=claude or agy=codex) and run the dry run again.",
	"agy_no_judge_model":        "{n} Antigravity CLI session(s) not judged: --model agy= names no model, and agy's own default model is not used without being named. Choose one with --model agy=agy (Gemini 4 Neon Medium), agy=agy:<model>, agy=claude or agy=codex.",
	"grouping_agy":              "Grouping is not available for Antigravity CLI sessions; the agy grouping setting is ignored.",
	"agy_shim":                  "the agy found is a batch shim ({name}), so agy judging cannot run: Leeway's own agy arguments (the --settings JSON) have characters cmd.exe would interpret. Put agy's native executable first on PATH, or judge agy sessions with --model agy=claude or agy=codex",
	"agy_perm_other":            "agy ran with permission mode {perm}, not the {want} that Leeway set; agy judging is stopped",
	"agy_hook_text":             "an agy hook of yours ({hook}) put text into the judge run, so its answer is not used and agy judging is stopped. Turn the hook off (/hooks in agy; /plugin for a plugin's), or have it add nothing when its input's cwd is {dir}",
	"agy_perm_none":             "agy did not say which permission mode the run used, so it cannot be told it was the {want} that Leeway set; agy judging is stopped",
	"agy_log_unwritten":         "An agy judge record could not be written ({msg}); a later check may not know this judge run or what it tried. Check the cache folder before judging with agy again.",
}

var Events = map[string]string{
	"model_change":      "model change",
	"effort_change":     "reasoning-effort change",
	"config_update":     "settings change",
	"tools_change":      "tool-list change",
	"shape_change":      "system prompt / tool set change",
	"developer_msg":     "harness instruction",
	"world_state_full":  "environment state resend",
	"settings_applied":  "thread settings applied",
	"new_user_turn":     "new request",
	"subagent_activity": "sub-agent activity",
	"gap_over_5min":     "gap over 5 min",
}

var EventCount = "{name} x{n}"

var EventFallback = "a change"

var Habits = map[string][2]string{
	"long_break":  {"Resuming the same session after a long break", "After a gap longer than the cache lifetime (Claude Code: 5 min or 1 h, Codex: 30 min), leave a summary and start a new session."},
	"mid_switch":  {"Switching model, reasoning effort or tools mid-session", "Pick model, reasoning effort, MCP servers and tools when the session starts; switch in a new session."},
	"let_repeat":  {"Letting the agent repeat or retry the same command", "The rule to have is \"Stop and report the cause after two failures in a row, or before running the same command a third time unchanged.\" Add it to CLAUDE.md / AGENTS.md if the file does not have it yet; if it does, enforce it with a hook. Prefer completion signals over polling."},
	"no_map":      {"Not telling the agent where the key files are (it re-reads them)", "Put the key file locations and layout in the first request or in your instructions file."},
	"big_output":  {"Letting long logs and outputs into the context whole", "Ask the agent to read only the tail or a summary of test and build logs."},
	"screenshots": {"Leaving screenshots in the conversation", "Screenshots left in the conversation are re-read on every request and cost money; once the visual check is done, compact or start a new session."},
}

var HourBands = []string{"00-06h", "06-12h", "12-18h", "18-24h"}

var Idle = map[string]string{
	"title":   "Sessions used in the last {days} days whose prompt cache has probably expired (resuming re-caches the context; USD at list prices)",
	"none":    "  none",
	"showing": "  (showing {n} of {m}, the most expensive first)",
	"line":    "  - {tool:6} {hours:5.1f} h ago · context {ktok:5.0f}k · resuming costs about ${usd:.2f} · {where} · {file}",
	"assumed": " · assumed price, that of {model}",
	"advice1": "Starting a new session from git state, changed files or a handoff note is cheaper than resuming an expired one (asking it for a summary costs the same as resuming).",
	"advice2": "Next time, before you step away while the cache is warm, ask for \"the conclusions and next steps in handoff.md\".",
	"hook":    "[leeway] {gap:.0f} min since the last response: the prompt cache (lifetime {ttl:.0f} min) has probably expired. This request re-caches about {ktok:.0f}k tokens of context, about ${usd:.2f} at list prices. For a new task, a new session from a handoff note or git state is cheaper.",
}

var Leak = map[string]string{
	"title":            "Leak check · {since} – {until} (local time)",
	"only_tool":        " · {tool} only",
	"spend_none":       "Spend in this window $0.00: no responses in this window (the folders read are listed above).",
	"info_agy_gaps":    "  - Antigravity CLI cache re-processing by time since the previous response: under 5 min ${a:,.2f} ({na:,}), 5 to 60 min ${b:,.2f} ({nb:,}), over 60 min ${c:,.2f} ({nc:,}). Gemini publishes no cache lifetime, so the cause is not known.",
	"info_uncertain":   "  - Origin unclear for {n:,} sessions (${usd:,.2f} of spend): counted as direct conversations; settings.json \"origin\" can classify their launcher.",
	"info_assumed":     "  - Assumed price: {n:,} responses ({share:.1%} of tokens) of model {model} have no row in the price table and were priced like {fallback}.",
	"spend":            "Spend in this window ${total:,.2f} ({by_tool}); mechanical leak ${leak:,.2f} ({pct:.1%})",
	"prev":             "Previous window of the same length: spend ${total:,.2f}, leak ${leak:,.2f} ({pct:.1%}) -> leak per $100 of spend {a:.2f} -> {b:.2f}",
	"origin_line":      "  {name}: spend ${total:,.2f}, leak ${leak:,.2f} ({pct:.1%})",
	"origin_human":     "Direct conversations",
	"origin_auto":      "Automation runs",
	"origin_note":      "  (automation = Codex automations and goal continuation, worker sessions started by another agent, runs and notices the Orca app wrote, non-interactive exec, sessions opened by an agent)",
	"habits_title":     "By habit (direct conversations only)",
	"habits_title_all": "By habit",
	"habit_line":       "  - {label}: {n:,} times, ${usd:,.2f} (per $100 of spend {per100:.2f}{prev})",
	"habit_prev":       ", previous window {v:.2f}",
	"habit_where":      "      Where: {wd} {wds:.0%} · {tb} {tbs:.0%} · project {pj} {pjs:.0%} (largest share by amount)",
	"habit_change":     "      Change: {tip}",
	"auto_title":       "Fix in the automation settings (not a personal habit)",
	"auto_line":        "  - {label}: spend ${cost:,.2f}, leak ${leak:,.2f}",
	"causes_title":     "By cause (detail)",
	"causes_split":     "  [direct / automation]",
	"cause_line":       "  ${usd:>9,.2f}  {n:>6,}x  {label}{extra}",
	"cause_split":      "   [${hu:,.2f} {hn:,}x / ${au:,.2f} {an:,}x]",
	"unknown_note":     "  (unexplained rewrites, ${usd:,.2f}, look like server-side cache eviction and are not counted as a habit)",
	"info_title":       "For reference (not counted as leak)",
	"info_subagent":    "  - Sub-agents spent ${usd:,.2f} ({share:.0%} of spend). That is the cost of delegating, not a leak.",
	"info_partial":     "  - Small cache shortfalls ${usd:,.2f} ({n:,} responses, under 20% of the previous context): cache-block granularity, nothing to fix.",
	"sessions_title":   "Sessions with the largest leak (in-window activity dates and amounts)",
	"session_line":     "  - {when}{tag} {tool} {project}: leak ${leak:,.2f} / spend ${cost:,.2f} - {parts}",
	"tag_auto":         " [automation]",
	"tag_mixed":        " [direct+automation {share:.0%}]",
	"started_before":   "{rng} (session started {start}, continued into this window)",
	"keys_note":        "Session keys are in the --json output. Tags: [automation] = most of the session's leak came from automation runs; [direct+automation N%] = N% of it did.",
}

var LowerTierWarning = "Lower-tier judging models invent citations (quotes not in the transcript) more often. Check the cited locations yourself."

var MoneyNote = "Amounts are USD at the providers' API list prices (price table read {read}; `agent-leeway prices` shows it). A subscription is not billed per token: read them as list-price equivalents."

var Privacy = "Privacy: logs, cache and reports stay on this computer. Two things go out: the in-depth check sends each selected session to its own provider's official CLI (claude -p or codex exec), which sends it wherever that CLI is set up to (its logged-in account, or a base URL or proxy you configured) together with the CLI's own telemetry, and then makes one grouping call per provider with that provider's judged problems (the same quotes the judge already saw, plus its summaries; --no-grouping skips it); and `self-update --check` asks GitHub for the latest release tag. Nothing else opens a network connection (`privacy` lists the details)."

// PrivacyAgy is Privacy when Antigravity CLI sessions are among those judged: where each session goes.
var PrivacyAgy = "Privacy: logs, cache and reports stay on this computer. Two things go out: the in-depth check sends each selected session to the official CLI of the judge chosen for it (claude -p or codex exec for their own sessions; for Antigravity CLI sessions agy itself, or the CLI --model agy= names), which sends it wherever that CLI is set up to (its logged-in account, or a base URL or proxy you configured) together with the CLI's own telemetry, and then makes one grouping call per provider with that provider's judged problems (the same quotes the judge already saw, plus its summaries; --no-grouping skips it); and `self-update --check` asks GitHub for the latest release tag. Nothing else opens a network connection (`privacy` lists the details)."

var ShortCause = map[string]string{
	"expiry":        "cache expired",
	"reset_known":   "rewrite after a change",
	"reset_unknown": "unexplained rewrite",
	"repeat":        "repeated command",
	"fail":          "consecutive failures",
	"reread":        "re-read",
	"oversize":      "oversized output",
	"image":         "screenshots kept",
}

var Tool = map[string]string{
	"claude": "Claude Code",
	"codex":  "Codex",
	"agy":    "Antigravity CLI",
}

var Verdict = map[string]string{
	"agent_drift":    "Agent drift",
	"prompt_gap":     "Prompt gap",
	"minor_drift":    "Minor drift",
	"as_intended":    "As intended",
	"undeterminable": "Undeterminable",
}

var Weekdays = []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}

var WindowNote = "Only responses inside the window are counted; a session that began earlier contributes only its in-window part."
