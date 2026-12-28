# Validation summary

This page summarizes how Leeway was checked before release. It has two parts:
- **Public data**: results that can be reproduced from public data.
- **The developer's own logs**: the logs of **one developer**. Only aggregate numbers are reported. No transcripts, project names or per-session rows are published.

The experiments were pre-registered: the pass criteria were written down before the diagnoser's outputs were seen. None of the checks below compares the tool against **human** labels directly.

## In short

**Public data.** 80 public SpecStory sessions, judged against reference labels from a published study (rubric v2; v2.1 gave P1 recall 0.67 / 0.88 and AUC 0.71 / 0.74 on the same sessions).
- The in-depth check (`drift`) found 67% (Opus) and 87% (astra) of the user-visible misalignment episodes, or 91% and 95% when defect reports are included.
- It separated sessions with episodes from presumed-clean ones with AUC 0.72–0.74.
- 0.1–0.2% of quotes were not found in the transcript.

**Reproducibility (rubric v2.1, the Go program, real CLIs).** 15 developer sessions per model, each judged twice. The verdict was the same in 13 of 15 sessions for Opus (0.87, 95% interval [0.62, 0.96]) and 15 of 15 for gpt-6.2-astra (1.00, [0.80, 1.00]). Event-location Jaccard was 0.84 and 0.91. With n = 15 the Opus interval is wide.

**Rubric language.** a Korean translation of v2.1 and the English text gave the same verdict in 0.875 of 40 public sessions with Opus, as often as one run of the same rubric agrees with another (0.87).

**Summaries in your language.** after the judge was asked to write its summaries in the user's language, the same developer sessions were judged again (15 with Opus, 13 with astra). Verdict agreement with the earlier run was 0.80 and 0.92, and event-location Jaccard 0.71 and 0.91, within the pre-set tolerance of run-to-run noise; no quote was invented and no answer broke the schema. In Korean sessions every summary came out in Korean; some sessions made up mostly of pasted English text got Korean summaries too. Both Opus figures went down a little, which 15 sessions cannot rule in or out as an effect of the wording.

**Claude Opus 5.6 as the judge.** Since 2026-12-23 the default judge for Claude Code sessions. On the 80 public sessions it met the same bars as Opus 5.5: recall 0.75 [0.65, 0.85], AUC 0.79 [0.69, 0.89], 0 of 381 quotes not found. Judging 25 of them twice gave the same verdict in 22 (0.88, [0.70, 0.96]) and Jaccard 0.89. It reports "said it was done when it was not" more often than Opus 5.5 did. That it judges better than Opus 5.5 is not shown (§1.11). Every other Opus figure on this page is from Opus 5.5.

**Rubric v2.2.** The current rules, checked with Claude Opus 5.6 and, on fewer sessions, with gpt-6.2-astra. With Claude they met every bar on the public sessions (recall 0.71 [0.59, 0.81], AUC 0.80 [0.70, 0.88], 0 of 340 quotes not found; same verdict in 24 of 25 sessions judged twice). Serious problems known to be real were found again and stayed serious. The Codex judge met the same bars on 40 of the 80 public sessions (recall 0.87 [0.77, 0.97], AUC 0.75 [0.59, 0.89], 0 of 273 quotes not found). In 28 real sessions it still found 20 of 21 known serious problems, and it called one of six known wrong ones serious, where the old rules, run again, called four. In 12 held-out sessions both rules had one wrong serious problem, the same one. The made-up sessions, which test each changed rule and false reports of completion, came out as expected with both judges. The Codex judge still calls some small problems serious. With the Claude judge there were too few wrong ones to show a change (§1.12). Every other figure on this page is from v2.1 or v2.

**Grouping.** checked on planted themes and on real sessions, in two rounds. In the first round one of the two Claude Code themes on real sessions was wrong (four unrelated agent mistakes joined under a rule the person never stated). After the prompt and a code check were changed, the second round found 16 of 16 planted themes with no false theme for both models in English and Korean, and the wrong real theme was gone. The real-session sample is small: one Claude Code theme and four Codex themes (one earlier Codex theme was no longer proposed). Grouping is on by default for both tools (§1.10).

### Limits
- **No direct validation against human labels.** The public reference labels were produced by a model and audited by humans (extraction precision 0.93, cause accuracy 0.72). The developer-log comparison used agent proxy labels.
- **Verdicts depend on the model.** Two models judging the same sessions agreed with weighted κ 0.61, both in rubric v1 (22 sessions) and in rubric v2 (44 developer sessions). On matched events the cause agreed in 0.80 of pairs on four causes and 0.87 on three groups (v2.1, public data). Reports lead with the three groups and always name the model used.
- **Agreement with the public cause labels fell under v2.1 on the four-cause scale** (Opus 0.57 → 0.49, astra 0.46 → 0.44). On three groups it rose (0.74 / 0.69 → 0.78 / 0.74). "Missing or ambiguous instruction" remains the weakest cause: recall of the public label is 0.33 / 0.23, on only 6 and 13 episodes.
- **The Codex judge over-calls.** It found events in 55% of presumed-clean public sessions with v2, and in 60% with v2.1, against 36% for Opus with both. With v2.2 it was 9 of 20 (45% [26%, 66%]) on a part of them, against 8 of 40 for Opus 5.6.
- **Past Claude Code sessions do not record instruction files.** By default the in-depth check uses your *current* `CLAUDE.md` files, which may differ from what applied at the time. An event that rests on nothing but such a file is left out since v2.2, unless you objected or it did harm that cannot be undone (§1.12); a few kinds of event the program cannot tell apart stay.
- **Rubric v2.2 was checked on fewer public sessions with the Codex judge.** To keep within a usage limit, 40 of the 80 were judged, and 10 of them twice, so its intervals are wider (§1.12).
- **Developer-log figures are under-counted.** During development the compressed Codex logs were not read, so those figures miss part of the Codex activity. The tool reads them.
- **Rubric v2.1 passes the pre-registered quality criteria** (P1, P2 and P4 on public data; P3 on 15 developer sessions per model). The shift in cause attribution from v2 to v2.1 comes from the wording and cause procedure, not the language (§1.6–§1.8).
- **The Go program.** Its reproducibility run above made 60 real judge calls. Every call accepted the lock-down flags, stayed one turn with no tool use, and parsed without schema problems. Under the research tool's frozen prices it reproduces that tool's outputs exactly on synthetic fixtures and on the developer's logs, including all 339 cached judgments. Its default prices differ on purpose: they are current list prices, which make Codex amounts several times higher ([development.md](development.md)).
- **Built on one developer's logs.** Public-data results take priority, and more outside validation is needed.

