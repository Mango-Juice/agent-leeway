package drift

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/messages"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// The grouping step: after judging, one call per provider groups that provider's judged problems by meaning ("you asked
// for this in 4 sessions"), through the session's own CLI like the judge. The model only names groups and lists member
// ids; the code checks them (CheckThemes), and the report shows the stored user quotes, never text from this call.

// GroupVersion identifies the grouping prompt (GroupSystem). Themes stored by the first prompt (g1), which did not ask
// for the words that state the request, are no longer used (docs/validation.md, "Grouping by meaning").
const GroupVersion = "g2"

// GroupSystem is the grouping instruction.
const GroupSystem = `You group problems that were found in one person's sessions with an AI coding agent.
Each item is one problem a reviewer found: its id, the session it came from, the reviewer's rule and cause codes,
the instruction the agent went against (if any), what the person wrote at that point, and the reviewer's
one-sentence summary.

A group is one request that the person themselves stated, or had to state again, in their own words: the same
instruction, rule or expectation, possibly worded differently. Decide only from the person's words (person_said
and instruction). Do not decide from the summaries or the codes. Do not group items that only share a topic, a
file, a cause or a kind of agent mistake: for example several cases of the agent claiming something without
checking, about different facts, are not a request the person made, unless the person's own words ask for it each
time. Leave every other item ungrouped. An item belongs to at most one group. A group is useful only when its
items come from at least two different sessions.

For each group give:
- label: a short name for what the person's words ask for, at most 8 words, in the language the person mainly
  writes in; never a general principle the person did not state;
- events: the ids of its items, copied exactly from the list;
- stated: for every id in events, the person's words that state the request, copied character for character
  from that item's person_said or instruction (leave the item out if it has no such words);
- rule: one sentence the person could add to their instruction file so they would not have to say it again, in
  the language the person mainly writes in; null when no standing rule fits.

Use only ids from the list. Answer with one JSON object only, using exactly these field names:
{"themes": [{"label": "...", "events": ["e1", "e4"], "stated": {"e1": "...", "e4": "..."}, "rule": "..." or null}]}
If nothing should be grouped, answer {"themes": []}.`

// Limits on what the model may return (longer text is dropped, not cut).
const (
	MaxThemeLabel = 80  // characters
	MaxThemeRule  = 240 // characters
	MaxThemes     = 30
)

// GroupEvent is one judged problem sent to the grouping call.
type GroupEvent struct {
	ID, Session          string // short ids used in the prompt ("e3", "s2")
	Key                  string // the judged record's session
	Idx                  int    // position of the event in the record's events
	Rule, Cause, Summary string
	Instruction          string   // the cited instruction quote, as the judge saw it
	Quotes               []string // the person's quotes (evidence at U# locations), as the judge saw them
}

// isProblem says whether a judged event can become a finding (the report's kinds); undeterminable causes are left out.
func isProblem(e py.Value) bool {
	return slices.Contains([]string{"R6a", "R6b", "R6c", "R3a"}, e.Get("rule").S) ||
		slices.Contains([]string{"missing_or_ambiguous_instruction", "instruction_violation", "agent_error"}, e.Get("cause").S)
}

// GroupInput collects one provider's judged problems from the latest successful record of each session,
// in a stable order (session key, then event order).
func GroupInput(records []py.Value, tool string) []GroupEvent {
	recs := slices.DeleteFunc(Latest(records), func(r py.Value) bool { return r.Get("tool").S != tool })
	slices.SortStableFunc(recs, func(a, b py.Value) int {
		return cmp.Or(cmp.Compare(a.Get("key").S, b.Get("key").S), cmp.Compare(a.Get("tier").S, b.Get("tier").S))
	})
	var out []GroupEvent
	sess := map[string]string{}
	for _, r := range recs {
		key := r.Get("key").S
		for i, e := range eventsOf(r.Get("out")) {
			if !isProblem(e) {
				continue
			}
			if sess[key] == "" {
				sess[key] = "s" + strconv.Itoa(len(sess)+1)
			}
			ge := GroupEvent{ID: "e" + strconv.Itoa(len(out)+1), Session: sess[key], Key: key, Idx: EventIdx(e, i),
				Rule: e.Get("rule").S, Cause: e.Get("cause").S, Summary: e.Get("summary").S}
			if in := e.Get("instruction"); UserLoc(in.Get("loc").S) || strings.HasPrefix(in.Get("loc").S, "I") { // not the agent's words
				ge.Instruction = in.Get("quote").S
			}
			for _, q := range listOf(e.Get("evidence")) {
				if s := q.Get("quote").S; s != "" && UserLoc(q.Get("loc").S) { // the person's words only, not the agent's
					ge.Quotes = append(ge.Quotes, s)
				}
			}
			out = append(out, ge)
		}
	}
	return out
}

