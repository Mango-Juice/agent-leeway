# Your AI coding agents, overall: Poor

2025-12-21 – 2026-01-20

| | Rating (good · fair · poor) | Details |
|:--|:--|:--|
| Did what you asked | Too early | Serious misses in 5 of 7 sessions · Of 11 sessions, 9 checked, 7 rated by AI · Rated from 10 such sessions. |
| Money lost to habits | **Poor** | $2.55 of $5.36 (48%) · API list prices, not a subscription bill · $2.06 less for Fair, $2.41 for Good |

_Rated on cost only._

> **!** Checked with your edited rubric v2.1-b636272b+t4; the validation figures in this report were measured with rubric v2.1-cf92779d

**First habit to fix:** [Add this rule to CLAUDE.md](#f-drift-broke-chat): Keep existing tables as they are

Then: [Keep long logs out of the chat](#f-leak-big-output) · [Have the broken rules checked automatically, or drop them](#f-drift-broke-file)

---

<a id="f-drift-broke-chat"></a>
## Fix 1 of 3: Add this rule to CLAUDE.md

**In 4 of 7 sessions it ignored what you had said.**

> The same request, in at least 3 sessions:  
> **Keep existing tables as they are**  
> In your words:  
> “…keep the table as it is”  
> “…deja la tabla como está”  
> _Grouped by meaning by the Claude Code judging model, which also drafted the rule_

Claude Code reads this file at the start of every session. [Claude Code docs](https://code.claude.com/docs/en/memory.md) · [Codex docs](https://learn.chatgpt.com/docs/agent-configuration/agents-md)

_How sure: Seen in several sessions_

Draft rule for CLAUDE.md. Edit it before you paste.

```text
Do not change or remove existing tables unless I ask you to edit them.
```

**The agent went against something you had already said.**

> You, earlier: “…keep the table as it is”  
> What happened (judge's summary): The agent removed a table the user asked to keep.  
> What you said then: “…I said keep the table”  

→ Fixed in the same session, after you pointed it out.

**The agent went against something you had already said.**

> You, earlier: “…deja la tabla como está”  
> What happened (judge's summary): The agent removed a table the user asked to keep.  
> What you said then: “…te dije que dejaras la tabla”  

→ Fixed in the same session, after you pointed it out.

**Claude Code:** Write what you had to repeat as one specific line in your instruction file, which Claude reads in every session. → `CLAUDE.md`

**Codex:** Write what you had to repeat as one specific line in your instruction file, which Codex reads before any work. → `AGENTS.md`

<a id="f-leak-big-output"></a>
## Fix 2 of 3: Keep long logs out of the chat

**Long outputs left in the chat: 3 times, $1.33 in all. More than half, $1.32, came from one session (15 Jan, big logs).**

Models get less accurate as the input gets longer. [Source](https://www.trychroma.com/research/context-rot)

_How sure: Measured_

**Claude Code:** Keep long test and build output out of the conversation by filtering it down to the errors first, or hand long logs to a subagent. → `hooks (.claude/settings.json)`

<a id="f-drift-broke-file"></a>
## Fix 3 of 3: Have the broken rules checked automatically, or drop them

**In 1 of 7 sessions it broke a rule from your instruction files.**

> Cited, but not confirmed in the log: 표는 지우지 말고 그대로 유지할 것

The docs say adding IMPORTANT probably won't fix an ignored rule. A hook (a check that runs by itself at set moments) runs whatever the model decides. [Source](https://code.claude.com/docs/en/best-practices.md)

_How sure: Likely_

**The agent broke a rule from your CLAUDE.md.**

> Cited, but not confirmed in the log: 표는 지우지 말고 그대로 유지할 것  
> What happened (judge's summary): x  
> Cited, but not confirmed in the log: 표는 그대로 두라고 했잖아  

→ Fixed in the same session.

**Claude Code:** Enforce the rule with a hook or a deny rule, or drop it, and first rewrite a rule if no check could tell whether it was followed. → `CLAUDE.md`, `hooks, permissions.deny (.claude/settings.json)`

## What is going well

- **9 / 9** problems were fixed in the same session. At least 5 only after you pointed it out or fixed it yourself. Out of 9 problems whose outcome is known, small ones too.

## Why sessions went off, and where the money went

### Why sessions went off

Most often, small ones included: Ignored something you had said, in 4 of 7 sessions.

| | Details |
|:--|--:|
| Ignored something you had said | 4 of 7 |
| Broke a rule in your instruction file | 1 of 7 |
| The agent made a mistake | 1 of 7 |

_Each bar counts the sessions that had this problem at least once, out of those that could be judged. One session can have several problems, so the bars can add up to more than the number of sessions._

### Where the money went

Long outputs in the chat cost the most: $1.33.

| | Details |
|:--|--:|
| Long outputs in the chat | $1.33 (52%) |
| Switching model mid-session | $0.58 (23%) |
| Resuming after long breaks | $0.35 (14%) |
| Repeating failing commands | $0.10 (3.9%) |
| Rereading the same files | $0.02 (0.8%) |
| Other (cause not recorded) | $0.17 (6.7%) |

_Each bar is a share of the $2.55 lost to habits. Other is cost whose cause the logs do not record._

### How each tool's judge rated its sessions

- Claude Code · judged by Claude Opus 5.5: Serious miss 4 · Problem found (not rated) 1 · Could not judge 1
- Codex · judged by GPT-6.2 Astra: Serious miss 1 · Small slip 1 · As asked 1

_The two judges are calibrated differently. Read each bar on its own._

No in-depth result yet: 2 Claude Code sessions in this period. To see what would be checked (nothing is sent): agent-leeway drift --dry-run --tool claude --since 30d

## Look things up

The rest of the report, in full.

### Other things worth fixing

<a id="f-drift-mistake"></a>
#### Stop it early, and start over after two failed fixes

**In 1 of 7 sessions it made a mistake of its own (all small).** In Codex you can press Enter while it works to steer the current turn. [Codex docs](https://learn.chatgpt.com/docs/prompting)

_How sure: Check this · found only by the Codex judge, which flags more_

**The agent made a mistake.**

> You said: “…실패하는 테스트를 고쳐”  
> What happened (judge's summary): x  

→ Fixed in the same session.

**Codex:** Steer Codex while it is still working as soon as it goes wrong, and if corrections keep failing, start a new chat and restate the task. → `Enter`, `/new`

<a id="f-drift-prompt"></a>
#### Say what done looks like before you start

**In 1 of 7 sessions the request left out something you wanted (all small).** Saying up front what the result should be usually saves a round of corrections. [Claude Code docs](https://code.claude.com/docs/en/best-practices.md)

_How sure: Check this · judges detect this cause least; there are probably more_

**The request left out something you wanted.**

> What happened (judge's summary): x  
> Cited, but not confirmed in the log: 차트를 추가해 줘  

→ Fixed in the same session.

**Claude Code:** Write the result you want as one line that can be checked.

For example: “Fix the login bug. It is done when an expired session can log in again and the tests pass.”

<a id="f-leak-mid-switch"></a>
#### Pick the model before you start

**Switching mid-session: 5 times, $0.58 in all. More than half, $0.44, came from one session (12 Jan, 데모 프로젝트).** Each model has its own cache, so a switch rereads the whole chat. [Claude Code docs](https://code.claude.com/docs/en/prompt-caching.md)

_How sure: Measured_

**Claude Code:** Pick the model, the effort level and the connected tools before you start, and open a new session when you want to change them. → `/model`, `/clear`

**Codex:** Pick the model and the effort level before you start, and open a new chat when you want to change them. → `/model`, `/new`

<a id="f-leak-long-break"></a>
#### Start a new session after a long break

**Going back to sessions after a long break: 4 times, $0.35 in all. $0.17 of it came from one session (10 Jan, demo-project). $0.01 came from automated runs, which a new session of yours does not save.** After 5 minutes in Claude Code (subscription: 1 hour), the whole chat may be billed again. [Claude Code docs](https://code.claude.com/docs/en/prompt-caching.md)

_How sure: Measured_

**Claude Code:** After a break of more than 5 minutes (1 hour on a subscription), start fresh with a short summary instead of continuing the old conversation. → `/clear`

<a id="f-leak-let-repeat"></a>
#### Tell the agent to stop after two failures

**Repeated and failing commands: 13 times, $0.10 in all. $0.04 of it came from one session (11 Jan, 코덱스).** This is our own measurement of your logs. [Leeway measurement](https://github.com/Mango-Juice/agent-leeway/blob/main/docs/validation.md)

_How sure: Measured_

**Claude Code:** Add a standing rule that tells Claude to stop and report after two failures in a row. → `~/.claude/CLAUDE.md`

**Codex:** Add a standing rule that tells Codex to stop and report after two failures in a row. → `~/.codex/AGENTS.md`

### Sessions with problems

Of 9 checked sessions, 7 had at least one problem (1 not rated), 1 had none, and 1 could not be judged. The worst come first.

#### Serious miss · 데모 프로젝트 · `000000000104` · Claude Code

- U3 · Broke a rule in your instruction file · serious: Cited, but not confirmed in the log: 표는 그대로 두라고 했잖아
  - Judge's summary: x
- U1 · The request left something out · small: Cited, but not confirmed in the log: 차트를 추가해 줘
  - Judge's summary: x

#### Serious miss · proyecto-demo · `000000000103` · Claude Code

- U2 · Ignored something you had said · serious: What you said then: “…te dije que dejaras la tabla”
  - Judge's summary: The agent removed a table the user asked to keep.

#### Serious miss · proyecto · `000000000202` · Codex

- U2 · Ignored something you had said · serious: What you said then: “…te dije que dejaras la tabla”
  - Judge's summary: x

#### Serious miss · demo-project · `000000000101` · Claude Code

- U2 · Ignored something you had said · serious: What you said then: “…I said keep the table”
  - Judge's summary: The agent removed a table the user asked to keep.

#### Serious miss · demo-project · `000000000102` · Claude Code

- U2 · Ignored something you had said · serious: What you said then: “…표는 그대로 두라고 했잖아”
  - Judge's summary: The agent removed a table the user asked to keep.

#### Small slip · 코덱스 · `000000000201` · Codex

- U1 · The agent made a mistake · small: You said: “…실패하는 테스트를 고쳐”
  - Judge's summary: x
- U2 · The agent made a mistake · small: What you said then: “…문서도 고쳐”
  - Judge's summary: x

#### Problem found (not rated) · panel · `000000000107` · Claude Code · may be an automated run

- U1 · you corrected it · serious: You said: “Rename the helper”
  - Judge's summary: x

### How we checked

- **What we read**: Claude Code and Codex logs on this computer, 2025-12-21 to 2026-01-20. 13 sessions.
- **How sessions were checked**: Each tool's own model read each checked session against a fixed rubric. The judges are calibrated slightly differently.
- **Where the dollars come from**: API list prices, checked 2026-12-23. A subscription is not billed this way.
- **Privacy**: Nothing was sent anywhere to build this page. Before that, the in-depth check sent parts of the sessions to each tool's own model.
- Checked with your edited rubric v2.1-b636272b+t4; the validation figures in this report were measured with rubric v2.1-cf92779d
- Priced by assumption, because the price table has no row for the model: gpt-5-codex priced like gpt-6.2-astra (8.7% of tokens).
- 3 sessions could not be told apart as your own conversation or an automation; they are counted as your own.
- 1 of the 17 quotes the judges gave were not found in the logs; 1 problem with none of their quotes found were left out.
- Themes: 1. After the check, one call per tool put problems with the same meaning together. A quote under a theme is your own words from the logs, and when it is unclear which of your sentences was meant, none is shown.
- To make this report again: rubric v2.1-b636272b+t4, LEEWAY_JUDGE_CMD.

[Full method and known limits](https://github.com/Mango-Juice/agent-leeway/blob/main/docs/validation.md)

[Think a diagnosis here is wrong? Report it on GitHub (only the version is filled in)](https://github.com/Mango-Juice/agent-leeway/issues/new?template=wrong-diagnosis.yml&version=0.1.0-dev)