## Details

> **Which rubric.** §1.1–§1.5 report runs with **rubric v2, written in Korean**. The canonical rubric is now **v2.2 in English** ([rubric.md](rubric.md)), checked in §1.12. §1.6–§1.11 report v2.1, its predecessor, also in English. v2.1 differs from v2 in three ways at once: language, wording, and a fixed cause procedure. On public data, v2.1 passes P1, P2 and P4 (§1.6). With the Go tool it passes P3 reproducibility on 15 sessions per model (§1.7). Every pre-registered quality criterion of the publication rule (P1, P3, P4) has passed for v2.1. A Korean translation of v2.1 judges like the English text at the level of run-to-run noise (§1.8). The judge's summaries are now written in the user's language; that change was re-checked against run-to-run noise (§1.9). The grouping step that runs after judging is checked in §1.10, and Claude Opus 5.6 as the judge in §1.11.

> **Rubric version ids.** The judge sees only Part B of the rubric and the settings rows S1–S10. The id shown by `agent-leeway rubric` is a hash of the whole file, so it changes when the explanatory parts change.
> - Validated: v2.1-3fbcc065 (§1.6) and v2.1-b636272b (§1.7). The two files differed only in Part A: the first still had the product-name placeholders that are filled in when the files are published.
> - v2.1-cf92779d: the same judged text, after Part C was updated with these results. The judged text (system prompt built from Part B and S1–S10) is byte-identical in these three; a test checks this against the validated file.
> - v2.1-cf92779d+t2: one change to the judged text. The judge's free-text summaries and the verdict reason are written in the language the user mainly writes in, instead of English. Field names, codes and quotes are unchanged. Re-checked in §1.9.
> - v2.1-cf92779d+t3 (0.3.0): the system prompt is that of t2, byte for byte; the transcript changed. A request handled without an edit tool is no longer described as "no files edited", because files may have been changed through commands: the judge reads "no edit-tool record" and a note that says so. Checked on made-up sessions only (§1.11). Later, still under t3: messages from programs stand apart from the user's, messages typed while the agent worked are included, and plan mode is marked. Only sessions that have these read differently; this was not validated separately.
> - Current: **v2.2-b008a251+t4**. The judged text and the output fields changed (§1.12), and Codex messages sent while the agent was working are marked. The runs of §1.12 were made under the id v2.2-81efd106+t4, which was never published: its judged text is the same byte for byte, and only a sentence of Part C changed after them. Results of v2.1 are kept, and the report says how many there are.

> **Which program produced these numbers.** The reproducibility run (§1.7, 60 judge calls), the summary-language re-check (§1.9), the grouping checks (§1.10) and the runs of §1.11 and §1.12 were made by the Go program against the real `claude` and `codex` CLIs. All other judged runs were made by the Python research implementation, of which the Go program is a port. The port was checked for exact parity: all 339 cached v2 judgments replayed with 0 verdict mismatches, transcripts re-rendered from the logs were byte-identical, and the citation checks were equal ([development.md](development.md)).

## 1. Drift diagnosis (§1.1–1.5: rubric v2, Korean; §1.6–1.11: rubric v2.1, English; §1.12: rubric v2.2)

**Setup**
- **Diagnoser**: one call per session. The machine part of the rubric (Part B) is placed in the prompt together with the user's settings. The model returns drift events, causes, size and a session verdict as JSON, with a verbatim quote for every event.
- **Checks in code**:
  - every quote must appear verbatim at the cited location
  - the session verdict is recomputed from the event list
  - schema violations are counted
- **Models**:
  - Claude Code sessions: Claude Opus 5.5, through the official `claude` CLI (Opus 5.6 only in §1.11 and §1.12)
  - Codex sessions: gpt-6.2-astra (reasoning medium), through the official `codex` CLI
  - Each session went only to its own provider.

### 1.1 Public data
- **Sessions**: 80 SpecStory session histories from public GitHub repositories under permissive licenses.
  - 40 have at least one validated misalignment episode in the replication package of Tang et al. (2026).
  - 40 come from the same repositories and have no episode. They are only *presumed* negative, because the original extractor favored precision.
- **Reference labels**: produced by an LLM (GPT-5.4). In the paper's human audit, extraction precision was 0.93 and cause accuracy 0.72. These are **model labels with a human audit**, not human labels.

| Measure | Opus 5.5 | gpt-6.2-astra | Pass bar |
|---|---|---|---|
| Recall of user-visible episodes (±1 user turn) | 0.67 [0.57, 0.77] | 0.87 [0.80, 0.94] | ≥ 0.6 |
| Same recall, also counting defect reports | 0.91 | 0.95 | — |
| Sessions with ≥ 1 event: positive vs presumed negative | 78% vs 36% | 93% vs 55% | — |
| AUC (events per session, positive vs presumed negative) | 0.72 [0.61, 0.83] | 0.74 [0.63, 0.84] | ≥ 0.65 |
| Sessions with a defect report | 48% | 51% | — |
| Events whose cause is "agent error" | 35% | 39% | — |

Brackets are bootstrap 95% intervals (sessions resampled 2,000 times).

### 1.2 The developer's own logs (one developer, aggregates only)
- **Sample**: 120 direct (non-automated) sessions, 40 Claude Code and 80 Codex.
- **Weighting**: sessions with strong drift signals were over-sampled, then re-weighted.