// Groupable says whether a call can find anything: at least two problems from at least two sessions.
func Groupable(evs []GroupEvent) bool { return sessionsIn(evs) >= 2 }

func sessionsIn(evs []GroupEvent) int {
	s := map[string]bool{}
	for _, e := range evs {
		s[e.Session] = true
	}
	return len(s)
}

// GroupPrompt is the grouping call's input: the items as one JSON object.
func GroupPrompt(evs []GroupEvent) string {
	var items []py.Value
	for _, e := range evs {
		items = append(items, py.NewObject("id", e.ID, "session", e.Session, "rule", e.Rule, "cause", e.Cause,
			"instruction", orNull(e.Instruction), "person_said", e.Quotes, "summary", e.Summary))
	}
	return py.DumpsOpt(py.NewObject("items", items), py.DumpOpts{Indent: 1})
}

// GroupHash keys the cache: the prompt version and text, the judging tier and the input.
func GroupHash(tier, prompt string) string {
	h := sha256.Sum256([]byte(GroupVersion + "\x00" + GroupSystem + "\x00" + tier + "\x00" + prompt))
	return hex.EncodeToString(h[:])[:16]
}

// Theme is a validated group.
type Theme struct {
	Label  string
	Rule   string
	Events []string // ids
}

// Dropped is a theme the checks removed, with why.
type Dropped struct {
	Label, Reason string
}

// CheckThemes validates the model's answer against the input: ids must exist; an event is in at most one theme
// (later themes lose it), and only with words of the person's own that state the request (StatedIn); a theme must span at
// least two sessions; label and rule have length limits. ok is false when the answer is not a JSON object with a themes
// list.
func CheckThemes(text string, evs []GroupEvent) (themes []Theme, dropped []Dropped, ok bool) {
	v, _ := Parse(text)
	if v.Get("themes").K != py.Arr {
		return nil, nil, false
	}
	byID := eventsByID(evs)
	used := map[string]bool{}
	for i, t := range v.Get("themes").A {
		label := strings.Join(strings.Fields(t.Get("label").S), " ")
		drop := func(reason string) { dropped = append(dropped, Dropped{label, reason}) }
		switch {
		case i >= MaxThemes:
			drop("more than " + strconv.Itoa(MaxThemes) + " themes")
			continue
		case label == "":
			drop("no label")
			continue
		case utf8.RuneCountInString(label) > MaxThemeLabel:
			drop("label longer than " + strconv.Itoa(MaxThemeLabel) + " characters")
			continue
		}
		keep, unstated, problem := themeMembers(t, byID, used)
		if problem != "" {
			drop(problem)
			continue
		}
		if unstated > 0 {
			drop(strconv.Itoa(unstated) + " member(s) removed: their stated words are not in their own quotes")
		}
		rule := strings.Join(strings.Fields(t.Get("rule").S), " ")
		if utf8.RuneCountInString(rule) > MaxThemeRule {
			drop("rule longer than " + strconv.Itoa(MaxThemeRule) + " characters (theme kept without it)")
			rule = ""
		}
		for _, id := range keep {
			used[id] = true
		}
		themes = append(themes, Theme{Label: label, Rule: rule, Events: keep})
	}
	return themes, dropped, true
}

