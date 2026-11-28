# Your AI coding agents, overall: Fair

2025-12-21 – 2026-01-20

| | Rating (good · fair · poor) | Details |
|:--|:--|:--|
| Did what you asked | not checked yet | The in-depth check has not been run for 1 Antigravity CLI sessions in this period. To run it: `agent-leeway drift --tool agy --since 30d` (it shows what it would send and asks first) |
| Money wasted by habits | **Fair** | $0.02 of $0.22 (9.1%) · $0.01 less to reach Good |

_Rated on cost only: the in-depth check has not been run yet._

> **!** Antigravity CLI is read experimentally: its log format is not documented, and its cache re-processing is shown as a reference by the time since the previous response, outside the leak and the rating.

### Fix first: Tell the agent to stop after two failures

Repeated and failing commands cost $0.02, 2 times. One session alone cost $0.02.

[Source](https://github.com/Mango-Juice/agent-leeway/blob/main/docs/validation.md) · **→ [Show what happened](#f-leak-let-repeat)**

Then: [Name the file](#f-leak-no-map)

---

<a id="f-leak-let-repeat"></a>
## Fix 1 of 2: Tell the agent to stop after two failures

**Repeated and failing commands cost $0.02, 2 times. One session alone cost $0.02.**

This is our own measurement of your logs. [Source](https://github.com/Mango-Juice/agent-leeway/blob/main/docs/validation.md)

_How sure: Measured_

`All projects · ~/.gemini/GEMINI.md`

```text
Stop and report the cause after two failures in a row, or before running the same command a third time unchanged.
```

<a id="f-leak-no-map"></a>
## Fix 2 of 2: Name the file in your request

**Rereading the same files cost $0.01, 1 time. One session alone cost $0.01.**

The Antigravity docs say unrelated files compete with the lines that matter for your edit. [Source](https://antigravity.google/docs/learn/context-and-tokens/)

_How sure: Measured_

## What is going well

- **91%** of what you spent had no waste we could find

## Where it went off, and where the money went

### Where the money went

Repeating failing commands cost the most: $0.02. Habits wasted $0.02 in all, out of $0.22 spent.

| | Details |
|:--|--:|
| Repeating failing commands | $0.02 (100%) |
| Rereading the same files | $0.01 (50%) |

_Each bar is a share of the $0.02 lost to habits. Other is cost whose cause the logs do not record._

### Where the agent went off

The in-depth check has not been run for 1 Antigravity CLI sessions in this period. The in-depth check reads each session and finds where the agent did something other than what you asked, and why. To run it: `agent-leeway drift --tool agy --since 30d` (it shows what it would send and asks first)


Not checked in depth yet: 1 Antigravity CLI sessions in this period. To see what would be checked (nothing is sent): agent-leeway drift --dry-run --tool agy --since 30d

## Look things up

The rest of the report, in full.

### Antigravity CLI: cache re-processing by gap

Gemini publishes no cache lifetime, so these responses are grouped by the time since the previous one, and the cause is not known. Re-processing of up to 2,050 tokens, which Gemini does whenever a turn adds less, is not counted. These amounts are not part of the leak or the rating.

| | |
|:--|:--|
| Under 5 minutes | $0.00 (0 responses) |
| 5 to 60 minutes | $0.03 (1 response) |
| Over 60 minutes | $0.00 (0 responses) |

### How we checked

- **What we read**: Antigravity CLI logs on this computer, 2025-12-21 to 2026-01-20. 1 session.
- **How sessions were checked**: Each tool's own model read each session against a fixed rubric (?). The two judges are calibrated differently, so their results are kept apart.
- **Where the dollars come from**: API list prices, checked 2026-11-22. A subscription is not billed this way.
- **Privacy**: This page was made on this computer. Nothing was sent anywhere to build it.
- Antigravity CLI is read experimentally: its log format is not documented, and its cache re-processing is shown as a reference by the time since the previous response, outside the leak and the rating.
- Not checked in depth yet: 1 Antigravity CLI sessions in this period. To see what would be checked (nothing is sent): agent-leeway drift --dry-run --tool agy --since 30d

[Full method and known limits](https://github.com/Mango-Juice/agent-leeway/blob/main/docs/validation.md)