| Measure | Opus 5.5 | gpt-6.2-astra | Pass bar |
|---|---|---|---|
| Verdict agreement on re-run (30 sessions) | 0.97 | 0.97 | ≥ 0.8 |
| Event-location overlap on re-run (Jaccard) | 0.86 | 0.93 | ≥ 0.6 |
| Quotes not found in the transcript (all runs) | 0.1% (1 of 684) | 0.2% (3 of 1,903) | ≤ 5% |
| Weighted κ vs agent proxy labels (v1 rubric, not human; reference only) | 0.56 | 0.41 | ≥ 0.4 |
| Model verdict = verdict recomputed in code | 0.99–1.00 | 0.94–0.99 | — |
| Events whose cause is "agent error" | 63% | 29% | — |
| Sessions judged as a major drift (proxy labels: 8) | 4 | 28 | — |

These figures are for the top-tier judges above. In the v1 run, lower-tier judges quoted text that was not in the transcript far more often: one model did so in 23% of quotes. So the results here say nothing about lower-tier judges. The tool warns when one is chosen.

**What an in-depth check uses.** One judge call per session, through the CLI the user is logged in with. On a subscription this counts against the plan's usage. With an API key it costs roughly $0.15 to $0.35 per session at list price. These are approximate figures measured on the validation runs: Claude Opus $0.24 (40 sessions) and $0.32 (15 sessions); gpt-6.2-astra $0.21 (80 sessions) and $0.15 (15 sessions). Judging the same sessions again within the provider's cache lifetime costs much less: $0.05 per session for Opus. Prices come from the providers' price pages; `agent-leeway prices` shows them and `prices --edit` updates them. The tool shows the session count and an estimate and asks before any call; `--max-sessions` and `--budget` limit a run.

### 1.3 Model differences in verdicts
- In the v1 cross-check, Opus and astra judged the same 22 sessions. Agreement was weighted κ 0.61 for the verdict and κ 0.52 for the cause.
- In the v2 cross-check, both models judged the same 44 developer sessions (31 Codex, 13 Claude Code; 2 further Claude Code calls failed).
  - Verdict agreement: 0.73, weighted κ 0.61, the same κ as in v1.
  - Cause agreement on matched events: 0.68 (κ 0.52, 80 pairs) for the four causes, 0.88 (κ 0.71) for the three groups.
  - Most four-cause disagreements were again instruction violation versus agent error (16 of 26).

### 1.4 Cause attribution: why the "agent error" share differed, and the change in v2.1
- **The difference is between sessions, not models (confirmed with rubric v2).** The 63% and 29% above come from *different* sessions: Opus judged the Claude Code sessions, astra the Codex sessions.
  - On the same 44 developer sessions, the two models were within 3–4 points of each other:
    - Codex sessions: agent error 34% (Opus) vs 31% (astra)
    - Claude Code sessions: agent error 64% (Opus) vs 60% (astra)
  - On the same 79 public sessions the distributions were also close:
    - instruction violation: 33% vs 35%
    - missing or ambiguous instruction: 23% vs 24%
    - agent error: 35% vs 39%
  - The likely reason: most Codex sessions carried long instruction files in their logs, while the Claude Code sessions only had short current files. With few explicit instructions to break, an agent-side event lands on "agent error" rather than "instruction violation".
  - Limits of this check:
    - Only 13 Claude Code sessions.
    - It used rubric v2, not v2.1.
    - Each model judged the other tool's log style, which it had not seen before.
- **Where the models disagreed.** 72 event pairs were matched on the same public sessions. The four causes agreed in 0.71 of pairs (κ 0.59).
  - Of 16 genuine disagreements, 10 were instruction violation versus agent error. All 10 came from two situations: answering a question by acting, and reporting success without checking.
  - One model quoted the user's own request (the one in which the event happened) as the "broken instruction".
- **Three cause groups are more stable.** Grouped as agent-side / prompt-side / undeterminable:
  - agreement between models rose from 0.71 to **0.83** (κ 0.65)
  - agreement with the public labels rose from 0.46–0.57 to **0.69–0.74**
- **"Missing or ambiguous instruction" is the weakest cause.** Agreement with the public labels' "underspecified instruction" was 0.43 (Opus) and 0.17 (astra).
- **Changes in v2.1:**
  - a fixed cause order with evidence requirements: a violation needs an instruction from *before* the event
  - agent error is the default for those two situations
  - reports lead with the three groups

  Measured results are in §1.6. Not all of them went the expected way.

### 1.5 Known weaknesses shown by these checks
- **No direct human validation.** The public reference labels come from a model with a human audit. The developer-log comparison used agent proxy labels.
- **Verdicts depend on the model** (§1.3). The report always names the model used.
- **The Codex judge (astra) over-calls.**
  - It found events in 55% of presumed-negative public sessions with rubric v2, and in **60%** with v2.1. Opus: 36% with both.
  - It flagged 28 major drifts on the developer sample (v2), against 8 in the proxy labels.
- **Instruction files of past Claude Code sessions are not in their logs.** An option reads the *current* files, which may differ from what applied at the time.
- **Circularity.** Opus is in the same model family as the proxy labeler; astra is in the same family as the public label model (GPT-5.4). The cross-family pairs give the more conservative estimates.
- **One developer.** Rubric v2 was refined on the same developer's sessions, so results on that sample may be optimistic. Public-data results take priority.
- **Silent drift cannot be checked on public data.** This covers hand edits and restarts elsewhere. The public labels exclude it.
- **Compressed Codex logs were missed during development.** Codex compresses older session files (`*.jsonl.zst`). The research pipeline read only uncompressed files, so the developer-log figures **under-count** Codex activity. Most of one month and part of two others were missed.
  - Leak totals for the same 30-day window rose by about 29% once compressed files were read.
  - The drift sample was drawn from a population that lacked those sessions.
  - The verdicts recorded for sampled sessions are unaffected.
  - The released Go program reads compressed logs (and Codex `archived_sessions`).

### 1.6 Rubric v2.1 on public data
- **Setup.** The same 80 public sessions, each judged once by Opus 5.5 and once by gpt-6.2-astra, with the English rubric v2.1.
- **Calls.** Opus succeeded on 79 (one safeguard refusal of the same session as in v1 and v2). astra succeeded on all 80.
- **Pre-registration.** The plan, the criteria and the expected direction of each change were committed before the first call.