// themeMembers are the ids of a theme's events that stay in it: known, in no earlier theme (used) and with the
// person's own words. unstated counts those without such words; problem says why the theme cannot stand at all. An unknown
// id is such a problem. An empty one only ends the list: the ids before it count, those after it are not read, so one stray
// "" does not throw away a grouping that was paid for.
func themeMembers(t py.Value, byID map[string]GroupEvent, used map[string]bool) (keep []string, unstated int, problem string) {
	var seen []string
	var members []GroupEvent
	dup := false
	for _, x := range listOf(t.Get("events")) {
		id := strings.TrimSpace(x.S)
		e, known := byID[id]
		if x.K == py.Str && x.S == "" {
			break
		}
		if !known {
			return nil, 0, "unknown event id " + py.Head(py.PyStr(x), 20)
		}
		dup = dup || used[id]
		if used[id] || slices.Contains(seen, id) {
			continue
		}
		seen = append(seen, id)
		if !StatedIn(t.Get("stated").Get(id).S, e) {
			unstated++
			continue
		}
		keep, members = append(keep, id), append(members, e)
	}
	switch {
	case sessionsIn(members) >= 2:
		return keep, unstated, ""
	case unstated > 0:
		return nil, 0, "not stated in the person's own words in two sessions (" + strconv.Itoa(unstated) + " member(s) without matching words)"
	case dup:
		return nil, 0, "its events are already in an earlier theme"
	}
	return nil, 0, "fewer than two sessions"
}

func eventsByID(evs []GroupEvent) map[string]GroupEvent {
	byID := map[string]GroupEvent{}
	for _, e := range evs {
		byID[e.ID] = e
	}
	return byID
}

// GroupEstimateUSD is the estimated cost, at the prices of now, of one grouping call for n judged sessions: about 450
// tokens of input per session (a few problems, each with quotes and a summary) plus the instruction, and up to 1,500
// tokens out. ok is false for a model without a price.
func GroupEstimateUSD(tier string, nSessions int, now time.Time) (usd float64, ok bool) {
	tokIn := float64(py.Len(GroupSystem))/CharsPerTokenEst + 450*float64(nSessions)
	u := EstimateUsage(tier, tokIn)
	u.Output = 1500
	return config.JudgeUSD(tier, u, now)
}

// GroupOutcome is what the grouping step did per provider.
type GroupOutcome struct {
	Lines   []string // one line per provider, for the run log
	Spent   float64
	Stop    string // a limit or configuration problem: the run should say so
	Unsaved bool   // a grouping result could not be written (said in Lines): the run ends with exit code 1
}

// GroupAll runs the grouping step for each provider with judged problems in records. spent is what the run has
// already cost (for the budget check). A provider whose input is unchanged since its last stored grouping is not
// called again.
func GroupAll(ctx context.Context, cache string, records []py.Value, tiers map[string]string, o Options, spent float64) GroupOutcome {
	o.setDefaults()
	g := &grouping{Options: o, cache: cache, stored: LoadGroups(cache), before: spent}
	for _, tool := range config.GroupedTools() {
		if tier, ok := tiers[tool]; ok && g.Stop == "" {
			g.group(ctx, tool, tier, GroupInput(records, tool))
		}
	}
	return g.GroupOutcome
}

// grouping is the state of one GroupAll run.
type grouping struct {
	Options
	GroupOutcome
	cache  string
	stored []py.Value
	before float64 // what the run cost before the grouping
}

func (g *grouping) say(tool, key string, kv ...any) {
	g.Lines = append(g.Lines, py.Fill(messages.Drift[key], append(kv, "tool", messages.Tool[tool])...))
}

