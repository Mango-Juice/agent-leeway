# Your AI coding agents, overall: Too early

2025-12-21 – 2026-01-20

| | Rating (good · fair · poor) | Details |
|:--|:--|:--|
| Did what you asked | not checked yet | No in-depth result yet for 1 Antigravity CLI session in this period. To run it: `agent-leeway drift --tool agy --since 30d --model agy=claude` (or agy=codex, agy=agy) |
| Money lost to habits | too little to judge yet | $0.02 of $0.22 (9.1%) · API list prices, not a subscription bill · Cost is rated from $5 of spend and 10 sessions; this period has 1 session. |

> **!** Antigravity CLI is read experimentally: its log format is not documented, and its cache re-processing is shown as a reference by the time since the previous response, outside the money lost to habits and the rating.

**First habit to fix:** [Tell the agent to stop after two failures](#f-leak-let-repeat)

Then: [Name the file in your request](#f-leak-no-map)

---

<a id="f-leak-let-repeat"></a>
## Fix 1 of 2: Tell the agent to stop after two failures

**Repeated and failing commands: 2 times, $0.02 in all. More than half, $0.02, came from one session (15 Jan, trail-planner).**

This is our own measurement of your logs. [Source](https://github.com/Mango-Juice/agent-leeway/blob/main/docs/validation.md)

_How sure: Measured_

**Antigravity CLI:** Add a standing rule that tells the agent to stop and report after two failures in a row. → `~/.gemini/GEMINI.md`

<a id="f-leak-no-map"></a>
## Fix 2 of 2: Name the file in your request

**Rereading the same files: 1 time, $0.01 in all. More than half, $0.01, came from one session (15 Jan, trail-planner).**

The Antigravity docs say unrelated files compete with the lines that matter for your edit. [Source](https://antigravity.google/docs/learn/context-and-tokens/)

_How sure: Measured_

**Antigravity CLI:** In each request, name the file and the result you want, and keep your instruction file short. → `GEMINI.md`

## Why sessions went off, and where the money went

### Where the money went

Repeating failing commands cost the most: $0.02.

| | Details |
|:--|--:|
| Repeating failing commands | $0.02 (100%) |
| Rereading the same files | $0.01 (50%) |

_Each bar is a share of the $0.02 lost to habits._

### Why sessions went off

No in-depth result yet for 1 Antigravity CLI session in this period. The in-depth check reads each session and finds where the agent did something other than what you asked, and why. To run it: `agent-leeway drift --tool agy --since 30d --model agy=claude` (or agy=codex, agy=agy)


## Look things up

The rest of the report, in full.

### Antigravity CLI: text re-read, by time since the last response

Gemini publishes no cache lifetime, so these responses are grouped by the time since the previous one, and the cause is not known. Re-processing of up to 2,050 tokens, which Gemini does whenever a turn adds less, is not counted. These amounts are not part of the money lost to habits or the rating.

| | |
|:--|:--|
| Under 5 minutes | $0.00 (0 responses) |
| 5 to 60 minutes | $0.03 (1 response) |
| Over 60 minutes | $0.00 (0 responses) |

### How we checked

- **What we read**: Antigravity CLI logs on this computer, 2025-12-21 to 2026-01-20. 1 session.
- **How sessions were checked**: Each tool's own model read each session against a fixed rubric. The judges are calibrated slightly differently.
- **Where the dollars come from**: API list prices, checked 2026-12-23. A subscription is not billed this way.
- **Privacy**: This page was made on this computer. Nothing was sent anywhere to build it.
- Antigravity CLI is read experimentally: its log format is not documented, and its cache re-processing is shown as a reference by the time since the previous response, outside the money lost to habits and the rating.

[Full method and known limits](https://github.com/Mango-Juice/agent-leeway/blob/main/docs/validation.md)

[Think a diagnosis here is wrong? Report it on GitHub (only the version is filled in)](https://github.com/Mango-Juice/agent-leeway/issues/new?template=wrong-diagnosis.yml&version=0.1.0-dev)