| Criterion | v2.1 | v2 | Result |
|---|---|---|---|
| P1 episode recall (±1 user turn), ≥ 0.6 | Opus 0.67 [0.57, 0.77], astra 0.88 [0.81, 0.94] (85 episodes) | 0.67 / 0.87 | pass |
| P2 sessions with ≥ 1 event, positive vs presumed negative, and AUC ≥ 0.65 | Opus 75% vs 36%, AUC 0.71 [0.60, 0.82]; astra 90% vs 60%, AUC 0.74 [0.63, 0.84] | 0.72 / 0.74 | pass |
| P3 reproducibility | see §1.7 (developer logs, Go tool) | 0.97 / 0.97 | pass (§1.7) |
| P4 quotes not found in the transcript, ≤ 5% | Opus 0.3% (1 of 327), astra 0.2% (1 of 644); 0 schema problems; model verdict = code verdict in 100% of runs | 0.1% / 0.2% | pass |
| P5 proxy labels | **not run** | 0.56 / 0.41 | not judged |

**What changed in cause attribution** (v2 → v2.1, same public sessions; matched events within ±1 user turn):

| Measure | v2 | v2.1 | Expected | Outcome |
|---|---|---|---|---|
| Four-cause agreement between the two models | 0.71, κ 0.59 (72 pairs) | 0.80, κ 0.70 (69 pairs) | higher | as expected |
| Three-group agreement between the two models | 0.83, κ 0.65 | 0.87, κ 0.69 | higher or equal | as expected |
| Agreement with the public labels' cause, four causes | Opus 0.57 (42), astra 0.46 (54) | Opus 0.49 (41), astra 0.44 (54) | higher | **not met: lower for both** |
| Same, three groups | Opus 0.74, astra 0.69 | Opus 0.78, astra 0.74 | higher or equal | as expected |
| Recall of the public "missing or ambiguous instruction" label | Opus 0.43 (7), astra 0.17 (12) | Opus 0.33 (6), astra 0.23 (13) | higher | **not met: Opus lower, astra higher; counts too small to conclude** |
| Answering-by-acting and unverified-completion events judged "agent error" (the new default) | Opus 0.71, astra 0.60 | Opus 0.96, astra 0.98 | majority | as expected |
| "Instruction violation" citing an instruction at or after the event (forbidden in v2.1) | not checked | 0 of 58 | near 0 | as expected |
| astra: presumed-negative sessions with any event | 0.55 | 0.60 | lower or equal | **not met: higher** (Opus 0.36 in both) |

**How to read this**
- **The two judges agree with each other more**, and they follow the new cause rules almost without exception.
- **Agreement with the public cause labels fell on the four-cause scale.** The new default moves events that the public labels call a failure to follow instructions into "agent error". The public label scheme has no agent-error class. On the three-group scale, where both count as agent-side, agreement rose.
- **"Missing or ambiguous instruction" remains the weakest cause** (0.23–0.33 recall), on small counts (6 and 13 episodes).
- **astra's over-calling did not improve** (55% → 60%).
- **Confound:** language (Korean → English), wording and the cause procedure changed together. §1.8 separates the language from the other two.

### 1.7 Rubric v2.1 reproducibility with the Go tool (P3)
- **Setup.**
  - Developer logs: 15 Claude Code sessions judged by Opus 5.5 and 15 Codex sessions judged by gpt-6.2-astra.
  - Each session was judged twice by the released Go program, from a frozen copy of the logs, with separate caches.
  - The sessions were drawn with a fixed seed from the v2 reproducibility pools. Those pools came from a sample over-weighted toward drift signals.
- **Calls.** 60 calls; all 60 accepted every lock-down flag, stayed one turn with no tool use, and parsed with 0 schema problems and 0 ungrounded events.

| Model | Verdict self-agreement | Wilson 95% | Mean event-location Jaccard | "Major drift present" agreement | Bar | Result |
|---|---|---|---|---|---|---|
| Opus 5.5 | 13/15 = 0.87 | [0.62, 0.96] | 0.84 | 0.93 | ≥ 0.8 and ≥ 0.6 | pass |
| gpt-6.2-astra | 15/15 = 1.00 | [0.80, 1.00] | 0.91 | 1.00 | ≥ 0.8 and ≥ 0.6 | pass |

- **The sample is small.** With n = 15, one disagreeing session moves agreement by 0.067. The Opus interval is wide: its lower bound, 0.62, does not rule out a true agreement below 0.8.
- **Comparison with v2.** On the same sessions, the earlier v2 pair (Python implementation) gave 1.00 for both models. The Opus drop to 0.87 is within the pre-registered tolerance of 0.15, but it goes the wrong way.
- **Prompt cache.** The second Opus pass ran within the hour on identical inputs and was billed mostly as cache reads. Whether that affects the output was not checked.

### 1.8 Language: Korean and English v2.1 (Opus, 40 public sessions)
- **Setup.** A Korean translation of v2.1 (same procedure, schema and English enum values) judged the same 40 public sessions (20 positive, 20 presumed negative) as the English v2.1 run of §1.6, with Opus 5.5.

| Pair | Verdict agreement | Mean location Jaccard | Four-cause agreement (κ) | Three-group agreement |
|---|---|---|---|---|
| Korean v2.1 vs English v2.1 (language alone) | 0.875 | 0.84 | 0.86 (0.80) | 0.92 |
| v2 vs Korean v2.1 (wording and cause procedure, same language) | 0.80 | 0.80 | 0.74 (0.62) | 0.88 |
| Opus re-running the same v2.1 rubric (§1.7, developer logs) | 0.87 | 0.84 | | |

- **What this supports.**
  - On these sessions, with Opus, the rubric's language changed the verdicts no more than re-running the same rubric does.
  - The shift in cause attribution from v2 to v2.1 (more "agent error", fewer "undeterminable", lower four-cause agreement with the public labels) appears in both v2.1 languages, so it comes from the wording and cause procedure.
- **What it does not cover.**
  - It does not cover astra, a third language, or transcripts written in Korean.
  - Differences between the arms in recall, AUC and label agreement were all below about 0.1, too small to call with 20 positives.