// group makes one provider's grouping call when there is something new to group and the budget allows it.
func (g *grouping) group(ctx context.Context, tool, tier string, evs []GroupEvent) {
	if !Groupable(evs) {
		g.say(tool, "group_nothing")
		return
	}
	prompt := GroupPrompt(evs)
	hash := GroupHash(tier, prompt)
	if slices.ContainsFunc(g.stored, func(r py.Value) bool { return r.Get("input_hash").S == hash && !r.Get("error").Truthy() }) {
		g.say(tool, "group_unchanged")
		return
	}
	est, _ := GroupEstimateUSD(tier, sessionsIn(evs), stampTime(g.Now()))
	if g.Budget > 0 && g.before+g.Spent+est > g.Budget {
		g.say(tool, "group_budget", "b", g.Budget)
		return
	}
	a, err := Call(ctx, tier, GroupSystem, prompt, g.Timeout)
	if endsCheck(err) {
		g.notMade(tool, tier, err)
		return
	}
	ts := g.Now()
	rec := py.NewObject("tool", tool, "tier", tier, "group_version", GroupVersion, correctedField, inputRules, "input_hash", hash, "n_events", len(evs))
	if usd, ok := addThemes(rec, a.Text, evs, tier, a.Usage, stampTime(ts), failureText(err, g.Timeout)).Num(); ok {
		g.Spent += usd
	} else {
		g.Spent += est // a failed call may still have been billed
	}
	py.SetAll(rec, "seconds", py.Round(a.Seconds, 1), "judge_cli", g.cliVersion(tool), "ts", ts)
	g.save(tool, rec)
}

// notMade says why a call that ends the check gave no grouping. All but a refused model stop the other providers too.
func (g *grouping) notMade(tool, tier string, err error) {
	var lim *ErrLimit
	var model *ErrModel
	var cfg *ErrConfig
	switch {
	case errors.Is(err, context.Canceled):
		g.Stop = "cancelled"
	case errors.As(err, &lim):
		g.Stop = "usage limit: " + py.Head(lim.Msg, 120)
		g.say(tool, "group_limit")
	case errors.As(err, &model): // skip grouping for this tool (no switch of models); judged results stay
		g.say(tool, "group_refused", "model", ModelName(tier))
	case errors.As(err, &cfg):
		g.Stop = py.Head(cfg.Msg, 300)
		g.say(tool, "group_not_run", "msg", g.Stop)
	}
}

// save stores a grouping record and says what came of the call.
func (g *grouping) save(tool string, rec py.Value) {
	themes, dropped := len(listOf(rec.Get("themes"))), len(listOf(rec.Get("dropped")))
	err := appendJSONL(GroupsPath(g.cache), rec)
	switch {
	case err != nil: // paid for but not on disk: the run does not end as a success
		g.Unsaved = true
		g.say(tool, "group_unsaved", "msg", err.Error())
	case rec.Get("error").Truthy():
		g.say(tool, "group_failed", "msg", py.Head(rec.Get("error").S, 80))
	case dropped > 0:
		g.say(tool, "group_done_dropped", "n", themes, "d", dropped)
	default:
		g.say(tool, "group_done", "n", themes)
	}
}

// addThemes stores what a grouping call answered: the themes that pass CheckThemes, the dropped ones, its error
// (errText, or an answer that cannot be read), its usage and its list price at the time of the call (at), which it
// returns (null when not known).
func addThemes(rec py.Value, text string, evs []GroupEvent, tier string, u config.Usage, at time.Time, errText string) (usd py.Value) {
	var themes, dropped []py.Value
	if errText == "" {
		if x, ok := config.JudgeUSD(tier, u, at); ok {
			usd = py.ValueOf(x)
		}
		ts, ds, ok := CheckThemes(text, evs)
		if !ok {
			errText = "PARSE_ERROR"
		}
		for _, t := range ts {
			themes = append(themes, ThemeValue(rec.Get("tool").S, t, eventsByID(evs)))
		}
		for _, d := range ds {
			dropped = append(dropped, py.NewObject("label", d.Label, "reason", d.Reason))
		}
	}
	py.SetAll(rec, "themes", themes, "dropped", dropped, "error", orNull(errText), "usage", usageValue(u), "usd", usd)
	return usd
}

// StatedIn says whether words the model returned as stating the request occur in the event's person-side text
// (the cited instruction or the person's quotes), whatever the whitespace, the case and the surrounding quote marks. At
// least 4 characters are required.
func StatedIn(words string, e GroupEvent) bool {
	w := strings.ToLower(NormStr(words))
	return utf8.RuneCountInString(w) >= 4 && slices.ContainsFunc(append([]string{e.Instruction}, e.Quotes...), func(src string) bool {
		return strings.Contains(strings.ToLower(NormStr(src)), w)
	})
}
