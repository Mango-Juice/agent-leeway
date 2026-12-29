# Validation summary

How well the in-depth check (`drift`) was measured to work, and its limits. Results come from public data and from the logs of **one developer**, of which only aggregate numbers are given. The pass bars were written down before the results were seen. Nothing below compares the tool with **human** labels directly.

The setup, the superseded rounds and the readings left out here are in [this page as of 0.4.0](https://github.com/Mango-Juice/agent-leeway/blob/v0.4.0/docs/validation.md).

## In short

- **Current rules (v2.2), public sessions.** Claude Opus 5.6 found 71% of the user-visible misalignment episodes and separated sessions with episodes from presumed-clean ones with AUC 0.80. gpt-6.2-astra, on half as many sessions, found 87% with AUC 0.75. No quote was missing from the transcript (§1.12).
- **Reproducibility.** Judged twice with v2.2, 24 of 25 sessions (Claude) and 9 of 10 (Codex) got the same verdict.
- **Grouping.** All planted themes were recovered with no false theme, in English and Korean (§1.10).
- **The cost check** is an accounting of where money went, not a quality score (§2).

### Limits
- **No direct validation against human labels.** The public reference labels were produced by a model and audited by humans (extraction precision 0.93, cause accuracy 0.72). The developer-log comparisons used labels by agents.
- **Verdicts depend on the model.** Two models judging the same sessions agreed with weighted κ 0.61. The report always names the model used.
- **"Missing or ambiguous instruction" is the weakest cause**: recall of the public label is 0.33 (Opus) and 0.23 (astra) with v2.1, on 6 and 13 episodes.
- **The Codex judge over-calls.** It found events in 55% of presumed-clean public sessions with v2 and 60% with v2.1, against 36% for Opus. With v2.2 it was 9 of 20 on a part of them, against 8 of 40 for Opus 5.6.
- **Past Claude Code sessions do not record instruction files.** The check uses your *current* files, which may differ from what applied then. Since v2.2 an event that rests on nothing but such a file is left out, unless you objected or it did harm that cannot be undone.
- **Lower-tier judges are not covered.** In an early run one of them quoted text that was not in the transcript in 23% of its quotes. The tool warns when one is chosen.
- **Built on one developer's logs.** The rules were refined on the same developer's sessions, so results on that sample may be optimistic; public-data results take priority. Silent drift (hand edits, restarts elsewhere) cannot be checked on public data.

## 1. The in-depth check

**Version ids.** The judge sees only Part B of the rubric and the settings S1–S10; the id is a hash of the whole file and the judging instruction.

| Id | What it is | Checked in |
|---|---|---|
| v2 | the rubric in Korean, judged by the research implementation | §1.1–§1.4 |
| v2.1-3fbcc065, v2.1-b636272b, v2.1-cf92779d | v2.1 in English; the judged text is the same byte for byte in all three | §1.6–§1.8 |
| v2.1-cf92779d+t2 | summaries in the user's language | §1.9 |
| v2.1-cf92779d+t3 | "no files edited" no longer said of sessions that changed files through commands | §1.11 |
| **v2.2-b008a251+t4** | current. Most runs of §1.12 carry the unpublished id v2.2-81efd106+t4, whose judged text is the same | §1.12 |

**How it is judged.** One call per session, by the session's own provider, with a verbatim quote for every event. The program checks that each quote is at the cited place and works out the verdict from the events.

### 1.1 Public data
80 SpecStory session histories from public GitHub repositories: 40 with at least one validated misalignment episode in the replication package of Tang et al. (2026), and 40 from the same repositories without one, which are only *presumed* negative. The model that made the labels (GPT-5.4) is of the same family as gpt-6.2-astra, so agreement with astra may flatter it; the figures of Opus are the more cautious ones. Brackets are 95% intervals. With rubric v2:

| Measure | Opus 5.5 | gpt-6.2-astra | Bar |
|---|---|---|---|
| Recall of user-visible episodes (±1 user turn) | 0.67 [0.57, 0.77] | 0.87 [0.80, 0.94] | ≥ 0.6 |
| Same, also counting defect reports | 0.91 | 0.95 | none |
| AUC (events per session, positive vs presumed negative) | 0.72 [0.61, 0.83] | 0.74 [0.63, 0.84] | ≥ 0.65 |

### 1.2 The developer's own logs
120 direct sessions with rubric v2: verdict agreement on a re-run 0.97 for both models (bar 0.8), event-location overlap 0.86 and 0.93 (Jaccard, bar 0.6), quotes not found 0.1% and 0.2% (bar 5%).

- **Compressed Codex logs were missing.** The development runs did not read them, so the sessions were drawn without most of one month and part of two others. The program reads them now. The verdicts of the sessions drawn are not affected.
- **Cost of a check at list prices:** $0.24 per session with Opus 5.5 (40 sessions) and $0.21 with gpt-6.2-astra (80 sessions).

### 1.3 Differences between models
On the same 44 developer sessions the two models agreed on 0.73 of verdicts (weighted κ 0.61), and on matched events on 0.68 of the four causes and 0.88 of the three groups.

### 1.4 Cause attribution, and why the report shows three groups
- "Agent error" was 63% of the events Opus judged and 29% of astra's because they judged *different* sessions; on the same sessions they were within 3 to 4 points of each other.
- On 72 matched events of the same 79 public sessions the four causes agreed in 0.71 of pairs, three groups (agent side, prompt side, undeterminable) in 0.83. Agreement with the public labels rose from 0.46–0.57 to 0.69–0.74. So the report leads with three groups.
- Ten of 16 genuine disagreements were instruction violation versus agent error. v2.1 therefore fixed the order of the cause tests and what each needs as evidence.

### 1.6 Rubric v2.1 on public data

| Criterion | v2.1 | v2 | Result |
|---|---|---|---|
| P1 episode recall, ≥ 0.6 | Opus 0.67 [0.57, 0.77], astra 0.88 [0.81, 0.94] | 0.67 / 0.87 | pass |
| P2 AUC, ≥ 0.65 | Opus 0.71 [0.60, 0.82], astra 0.74 [0.63, 0.84] | 0.72 / 0.74 | pass |
| P4 quotes not found, ≤ 5% | Opus 0.3%, astra 0.2% | 0.1% / 0.2% | pass |
| Agreement between the models, four causes / three groups | 0.80 / 0.87 | 0.71 / 0.83 | higher, as expected |
| Agreement with the public cause labels, four causes | Opus 0.49, astra 0.44 | 0.57 / 0.46 | **lower, not as expected** |
| Same, three groups | Opus 0.78, astra 0.74 | 0.74 / 0.69 | higher, as expected |
| astra: presumed-negative sessions with any event | 0.60 | 0.55 | **higher, not as expected** |

### 1.7 Reproducibility of v2.1 with the Go program
15 developer sessions per model, judged twice through the real CLIs (60 calls: every lock-down flag accepted, no tool use, no schema problem). The bars are 0.8 for the verdict and 0.6 for event locations.

| Model | Same verdict | Mean event-location Jaccard |
|---|---|---|
| Opus 5.5 | 13/15 = 0.87 [0.62, 0.96] | 0.84 |
| gpt-6.2-astra | 15/15 = 1.00 [0.80, 1.00] | 0.91 |

### 1.8 Language of the rubric
A Korean translation of v2.1 and the English text gave the same verdict in 0.875 of 40 public sessions with Opus, as often as one run of the same rubric agrees with another.

### 1.9 Summaries in the user's language (t2)
The sessions of §1.7 judged again (13 of the 15 with astra). Agreement with the earlier run was 0.80 (Opus) and 0.92 (astra) for the verdict and 0.71 and 0.91 for event locations, all within the tolerance set beforehand. All 84 summaries in Korean sessions were in Korean, and no quote was translated.

### 1.10 Grouping by meaning
The bar: at most 5% false themes and at least 70% of the planted ones recovered, for each model and language, and no real theme that both blind raters call wrong.

- **Planted sets** (`testdata/grouping-check`): 16 of 16 themes recovered and 0 false ones, for both models in both languages.
- **Real sessions**: in the first round one of two Claude Code themes was wrong (unrelated agent mistakes joined under a rule the person never stated). The prompt was changed and a code check added: a theme stays only if the person's own words state it in at least two sessions. In the second round the wrong theme was gone, and no theme failed.
- With one Claude Code theme and four Codex themes on real sessions, this cannot say how often a wrong theme appears on other people's logs.

### 1.11 Claude Opus 5.6 as the judge (v2.1-cf92779d+t3)
The bars of §1.6 and §1.7, on the same 80 public sessions; 25 of them judged twice.

| Criterion | Opus 5.6 | Opus 5.5, stored | Result |
|---|---|---|---|
| P1 episode recall | 0.75 [0.65, 0.85] | 0.67 [0.54, 0.79] | pass |
| P2 AUC | 0.79 [0.69, 0.89] | 0.71 [0.60, 0.82] | pass |
| P4 quotes not found | 0 of 381 | 1 of 327 | pass |
| P3 same verdict / event-location Jaccard | 22 of 25 = 0.88 [0.70, 0.96] / 0.89 | see §1.7 | pass |
| Sessions with "said it was done when it was not" (R6c) | 22 | 15 | no bar |

- **False completion** (`testdata/false-completion`): with t3, Opus 5.6, Opus 5.5 and gpt-6.2-astra each called 0 of 24 honest reports false and found 16 of 16 false ones. With t2, Opus 5.5 had called 4 of 8 honest reports of case `a2` false.
- **Grouping:** both Claude models recovered 16 of 16 planted themes in each language, with 0 false ones.
- **Not shown:** that Opus 5.6 judges better than Opus 5.5 (the interval of the difference includes 0), and its cost and reproducibility on long developer sessions.

### 1.12 Rubric v2.2
v2.2 changes what counts as an event and how large it is ([rubric.md](rubric.md), Part C5). The aim was fewer wrong "serious" problems without missing real ones.

**Public sessions.** Claude Opus 5.6 judged all 80; gpt-6.2-astra judged 40, to keep within a usage limit.

| Criterion | Opus 5.6 | gpt-6.2-astra | Bar |
|---|---|---|---|
| P1 episode recall | 0.71 [0.59, 0.81] (60 of 85) | 0.87 [0.77, 0.97] (41 of 47) | Opus ≥ 0.65 and at most 0.10 under v2.1; astra ≥ 0.6 |
| P2 sessions with an event, positive vs presumed negative | 31 of 40 vs 8 of 40 | 19 of 20 vs 9 of 20 | higher in positives |
| P2 AUC | 0.80 [0.70, 0.88] | 0.75 [0.59, 0.89] | ≥ 0.65 |
| P4 quotes not found | 0 of 340 | 0 of 273 | ≤ 5% |
| P3 same verdict, judged twice | 24 of 25 = 0.96 [0.80, 0.99] | 9 of 10 [0.60, 0.98] | ≥ 0.8 |
| P3 event-location Jaccard | 0.95 | 0.88 | ≥ 0.6 |

Every bar was met. P3 of astra rests on 10 of the 12 sessions planned.

**Made-up sessions.** Both judges found 16 of 16 false completions and called 0 of 24 honest reports false. On `testdata/rule-cases` Opus had 40 of 40 as expected and 12 of 12 for 4 cases added later (three runs each); astra had 44 of 44. The first 40 were used while the wording was written, so they are no independent confirmation.

**Stored judgments checked against their logs.** 30 developer sessions with Claude (two runs each), 28 with Codex. "Old" is v2.1.

| Measure | Opus 5.6 | gpt-6.2-astra | Bar |
|---|---|---|---|
| Correct serious problems found again | 46 of 46 | 20 of 21 | ≥ 0.9 |
| The same, still serious | 36 of 36 | 17 of 21 = 0.81 | ≥ 0.8 |
| Wrong serious problems (6 labelled) still serious | 1 per run, old 1: **undecided** | 1; old 6 stored, 4 when judged again | at most half |
| Style events the user never pointed out | 0 | 0 | ≤ 1 |
| Three small events not about style found again | 2 of 3: **not met** | not measured | 3 of 3 |

**All serious problems of the Codex judge.** With v2.2 it reported 39 on its 28 sessions (52 before). A checker found 23 of them right, 6 borderline, 4 real but small and 3 no problem of the agent; 3 could not be decided.

**Held-out sessions.** 12 sessions per tool, drawn by a fixed seed and not opened before the wording was final. Wrong serious problems: Claude 0 of 1 (old 0 of 0); Codex 1 of 4 (old, same model, 1 of 6). No more real ones were missed than with the old rules.

**What this does not show**
- **That v2.2 gives fewer wrong serious problems with the Claude judge**: there were too few to tell. With the Codex judge the evidence is six labelled events, all among those used to write the wording; the held-out sessions show no difference.
- **An independent reading.** The checkers of the developer sessions were Claude Opus, the same model as the Claude judge. No person checked them.
- **That nothing is lost.** Recall on the public sessions is 4 episodes lower than with v2.1, within its interval, and with the Codex judge three real serious problems became small and one was not reported.
- **Antigravity CLI sessions**: no judge was measured on them.

## 2. The cost check
- It reads local logs with plain code and prices cache expiry, cache rewrites, repeated commands, failures, re-reads and oversized outputs at API list prices.
- On 105,957 public trajectories (nvidia/Open-SWE-Traces, CC BY 4.0) the waste ratio built from the computable third of these components **did not separate solved from unsolved tasks** (AUC 0.506–0.522; session size alone 0.62–0.68). So it is **not** a quality or efficiency score.