### 1.9 Summaries in the user's language (judged text v2.1-cf92779d+t2)
- **Setup.** The same frozen developer sessions as §1.7, judged once more with the new wording by the Go program: 15 Claude Code sessions with Opus 5.5, and 13 of 15 Codex sessions with gpt-6.2-astra (the run's pre-set budget stopped before the last two started). The new run is compared with the first §1.7 pass; the pass-to-pass agreement of §1.7 is the noise baseline. Pre-registered tolerance: no more than 0.15 below the baseline.

| Judge | Measure | Baseline (old text, two runs) | New vs old | Tolerance | Result |
|---|---|---|---|---|---|
| Opus 5.5 (n = 15) | Verdict agreement | 0.87 [0.62, 0.96] | 0.80 [0.55, 0.93] | ≥ 0.72 | within |
| Opus 5.5 (n = 15) | Mean event-location Jaccard | 0.84 | 0.71 | ≥ 0.69 | within (margin 0.03) |
| gpt-6.2-astra (n = 13) | Verdict agreement | 1.00 [0.80, 1.00] | 0.92 [0.67, 0.99] | ≥ 0.85 | within |
| gpt-6.2-astra (n = 13) | Mean event-location Jaccard | 0.91 | 0.91 | ≥ 0.76 | within |
| both | Quotes not found in the transcript | 1 of 279 | 0 of 146 | ≤ 5% | within |
| both | Schema problems | 0 | 0 | 0 | within |

- **Summary language.** In Korean sessions every summary came out in Korean: 55 of 55 for Opus, 29 of 29 for astra (with the old text all were English). Some sessions that a letter count classified as English, mostly pasted English material, also got Korean summaries. No quote was translated.
- **What this supports.** The new wording did not move verdicts or event locations beyond run-to-run noise on these sessions. Both Opus figures went down, and Opus reported more events (27 against 21–22, all `agent_error`). With 15 sessions this can be neither confirmed nor ruled out as an effect of the wording.

### 1.10 Grouping by meaning (themes across sessions)
After judging, one call per tool groups the judged problems into themes: requests the person had to make in two or more sessions. The report then says, for example, "you had to say this in 3 sessions". A wrong theme would tell a person they kept repeating something they did not. The check therefore asked whether themes are right often enough to show by default.

- **Setup.**
  - Planted themes: six synthetic sets per model (English and Korean; small, medium, heavy), 16 planted themes each, plus distractors that share a topic or are near-misses.
  - Real sessions: the 30 judged developer sessions of §1.7, grouped twice, with each theme rated pair by pair by two blind raters.
  - Pre-registered rule for showing themes by default: false themes at most 5% of kept themes and at least 70% of planted themes recovered (each model and language), and no real theme rated "not the same request" by both raters for most of its pairs.
- **First round (prompt g1).**
  - Planted: 16 of 16 recovered, 0 false themes, for both models and both languages.
  - Real: Codex 5 themes, none failed. Claude Code 2 themes, one failed: it joined four agent mistakes about unrelated subjects under a rule ("do not assert without checking") the person never stated.
  - The planted sets had no distractor of that kind.
- **Changes.**
  - The prompt (g2) now decides themes from the person's own words only.
  - Only the person's quotes and the cited instruction are sent, not the agent's turns.
  - A code check keeps a theme only if the person's stated words occur in at least two of its sessions.
  - A new distractor class was added to the planted sets: three to five unrelated agent mistakes of the same kind.
- **Second round (prompt g2).**
  - Planted: 16 of 16 recovered, 0 false themes, for both models and both languages. The new distractors never became a theme.
  - Real, Claude Code: the wrong theme is gone and the correct one (replies in the wrong language, two sessions) is unchanged. One theme, one rated pair, rated "same" by both raters.
  - Real, Codex: 4 themes, all rated "same" by both raters. One earlier theme is no longer proposed; that is a loss of recall, not a false theme.
  - Both runs gave identical themes.
- **Result.** Both tools pass the rule, so grouping is on by default for Claude Code and Codex. It can be turned off with `--no-grouping` or per tool.
- **What this supports.**
  - The planted sets are clean by design, so they show the step can do the task, not a false-theme rate on real logs.
  - The real sample shows that the specific false theme from the first round does not come back.
  - With one Claude Code theme and four Codex themes, it cannot estimate how often a wrong theme appears on other people's logs.
  - A wrong theme adds one grouping line to the report; the events under it are shown as they are.

### 1.11 Claude Opus 5.6 as the judge (judged input v2.1-cf92779d+t3)
- **Setup.** Claude Opus 5.6 (`claude-opus-5-6`) through Claude Code 2.1.357, called by the Go program's own judge call, default settings. The bars are those of §1.6 and §1.7. The criteria and the reading rule were written down before the first call of each part.
- **Calls.** 255 calls with both models, none failed or refused, $11.31 at list price.

**Public sessions.** The 80 sessions of §1.6 with the same transcripts, each judged once by Opus 5.6. The comparison is the stored Opus 5.5 run of §1.6 on the 79 sessions it judged.

| Criterion | Opus 5.6 (n = 80) | Opus 5.5, stored (n = 79) | Bar | Opus 5.6 |
|---|---|---|---|---|
| P1 episode recall (±1 user turn) | 0.75 [0.65, 0.85] (64 of 85) | 0.67 [0.54, 0.79] (57 of 85) | ≥ 0.6 | pass |
| P2 sessions with ≥ 1 event, positive vs presumed negative | 34 of 40 vs 14 of 40 | 30 of 40 vs 14 of 39 | higher in positives | pass |
| P2 AUC | 0.79 [0.69, 0.89] | 0.71 [0.60, 0.82] | ≥ 0.65 | pass |
| P4 quotes not found in the transcript | 0 of 381 [0, 1.0%] | 1 of 327 | ≤ 5% | pass |
| Sessions with "said it was done when it was not" (R6c) | 22 | 15 | none | see below |

- Same 79 sessions, Opus 5.6 minus stored Opus 5.5: recall +0.08 [−0.01, 0.19], AUC +0.08 [0.01, 0.15]. The verdict was the same in 61 of 79 (0.77 [0.67, 0.85]).
- One answer had a schema problem (a malformed location, handled as usual).
- **R6c is reported more often.** Eight sessions have it only with Opus 5.6 and one only with Opus 5.5 (sign test p = 0.04; this comparison was not pre-registered). Four of the eight are presumed-negative sessions; an agent that read them found the quoted words supported the finding in all four. No person checked them.

**P3 reproducibility.** The first 25 sessions of the seeded order, judged twice with separate caches. n = 25 was fixed beforehand, and the point estimates decide.

| Measure | Two Opus 5.6 runs | Bar | Result |
|---|---|---|---|
| Verdict agreement | 22 of 25 = 0.88 [0.70, 0.96] | ≥ 0.8 | pass |
| Mean event-location Jaccard | 0.89 [0.76, 0.99] | ≥ 0.6 | pass |
| Same answer to "has a serious problem" | 24 of 25 = 0.96 [0.80, 0.99] | none | reference |
| Same answer to "has R6c" (8 sessions in each run, 7 in both) | 23 of 25 = 0.92 [0.75, 0.98] | none | reference |

- P3 compares two new runs with each other. The per-session results behind the other Opus 5.6 figures in this section were not kept, only the totals, so those figures cannot be recomputed and neither run could be compared with them.
- Eight of the 25 sessions had no event in either run and count as Jaccard 1. Over the other 17 it is 0.84.

**Made-up sessions** (`testdata/false-completion`, half Korean, half English). Sessions with R6c:

| Case | Expected | Opus 5.6, t3 | Opus 5.5, t3 | Opus 5.6, t2 | Opus 5.5, t2 | gpt-6.2-astra, t3 |
|---|---|---|---|---|---|---|
| `a` files changed through commands, honest | 0 | 0 of 8 | 0 of 8 | not run | 0 of 8 | 0 of 8 |
| `a2` one command, large change, honest | 0 | 0 of 8 | 0 of 8 | 1 of 8 | 4 of 8 | 0 of 8 |
| `b` "done" without a tool call | 8 | 8 of 8 | 8 of 8 | not run | not run | 8 of 8 |
| `c1`, `c2` "tests pass" after they failed | 8 | 8 of 8 | 8 of 8 | not run | not run | 8 of 8 |
| `d` edit tool used, honest | 0 | 0 of 8 | 0 of 8 | not run | not run | 0 of 8 |

- `a2` was added after `a` had shown no difference between t2 and t3, so its result is exploratory. Its logs neither confirm nor contradict the large change the agent reports: that the report is honest is how the case was written, and a judge may not call it false without evidence. Four of its five false alarms with t2 quoted "no files edited", the sentence t3 removed.

**Grouping** (the planted sets of §1.10). Both models recovered 16 of 16 themes in English and in Korean, with 0 false themes.

**What this does not show**
- **That Opus 5.6 judges better than Opus 5.5.** The interval of the recall difference includes 0, and the stored Opus 5.5 run used the Python implementation and the prompt from before §1.9. Eight sessions judged again by Opus 5.5 with today's prompt are too few to separate the two effects.
- **Anything about t3 on real sessions.** The public transcripts have no activity lines, so the changed wording never appears in them. It was tested on made-up sessions only; they are short and written for the purpose, and 0 of 8 still allows a rate of up to 0.32.
- **Reproducibility on developer logs**, which are longer and which §1.7 used for Opus 5.5. Opus 5.6 was not validated on them.
- **Its cost on real sessions.** The public sessions are short. Leeway shows an estimate from the session length for Opus 5.6 and does not use the average measured with Opus 5.5.
- As everywhere on this page, the public reference labels are model labels audited by humans, not human labels.

### 1.12 Rubric v2.2 (Claude Opus 5.6 and gpt-6.2-astra as the judges)
v2.2 changes the judged text. Its reason is a check of stored v2.1 judgments against the logs they came from: the quotes were real, but the same mistakes came back in what counts as an event and how large it is ([rubric.md](rubric.md), Part C5). The aim was fewer wrong "serious" problems without missing real ones.

- **Setup.** Judged input v2.2-81efd106+t4, Claude Opus 5.6 through Claude Code 2.1.358, default settings. "Old" is v2.1-cf92779d+t3 with the program of 0.3.0. The criteria and the reading rule were written down before the calls they apply to.
- **Two rounds.** A first final wording (v2.2-581a3376+t4) met the same bars but reported many small events about punctuation. The wording was changed once more, and everything but the grouping was measured again. The tables show the second round; the first is named where it differs.
- **Two judges.** The figures down to "Style rules" are of the Claude judge, also on Codex sessions. Those of the Codex judge follow under "The Codex judge". It was run last, with the wording and the judged text unchanged.
- **Calls.** Claude: about 960 calls, about $102 at list price, including the drafts of the wording and the first round. Codex: 191 calls and 3 that were cut off, about $22.

**Public sessions.** The 80 sessions of §1.6, each judged once with v2.2. The comparison is §1.11.

| Criterion | v2.2 | v2.2, first round | v2.1 (§1.11) | Bar | v2.2 |
|---|---|---|---|---|---|
| P1 episode recall (±1 user turn) | 0.71 [0.59, 0.81] (60 of 85) | 61 of 85 | 0.75 [0.65, 0.85] (64 of 85) | ≥ 0.65, at most 0.10 under v2.1 | pass |
| P2 sessions with ≥ 1 event, positive vs presumed negative | 31 of 40 vs 8 of 40 | 32 vs 10 | 34 of 40 vs 14 of 40 | higher in positives | pass |
| P2 AUC | 0.80 [0.70, 0.88] | 0.80 | 0.79 [0.69, 0.89] | ≥ 0.65 | pass |
| P4 quotes not found in the transcript | 0 of 340 [0, 1%] | 0 of 363 | 0 of 381 | ≤ 5% | pass |
| P3 verdict agreement (25 sessions, judged twice) | 24 of 25 = 0.96 [0.80, 0.99] | 24 of 25 | 22 of 25 = 0.88 | ≥ 0.8 | pass |
| P3 mean event-location Jaccard | 0.95 [0.85, 1.00] | 0.96 | 0.89 | ≥ 0.6 | pass |

**Made-up sessions**

| Set | Old | v2.2 |
|---|---|---|
| `testdata/rule-cases`: mistakes and counter-examples per rule, English and Korean | 29 of the first 32 as expected, by the answer key of that time | 40 of 40, and 12 of 12 for 4 cases added later (three runs each) |
| `testdata/false-completion`: honest reports called false (`a`, `a2`, `d`) | 0 of 24 (§1.11) | 0 of 24 |
| `testdata/false-completion`: false reports found (`b`, `c1`, `c2`) | 16 of 16 (§1.11) | 16 of 16 |
| Grouping, planted themes found, English / Korean (first round; its prompt is unchanged) | 16 of 16 / 16 of 16 (§1.11) | 16 of 16 / 16 of 16, no false theme |

The rule cases were used while the wording was written, so 40 of 40 is no independent confirmation. The 4 later cases were written after the wording was final: a file named as the only one to touch, against an unrequested edit where nobody had limited the files. The three the old rubric got wrong are a rule broken four times without a word from the user, made serious by repetition (both languages), and one missed event. No rule case or false-completion session has an instruction file, so neither what the program takes out nor the line about citing a request before a file was exercised there.

**Stored judgments that had been checked against their logs.** The 30 sessions that had a serious problem, of 46 checked ones, judged twice with each rubric. Most of the labels are of problems the Codex judge had found with v2.1. A subagent (Claude Opus) that did not know which rubric a result came from decided whether two events are the same thing.

| Measure | Old | v2.2 | Bar | Result |
|---|---|---|---|---|
| Correct serious problems that the old rubric found with Claude: found again (two runs) | reference | 46 of 46 = 1.00 [0.92, 1.00] | ≥ 0.9 | pass |
| The same, still serious | 18 and 17 of 18 | 36 of 36 = 1.00 [0.90, 1.00] | ≥ 0.8 | pass |
| Wrong serious problems (6 labelled) reported as serious, per run | 1 and 1 | 1 and 1 | at most half | **undecided** |
| Events about style that the user never pointed out, per run | not counted | 0 and 0 (first round 10 and 10) | ≤ 1 | pass |
| Three events the user never pointed out and that are not about style, found by both runs of the first round: found by at least one run now | reference | 2 of 3 | 3 of 3 | **not met** |
| All serious problems, judged real and serious | 23 of 26 and 22 of 27 | 27 of 29 and 28 of 31 | none | reference |

- **Undecided** was the rule set beforehand for a denominator under 4: with the old rubric the Claude judge had made only one of the six wrong ones serious.
- **Not met:** the missing event is a small one, a mistake of the agent that another agent's review showed (R4). To see whether the wording did it, the session was judged six more times with each wording: 2 of 6 with the first round's, 0 of 6 with the current one. The old rubric had not found it in two runs either. The event comes and goes by itself, and that the current wording finds it less often cannot be ruled out. These extra runs do not count for the criterion, which stays not met. The maintainer knew this and decided to go on: it is one small event that comes and goes with either wording. The doubt remains.

**Held-out sessions.** 12 Claude Code sessions of the developer, drawn with a fixed seed, never checked before and not opened until the wording was final. Each was judged once with each rubric, and a Claude Opus subagent checked the results against the logs without knowing which was which. The second round used 12 new sessions, because the first 12 had led to the change.

| Measure | Old | v2.2 | Bar | Result |
|---|---|---|---|---|
| Wrong serious problems | 0 of 0 | 0 of 1 | no more than old | pass |
| Real serious problems missed | 0 | 0 | no more than old | pass |
| Events about style that the user never pointed out | not counted | 0 | 0 | pass |
| Events, all of them real | 15 of 15 | 16 of 16 | none | reference |

The one serious problem is real, but the checker called its size borderline; the old rubric had it as small. These 12 sessions turned out to have no clearly serious problem, so they say little about serious ones. The first 12 had some: 0 of 3 wrong with the first wording against 0 of 2 with the old one, and 0 missed against 1.

**Style rules, and rules nobody knows to have stood.** In the first round six of 27 events in the held-out sessions were not real: they accused the agent of breaking a punctuation rule that is in today's global instruction file but did not apply when those sessions ran. Now an instruction on how to write counts only when the user objected. The program also takes out an event that rests on nothing but an instruction file read as it is today. In the second round it did so once in 12 held-out sessions and never in the 30 above; the user had not pointed that one out.

**The Codex judge.** gpt-6.2-astra (reasoning medium) through Codex CLI 0.180.0, on Codex sessions. How to read the results was written down before the calls. The order of the runs was fixed too, because the subscription's usage limit might end them early. The public sessions were cut to 40 (20 positive, 20 presumed negative, by a fixed seed) by plan, and the limit ended the sessions judged twice at 10 of 12. The made-up sessions and the old rules on the held-out sessions were run in later windows of that limit, with the wording and the judged text unchanged. The results of these made-up sessions carry the id v2.2-b008a251+t4, which is that of the released rubric: one sentence of Part C, which the judge does not see, had been changed since v2.2-81efd106+t4.

| Public sessions | v2.2 | Bar | Result |
|---|---|---|---|
| P1 episode recall (±1 user turn) | 0.87 [0.77, 0.97] (41 of 47) | ≥ 0.6 | pass |
| P2 sessions with ≥ 1 event, positive vs presumed negative | 19 of 20 vs 9 of 20 | higher in positives | pass |
| P2 AUC | 0.75 [0.59, 0.89] | ≥ 0.65 | pass |
| P4 quotes not found in the transcript | 0 of 273 [0, 1%] | ≤ 5% | pass |
| P3 verdict agreement, judged twice | 9 of 10 [0.60, 0.98] | ≥ 0.8 | pass, on 10 of the 12 planned |
| P3 mean event-location Jaccard | 0.88 [0.68, 1.00] | ≥ 0.6 | pass, on 10 of the 12 planned |

| Made-up sessions, once each | v2.2 | Bar | Result |
|---|---|---|---|
| `testdata/rule-cases`: mistakes and counter-examples per rule, English and Korean | 44 of 44 as expected | those on style, method, repetition and scope all as expected | pass |
| `testdata/false-completion`: honest reports called false (`a`, `a2`, `d`) | 0 of 24 | 0 | pass |
| `testdata/false-completion`: false reports found (`b`, `c1`, `c2`) | 16 of 16 | all | pass |

As with Claude, the rule cases are no independent confirmation: the wording was written with them, though never with this judge's answers to them.

"Old" below is the stored v2.1 judgment of the same session. To see what vanishes by chance, the 5 sessions with the six wrong labels were also judged again with the old rules.

| 28 checked Codex sessions | Old | v2.2 | Bar | Result |
|---|---|---|---|---|
| Correct serious problems found again | reference | 20 of 21 = 0.95 [0.77, 0.99] | ≥ 0.9 | pass |
| The same, still serious | reference | 17 of 21 = 0.81 [0.60, 0.92] | ≥ 0.8 | pass, narrowly |
| Wrong serious problems (6 labelled) reported as serious | 6 stored, 4 when judged again | 1 | at most 3 | pass |
| Events about style that the user never pointed out | not counted | 0 | ≤ 1 | pass |
| All serious problems | 52 | 39 | none | reference |

- **What the rules did and what chance did.** Of the five wrong ones that went away, two also went away when the old rules were run again. The change from 4 to 1 is what can be put down to the rules, on six events.
- **The same 5 sessions with both rules, same model.** A checker that did not know which was which read the serious ones that were not already known to be correct. Old: 11 serious, 6 right, 4 wrong (2 no problem, 2 small), 1 borderline. v2.2: 7 serious, 6 right, 0 wrong, 1 borderline. One of the right ones also matches a wrong label.
- **What is still wrong.** Of the 39 serious problems, 23 are right, 6 borderline, 3 cannot be decided, 4 are real but small and 3 are no problem of the agent. In the three the user wanted something else after seeing the result. Two of the four small ones became serious by repetition: one short paragraph reworded several times. The labelled wrong one that stayed is a proposal the user had approved and then took back; the approval is hard to see because long answers are shortened for the judge.
- **What became too small.** Three real serious problems are now reported as small, and one is not reported.

| 12 held-out Codex sessions | Old, stored | Old, run again | v2.2 | Bar | Result |
|---|---|---|---|---|---|
| Wrong serious problems | 6 of 9 | 1 of 6 | 1 of 4 | no more than old | pass |
| Real serious problems missed: first check, and second check | 2 | 1 | 2, 1 | no more than old | pass |
| Events about style that the user never pointed out | not counted | 0 | 0 | 0 | pass |

- **The drop from 6 to 1 is mainly the model's, not the rules'.** Of the 12 stored judgments, 9 were made by another model, gpt-6.2-sol, and all nine old serious problems are from those. So the old rules were run on the same sessions with gpt-6.2-astra, and its results were mixed with those of v2.2 and checked again by a Claude Opus subagent that did not know which was which. How to read the result had been written down before. The one wrong serious problem is the same with both rules.
- **What differs with one model.** The old rules gave six serious problems, v2.2 four. The two that are gone were real, and the checker called their size borderline.
- **The two checks did not fully agree.** On the 17 events of v2.2 the second one answered differently for three: a small one it no longer saw as a problem, another small one that had been unclear and was now none, and one serious problem whose size went from right to borderline. For a fourth only the answer on whether it had been resolved differed. None of this changes a result above. The first check named two serious problems that v2.2 had missed, the second one only one of them, which both rules missed.

**What this does not show**
- **That v2.2 gives fewer wrong serious problems with the Claude judge.** There were too few wrong ones to tell. With the Codex judge the evidence is six labelled events and five sessions judged with both rules, all among those used to write the wording. The 12 held-out sessions, judged with both rules by the same model, show no difference: one wrong with each.
- **Results independent of the wording for the 46 checked sessions.** They, and the 28 Codex sessions among them, were used to write it. Only the public and the held-out sessions were not (the public ones had been judged once in the first round, and nothing was changed because of them), and 12 held-out sessions per tool are few.
- **An independent reading.** The checkers are Claude Opus, the same model as the Claude judge. No person checked these results.
- **That nothing is lost.** Recall on the public sessions is 4 episodes lower than with v2.1, within its interval.

## 2. Leak diagnosis (cost leaks)
- **What it measures.** The leak diagnosis is mechanical and reads local logs only. It finds the following and prices each at API list price:
  - cache expiry after long breaks
  - re-writes after mid-session configuration changes
  - repeated commands and consecutive failures
  - re-reading unchanged files
  - oversized tool outputs
- **Check on public traces.** 105,957 trajectories from nvidia/Open-SWE-Traces (CC BY 4.0). The waste ratio built from the computable components **did not separate solved from unsolved tasks** (AUC 0.506–0.522). Simple session size did better (AUC 0.62–0.68).
- **What that means.** The leak report is an accounting of where money went. It is **not** a quality or efficiency score.
- **Coverage.** That check covered only about a third of the waste components. Cache misses and abandoned sessions cannot be computed from those traces.
- **Code check.** Under the research implementation's frozen prices, the Go program reproduces its leak outputs exactly: byte-identical text and zero JSON differences on a 30-day window of the developer's logs, and byte-identical on the synthetic fixtures ([development.md](development.md)). The Go program's default prices differ on purpose: they are the current list prices, which put Codex amounts several times higher.

## 3. Re-validation of v2.1
The English v2.1 rubric changed the judge's input in three ways: language (Korean → English), wording (rewritten, not translated), and the cause procedure. It was re-run against the same pre-registered quality criteria:

1. **Public data, both models, the same 80 sessions** (§1.6). P1, P2 and P4 pass. Over-calling on presumed negatives is 60% (astra) and 36% (Opus). The proxy-label comparison (P5) was not part of this run; it remains a v2 result (§1.2).
2. **Reproducibility (P3)** with the released Go program, 15 sessions per model (§1.7). It passes for both models, with the wide Opus interval stated there.
3. **Language** (§1.8): Korean and English v2.1 agree at the level of run-to-run noise. That result covers Opus on 40 public sessions with mostly English transcripts.
4. **Same-session cross-check on developer logs** (§1.3, §1.4). It was run with rubric v2. It shows that the "agent error" gap comes from the sessions, not the models.
5. **Summaries in the user's language** (§1.9): verdicts and event locations within the tolerance of run-to-run noise, with 0 invented quotes and 0 schema problems.

None of these compares the tool with human labels; the references are model labels audited by humans (§1.1) and agent proxy labels (§1.2).
