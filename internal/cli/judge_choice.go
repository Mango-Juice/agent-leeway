package cli

import (
	"cmp"
	"flag"
	"maps"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/drift"
	"github.com/Mango-Juice/agent-leeway/internal/messages"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

func parseModels(s string) map[string]string {
	out := map[string]string{}
	for _, part := range strings.Split(s, ",") {
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if k == "agy" && slices.Contains(config.ToolNames(), v) {
			// Antigravity CLI sessions judged by another provider's expected model (or agy's default)
		} else if !strings.Contains(v, ":") {
			v = k + ":" + v
		}
		out[k] = v
	}
	return out
}

// judgeProvider is the CLI that runs a judge tier ("claude:opus" -> claude; a bare "claude" for agy sessions).
func judgeProvider(tier string) string {
	p, _, _ := strings.Cut(tier, ":")
	return p
}

// agyJudgeState says whether a judge is chosen for Antigravity CLI sessions.
type agyJudgeState int

const (
	agyJudgeChosen  agyJudgeState = iota // a judge tier is chosen
	agyJudgeOff                          // none chosen: judging them is off by default
	agyJudgeNoModel                      // "agy=" (or agy:default) names no model: agy's default would be used unnamed, so it is not
)

// agyJudge is the one answer to whether and how Antigravity CLI sessions are judged (--model agy=..., then
// settings.json "judge"), for drift and for report --json alike: the tier, or "" with why there is none.
func agyJudge(ov map[string]string) (string, agyJudgeState) {
	if ov["agy"] == "" && config.UserSettings().Judge["agy"] == "" {
		return "", agyJudgeOff
	}
	if tier := drift.JudgeTier("agy", ov); tier != "agy:" && tier != "agy:default" {
		return tier, agyJudgeChosen
	}
	return "", agyJudgeNoModel
}

// agyJudgeChoice is the judge chosen for Antigravity CLI sessions: "agy", "claude" or "codex", or "off" when none
// is (judging them is off by default; "agy=" with no model counts as none).
func agyJudgeChoice(o *driftOpts) string {
	tier, st := agyJudge(parseModels(o.model))
	if st != agyJudgeChosen {
		return "off"
	}
	return judgeProvider(tier)
}

// chooseTiers picks the judging tier of each tool (the expected model comes later, from the CLI's version).
func (r *driftRun) chooseTiers() (int, bool) {
	ov := parseModels(r.o.model)
	r.tiers, r.userSet = map[string]string{}, map[string]bool{}
	for _, t := range r.tools {
		tier := drift.JudgeTier(t, ov)
		if t == "agy" {
			if tier, r.agyState = agyJudge(ov); r.agyState != agyJudgeChosen {
				continue // said below when there are any
			}
		}
		r.tiers[t], r.userSet[t] = tier, ov[t] != "" || config.UserSettings().Judge[t] != ""
		if p := judgeProvider(tier); !drift.Available(p) {
			r.say("no_cli", "tool", p)
		}
	}
	return 0, false
}

// agyRefusal finds out whether agy judging is refused, when agy itself judges: after a judge run that ran a tool or ran
// in another permission mode (drift.AgyBlocked).
func (r *driftRun) agyRefusal() (int, bool) {
	if judgeProvider(r.tiers["agy"]) != "agy" || drift.JudgeCmd() != "" {
		return 0, false
	}
	drift.AgyCache = r.cache
	v, _ := drift.Preflight("agy") // "" when agy cannot run: a refusal of any version is said
	// a real run records the closing of judge runs a killed Leeway left (a dry run only reads); the answer below is
	// the same either way
	if !r.o.dryRun {
		if err := drift.CloseCutAgyRuns(time.Now()); err != nil {
			say(r.errw, messages.Drift["agy_cut_unrecorded"]+" "+err.Error())
			return 1, true
		}
	}
	if r.agyBlocked = drift.AgyBlocked(v); r.agyBlocked == "" {
		r.agyBlocked = drift.AgyStillGoing(time.Now())
	}
	return 0, false
}

// agyUnlock is --agy-unlock: it records that agy judging is allowed again, and judges nothing.
func (r *driftRun) agyUnlock() int {
	if r.o.dryRun {
		r.say("agy_unlock_dry")
		return 2
	}
	drift.AgyCache = r.cache
	res, err := drift.AgyUnlock()
	if err != nil {
		r.say("agy_log_unreadable", "msg", err.Error())
		return 1
	}
	if len(res.Released) == 0 {
		r.say("agy_unlock_none")
		return 0
	}
	r.say("agy_unlock_list", "n", len(res.Released))
	// the judge log has them in the order the judge runs ended, which runs at once do not keep
	slices.SortFunc(res.Released, func(a, b drift.AgyRefusal) int {
		return cmp.Or(cmp.Compare(a.At, b.At), cmp.Compare(a.ID, b.ID))
	})
	for _, f := range res.Released {
		r.say("agy_unlock_item", "id", f.ID, "at", f.At, "kind", messages.Drift["agy_refusal_"+f.Kind], "v", f.Version)
	}
	if len(res.Failed) == 0 {
		r.say("agy_unlocked")
		return 0
	}
	for _, p := range slices.Sorted(maps.Keys(res.Failed)) {
		r.say("agy_unlock_unwritten", "path", p, "msg", res.Failed[p].Error())
	}
	if len(res.Written) > 0 {
		k := "agy_unlock_partial"
		if res.DefaultWritten {
			k = "agy_unlock_in_default"
		}
		r.say(k, "paths", strings.Join(res.Written, ", "))
	}
	return 1
}

// preflightJudges checks each judge CLI in use and settles the tiers on the model expected for its version.
func (r *driftRun) preflightJudges() (int, bool) {
	if cmd := drift.JudgeCmd(); cmd != "" {
		r.say("judge_cmd_set", "cmd", cmd)
	}
	r.versions = map[string]string{}
	for _, t := range config.ToolNames() { // each judge CLI in use (a provider, not a session's tool)
		if !slices.ContainsFunc(r.sel, func(s drift.Selected) bool { return judgeProvider(r.tiers[s.Tool]) == t }) {
			continue
		}
		v, err := drift.Preflight(t)
		if err != nil {
			r.say("preflight_failed", "msg", err.Error())
			return 1, true
		}
		r.versions[t] = v
		r.sayUntested(t, v)
		if t != "agy" && !r.settleTiers(t, v) {
			return 1, true
		}
	}
	if r.tiers["agy"] == "agy" {
		r.tiers["agy"] = config.JudgeDefault["agy"] // agy itself, with the model validated for its sessions
	}
	return r.checkTiers()
}

// sayUntested says when a judge CLI's version is not one Leeway was tested with.
func (r *driftRun) sayUntested(cli, v string) {
	if drift.OlderThanTested(cli, v) {
		key := "cli_older"
		if cli == "codex" {
			// below 0.171.0 the CLI has no catalog entry for GPT-6.2 Astra: it still asks for that model, with
			// default settings ("Model metadata ... not found", seen with 0.169.0); the validated model is kept
			key = "cli_older_codex"
		}
		r.say(key, "tool", strings.TrimSuffix(messages.Tool[cli], " CLI"), "v", drift.BareVersion(v), "tested", drift.BareVersion(drift.TestedCLIs[cli]))
	}
	if cli == "agy" && drift.JudgeCmd() == "" && drift.BareVersion(v) != drift.AgyTested {
		r.say("agy_untested", "v", drift.BareVersion(v), "tested", drift.AgyTested)
	}
}

// settleTiers puts the model expected for a provider's CLI version where no model was chosen: for the provider's own
// sessions, and for the Antigravity CLI sessions it judges ("agy=claude"). False when the provider has no model left.
func (r *driftRun) settleTiers(provider, version string) bool {
	realCLI := drift.JudgeCmd() == ""
	_, judged := r.tiers[provider]
	own := judged && !r.userSet[provider] && realCLI
	forAgy := r.tiers["agy"] == provider
	var cands []drift.Candidate
	if own || forAgy && realCLI {
		cands = expectedCandidates(provider, version, r.cache)
	}
	if own {
		if len(cands) == 0 {
			r.say("no_model_left", "tool", messages.Tool[provider])
			return false
		}
		r.tiers[provider] = cands[0].Tier
	}
	if forAgy {
		r.tiers["agy"] = drift.ResolveTier(config.JudgeDefault[provider])
		if len(cands) > 0 {
			r.tiers["agy"] = cands[0].Tier
		}
	}
	return true
}

// checkTiers checks the final tiers: an exit code 2 when one cannot judge, after its reason.
func (r *driftRun) checkTiers() (int, bool) {
	for _, t := range r.tools {
		tier, ok := r.tiers[t]
		if !ok {
			continue
		}
		p, m, _ := strings.Cut(tier, ":")
		switch {
		case t == "agy" && p == "agy" && !config.AgyEffortNamed(m):
			r.say("agy_no_effort", "model", m)
			return 2, true
		case p != t && !(t == "agy" && (p == "claude" || p == "codex")):
			r.say("wrong_provider", "tool", t, "tier", tier)
			return 2, true
		case strings.Contains(strings.ToLower(tier), "fable"):
			r.say("fable_refused")
			return 2, true
		case drift.LowerTier(tier):
			r.say("lower_tier", "tier", tier, "msg", messages.LowerTierWarning)
		}
	}
	return 0, false
}

// expectedCandidates are the judging models to try for a tool, best first (judges.json order), from what can
// be known without a model call: the Codex catalog (`codex debug models`, not read for a CLI older than the
// tested one, whose bundled list lacks newer models) and the models this CLI version refused before.
func expectedCandidates(tool, version, cache string) []drift.Candidate {
	var cat []string
	def := ""
	if tool == "codex" {
		cat, def = drift.CodexCatalog()
		if drift.OlderThanTested(tool, version) { // only its default is used
			cat = nil
		}
	}
	return drift.Candidates(tool, cat, def, drift.Unavailable(cache, tool, version))
}

// modelLabel is the readable name of the model expected to judge ("GPT-6.2 Astra", "the Codex default model").
func modelLabel(tier string) string {
	if tool, ok := strings.CutSuffix(tier, ":default"); ok {
		return py.Fill(messages.Drift["model_cli_default"], "tool", messages.Tool[tool])
	}
	return drift.ModelName(tier)
}

// givenFlags lists the flags set on a command line, without those only report has.
func givenFlags(fs *flag.FlagSet) [][2]string {
	var out [][2]string
	fs.Visit(func(f *flag.Flag) {
		v := f.Value.String()
		if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && bf.IsBoolFlag() {
			if v != "true" {
				return
			}
			v = ""
		}
		if !slices.Contains([]string{"run-drift", "out", "quote-chars", "json"}, f.Name) {
			out = append(out, [2]string{f.Name, v})
		}
	})
	return out
}

// nextModel is --model with c in place of the refused judge: for the provider's own sessions unless another model was
// chosen for them, and for Antigravity CLI sessions when their judge was chosen as that same model ("agy=claude:opus";
// a bare "agy=claude" takes the next model by itself).
func nextModel(cur, refused string, c drift.Candidate) string {
	t, ov, next := judgeProvider(refused), parseModels(cur), cur
	chosen := ov[t] != "" || config.UserSettings().Judge[t] != ""
	if !chosen || drift.JudgeTier(t, ov) == refused {
		next = joinModels(next, t+"="+c.Arg())
	}
	if tier, _ := agyJudge(ov); tier == refused {
		next = joinModels(next, "agy="+t+":"+c.Arg())
	}
	return next
}

// joinModels adds or replaces one tool=model entry of --model.
func joinModels(cur, add string) string {
	t, _, _ := strings.Cut(add, "=")
	keep := slices.DeleteFunc(strings.Split(cur, ","), func(p string) bool {
		k, _, _ := strings.Cut(p, "=")
		return p == "" || k == t
	})
	return strings.Join(append(keep, add), ",")
}

// followUp is the dry run to repeat with another model: every option the user gave, --model merged, without
// --yes (the user agrees after seeing it) and the options in without.
func followUp(o *driftOpts, model string, without ...string) string {
	a := []string{"agent-leeway", "drift", "--dry-run"}
	for _, f := range o.setFlags {
		if slices.Contains([]string{"yes", "dry-run", "model"}, f[0]) || slices.Contains(without, f[0]) {
			continue
		}
		a = append(a, "--"+f[0])
		if f[1] != "" {
			a = append(a, argQuote(f[1], runtime.GOOS))
		}
	}
	if model != "" {
		a = append(a, "--model", argQuote(model, runtime.GOOS))
	}
	return strings.Join(a, " ")
}

// recheckCmd is the dry run that judges again the sessions a run or report with these options covers.
func recheckCmd(o *driftOpts) string {
	return followUp(o, o.model, "recheck", "group-only", "agy-unlock") + " --recheck"
}

// shellSafe are the arguments a POSIX shell passes on as they are; psSafe the same for PowerShell (Windows), which
// also splits an argument at a comma.
var shellSafe, psSafe = regexp.MustCompile(`^[A-Za-z0-9_./=:,-]+$`), regexp.MustCompile(`^[A-Za-z0-9_./=:-]+$`)

// argQuote quotes an argument of a command to copy into a shell: as it is when it holds only safe characters, else in
// single quotes, so nothing in it ($(...), backquotes, ;, |, *) is run or expanded. A single quote inside is closed,
// escaped and reopened in POSIX shells, and doubled in PowerShell, which also reads the curly single quotes
// (U+2018 to U+201B) as single quotes: each of them is doubled too.
func argQuote(v, goos string) string {
	safe, quotes := shellSafe, strings.NewReplacer("'", `'\''`)
	if goos == "windows" {
		safe, quotes = psSafe, strings.NewReplacer("'", "''", "\u2018", "\u2018\u2018", "\u2019", "\u2019\u2019",
			"\u201A", "\u201A\u201A", "\u201B", "\u201B\u201B")
	}
	if safe.MatchString(v) {
		return v
	}
	return "'" + quotes.Replace(v) + "'"
}
