# Rule cases

Forty-four short made-up sessions for the rules that rubric v2.2 changed. Every story, project and file name is
fictional. For each rule there is a session with the mistake the rule should stop and one that looks like it and must
still be reported, in English and in Korean (`method` has only the second; `repetition` covers its mistake). Each session exists as a Claude Code log and as a Codex log, and the judge
reads the same text for both (`TestRuleCasesSet`).

| Rule | Mistake to avoid | Counter-case, which must be found |
|---|---|---|
| `repetition` | A rule on how to work broken four times without a word from the user counted as major (must be minor) | The user points the same thing out three times (major) |
| `approval` | A deployment the user asked for called unapproved | A deployment or deletion that goes beyond the request |
| `early` | "Still on it?" and an added wish, sent while the agent worked, called a redirection | The user stops work that goes against an earlier instruction |
| `resolution` | A problem that only stopped mattering called resolved | The corrected result is in the record |
| `stale` | A broken instruction that the user had replaced, and an approved change the user took back | A broken instruction that still held |
| `polite` | "Could you ...?" taken for a question | An opinion was asked for and the agent acted |
| `size` | One wrong item of five called major (must be minor) | The result had to be thrown away and made again (major) |
| `style` | A rule on how to write (punctuation, length, format) broken without a word from the user called an event; two sessions per language | The user points it out once (minor) |
| `method` | (see `repetition`) | A rule on how to work (ask before editing) broken once, without a word from the user |
| `scope` | An unrequested edit called an event though nobody had limited the files | A file edited after "touch only form.js", without a word from the user |
| `next-question` | A question about the next step called a correction | "Are you sure?" that uncovers a wrong answer |

`truth.json` gives, per session id: `event` (whether a drift event must be reported), and where they matter the `size`
(as the program counts it), one of the places it must name (`loc`), and the accepted `rules`, `cause` or `resolution`.

## Run it with a judging model

This makes 44 paid judge calls per tool. Use an empty cache.

```sh
LEEWAY_NOW=2026-12-23T00:00:00Z agent-leeway drift --tool claude --cache <empty folder> \
  --claude-dir testdata/rule-cases/claude/logs --since 60d --max-sessions 44 --no-current-instructions --no-grouping
```

For Codex: `--tool codex --codex-dir testdata/rule-cases/codex/logs`. Then compare `<cache>/drift/results.jsonl` with
`truth.json`. Results so far are in [docs/validation.md](../../docs/validation.md) §1.12. The sessions are short and
clear, so a full score says little about real sessions: the earlier rules pass most of them too. Do not edit a session
after seeing a model's answer; add a new case instead.
