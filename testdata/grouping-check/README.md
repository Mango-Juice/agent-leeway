# Grouping set

Six made-up sets of judged problems with planted themes, for the step that groups problems of several sessions by meaning
(English and Korean; small, medium and heavy). Every statement is hand-written; nothing comes from real logs. Each set has
the stored results of its sessions (`<tool>/cache`) and the logs they belong to (`<tool>/logs`). The logs are as short as
they can be: the user's messages that the results quote, and "Done." after each. They have to agree with the results. A
session that reads like a copy of another one, or that went on after its result was stored, is left out of the grouping
with its events (`TestGroupingSetReachesTheGrouping`).

`truth.json` gives each event a label:

| Label | What it is | In a theme? |
|---|---|---|
| `T:<topic>` | One standing request, said in other words in several sessions | All events of the topic together, and nothing else |
| `N:<topic>:a`, `:b` | Two statements about one subject that ask for different things | Never together |
| `D:<topic>` | A one-off request that shares words with a theme | No |
| `M:assert:<n>` | The same kind of agent mistake about unrelated facts | No: the user stated no standing request |

## Run it with a judging model

One paid grouping call per set and tool. Copy the cache first, so that the set stays as it is.

```sh
cp -R testdata/grouping-check/en-small/claude/cache <folder>
LEEWAY_NOW=2026-01-20T00:00:00Z LEEWAY_CODEX_DIR=<empty folder> agent-leeway drift --group-only --tool claude --model claude=<id> \
  --cache <folder> --claude-dir testdata/grouping-check/en-small/claude/logs --agy-dir <empty folder> --since 30d --no-current-instructions
```

For Codex: `--tool codex`, `--codex-dir`, and `LEEWAY_CLAUDE_DIR` for the empty folder. Add `--dry-run` to see the cost first.
The last line of `<folder>/drift/groups.jsonl` has the themes. A planted theme counts as found
when one theme holds exactly its events; a theme of other events, or of mixed ones, is wrong. The bars and the results are
in [docs/validation.md](../../docs/validation.md) §1.10 and §1.11.
