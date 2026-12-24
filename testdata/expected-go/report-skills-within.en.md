# Your AI coding agents, overall: Too early

2026-01-30 – 2026-03-01

| | Rating (good · fair · poor) | Details |
|:--|:--|:--|
| Did what you asked | not checked yet | No in-depth result yet for 22 Claude Code sessions in this period. To run it: `agent-leeway drift --since 30d` (it shows what it would send and asks first) |
| Money lost to habits | too little to judge yet | $0.00 of $0.65 (0%) · API list prices, not a subscription bill · Cost is rated from $5 of spend and 10 sessions; this period has 23 sessions. |

---

## Why sessions went off, and where the money went

### Why sessions went off

No in-depth result yet for 22 Claude Code sessions in this period. The in-depth check reads each session and finds where the agent did something other than what you asked, and why. To run it: `agent-leeway drift --since 30d` (it shows what it would send and asks first)


## Look things up

The rest of the report, in full.

### Other things worth fixing

<a id="f-setup-idle-claude"></a>
#### Turn off the skills you do not use

**5 of the 10 Claude Code skills in the list were not used in the last 29 days, 50% of the list's text.** Every skill in the list adds to the context on every turn, used or not. [Claude Code docs](https://code.claude.com/docs/en/skills.md)

_How sure: Measured_

**How to fix it:** Turn off the skills you have not used, and turn off a plugin whose skills you never use. → `/skills`, `/plugin disable`

- Plugins with no skill used in the last 29 days: atlas (3 skills).
- ledger: 1 of 2 skills not used: ledger:audit.
- Other skills not used: gif-maker.

Not counted: 1 skill listed in fewer than 20 sessions.

### Your setup

What loads into every session, checked against each tool's own docs: per project, the latest session in this period; each row shows the project furthest over.

| | | |
|:--|:--|:--|
| Claude Code · Skill list | 10 skills, every description kept | Within: budget about 1% of the context window · [Claude Code docs](https://code.claude.com/docs/en/skills.md) |

### How we checked

- **What we read**: Claude Code and Codex logs on this computer, 2026-01-30 to 2026-03-01. 23 sessions. The in-depth check is for the 22 where you sent a request; the other one is an automated run, a copy of another session, or had no request from you in this period.
- **How sessions were checked**: Each tool's own model read each session against a fixed rubric. The judges are calibrated slightly differently.
- **Where the dollars come from**: API list prices, checked 2026-12-23. A subscription is not billed this way.
- **Privacy**: This page was made on this computer. Nothing was sent anywhere to build it.
- Unused skills: a tool's skills become a card in Other things worth fixing when half or more of the skills in its list went unused. This cut-off is our rule of thumb.

[Full method and known limits](https://github.com/Mango-Juice/agent-leeway/blob/main/docs/validation.md)

[Think a diagnosis here is wrong? Report it on GitHub (only the version is filled in)](https://github.com/Mango-Juice/agent-leeway/issues/new?template=wrong-diagnosis.yml&version=0.1.0-dev)
