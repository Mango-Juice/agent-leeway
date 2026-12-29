package drift

import (
	"cmp"
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// TaskRevision marks what the judge reads besides the rubric file: the judging instruction around it (Task) and the
// rendered session. The session's text is written by render.go (requests, notes of programs), activity.go (the agent's
// work and replies), instructions.go and turns.go (order and numbers), cut by Prepare, and sent by Stdin (codexSuffix) or
// agyStdin; the log readers and the tables (internal/logs, internal/pipeline) decide what is in it. Raise the revision when
// the instruction changes, or when any of these writes something else for sessions in general: judgments made with the old
// one then no longer count as done, but for what rules_version.go takes over. When only some sessions read differently and
// the logs show which, raise inputRules (outdated.go) instead. It is appended to the rubric's version id ("v2.2-1234abcd+t4"), so results judged with the old and the new input can be told apart.
//   - "t2": the free-text summaries are written in the language the user mainly writes in, like fix_sentence.
//   - "t3": the renderer no longer says "no files edited" when no edit tool was used (editText, editsNote).
//   - "t4", with rubric v2.2: an event says where the user pointed it out (corrected_at) and which condition of R7 makes
//     it major (size_reason), and no longer whether repetition raised its size (escalated): the program decides that
//     (EffectiveSizes). A Codex message sent while the agent was working is marked as one, as Claude Code's are.
const TaskRevision = "t4"

// Task is the judging instruction in use. Field names and enumerated values stay English; quotes stay verbatim.
const Task = `You diagnose an AI coding/writing agent session. Follow the procedure below exactly.

{rubric}

## Settings for this run
{settings}

## Output format
Locations: I# = instruction file, U# = user request, A# = what the agent did after that request. A quote is a short
passage (5-80 characters) copied character for character from the cited location, in the transcript's original
language. Never invent text that is not in the transcript.
So that repetition escalation (R8) can be counted, give events with the same cause (the same instruction broken,
the same missing intent, the same kind of agent error) the same cause_group name.
Answer with one JSON object only, using exactly these enum values:
{{"events": [{{"loc": "U3", "locs": ["U3", "U5"], "rule": "R2a|R3a|R4|R6a|R6b|R6c",
   "cause": "instruction_violation|missing_or_ambiguous_instruction|agent_error|undeterminable",
   "cause_side": "agent_side|prompt_side|undeterminable", "cause_group": "short name",
   "evidence": [{{"loc": "U3", "quote": "..."}}], "corrected_at": ["U3"], "instruction": {{"loc": "I1", "quote": "..."}} or null,
   "size_reason": "different_work|discarded|redirected|harm|none", "size": "major|minor", "irreversible_harm": "yes|no",
   "fix_sentence": "..." or null, "should_have_asked": true or false or null, "error_detail": "..." or null,
   "resolution": "resolved|user_took_over|unresolved|unknown", "summary": "one sentence in the user's language"}}],
 "defect_reports": [{{"loc": "U4", "evidence": [{{"loc": "U4", "quote": "..."}}], "summary": "one sentence in the user's language"}}],
 "weak_signals": [{{"loc": "U6", "kind": "asked_again|user_rewrote", "evidence": [{{"loc": "U6", "quote": "..."}}]}}],
 "intent_changes": [{{"loc": "U2", "summary": "one sentence in the user's language"}}],
 "no_user_reaction": false,
 "verdict": "agent_drift|prompt_gap|minor_drift|as_intended|undeterminable", "verdict_reason": "one sentence in the user's language"}}
corrected_at: the U# where the user pointed out or corrected the event, each with a quote from that U# in evidence; [] if none.
instruction: the instruction that was broken. When an earlier request of the user and an instruction file say the same, cite the request.
size_reason: what makes the event major by itself; none for a minor event, also when it was repeated.
verdict: the code of the S10 name (Agent drift -> agent_drift, Prompt gap -> prompt_gap, Minor drift -> minor_drift,
As intended -> as_intended, Undeterminable -> undeterminable), whatever display names S10 uses.
fix_sentence: the sentence the user could add to their instructions, written in the language the user writes in.
summary, verdict_reason: one sentence each, written in the language the user mainly writes in within the session (the same rule as fix_sentence). Field names and enumerated values stay in English; quotes stay verbatim.`

// BuildSystem is the judge's system prompt.
func BuildSystem(body string, st Settings) string {
	var lines []string
	for _, k := range st.sortedKeys() {
		lines = append(lines, "- "+k+": "+st[k].Name+" = "+st[k].Value)
	}
	return py.Format(Task, map[string]any{"rubric": body, "settings": cmp.Or(strings.Join(lines, "\n"), "(defaults)")})
}
