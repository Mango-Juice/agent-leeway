# Your AI coding agents, overall: Too early

2026-01-30 – 2026-03-01

| | Rating (good · fair · poor) | Details |
|:--|:--|:--|
| Did what you asked | not checked yet | No in-depth result yet for 22 Codex sessions in this period. To run it: `agent-leeway drift --since 30d` (it shows what it would send and asks first) |
| Money lost to habits | too little to judge yet | $0.00 of $0.97 (0%) · API list prices, not a subscription bill · Cost is rated from $5 of spend and 10 sessions; this period has 22 sessions. |

---

## Why sessions went off, and where the money went

### Why sessions went off

No in-depth result yet for 22 Codex sessions in this period. The in-depth check reads each session and finds where the agent did something other than what you asked, and why. To run it: `agent-leeway drift --since 30d` (it shows what it would send and asks first)


## Look things up

The rest of the report, in full.

### Other things worth fixing

<a id="f-setup-idle-codex"></a>
#### Turn off the skills you do not use

**3 of the 6 Codex skills in the list were not used in the last 29 days, 28% of the list's text.** Every session starts with each listed skill's name and description, used or not. [Codex docs](https://learn.chatgpt.com/docs/build-skills)

_How sure: Measured_

**How to fix it:** Turn off the skills you have not used, in Codex's config file. → `[[skills.config]]`, `enabled = false`

- Plugins with no skill used in the last 29 days: atlas (2 skills).
- Other skills not used: deploy.

Not counted: 1 session whose list was hidden or cut short.

### How we checked

- **What we read**: Claude Code and Codex logs on this computer, 2026-01-30 to 2026-03-01. 22 sessions.
- **How sessions were checked**: Each tool's own model read each session against a fixed rubric. The judges are calibrated slightly differently.
- **Where the dollars come from**: API list prices, checked 2026-12-23. A subscription is not billed this way.
- **Privacy**: This page was made on this computer. Nothing was sent anywhere to build it.
- Unused skills: a tool's skills become a card in Other things worth fixing when half or more of the skills in its list went unused. This cut-off is our rule of thumb.
- A Codex skill counts as used when it was picked, or when a tool call names its folder.

[Full method and known limits](https://github.com/Mango-Juice/agent-leeway/blob/main/docs/validation.md)

[Think a diagnosis here is wrong? Report it on GitHub (only the version is filled in)](https://github.com/Mango-Juice/agent-leeway/issues/new?template=wrong-diagnosis.yml&version=0.1.0-dev)
