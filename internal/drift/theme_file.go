package drift

import (
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// InFileField marks a stored theme of which a problem cites a rule of an instruction file (MarkFileRules).
const InFileField = "in_file"

// MarkFileRules sets InFileField on the themes a member of which cites a rule of an instruction file. records are all
// stored results: a report leaves out the members outside its period, and its theme must still not offer to write down a
// rule the file has.
func MarkFileRules(groups, records []py.Value) []py.Value {
	cites := map[string]bool{}
	for _, r := range Latest(records) {
		for i, e := range listOf(r.Get("out").Get("events")) {
			if strings.HasPrefix(e.Get("instruction").Get("loc").S, "I") {
				cites[r.Get("key").S+"#"+itoa(EventIdx(e, i))] = true
			}
		}
	}
	out := make([]py.Value, 0, len(groups))
	now := CurrentGroups(groups, records) // a member of a session judged again since names another problem now
	for k, g := range groups {
		var themes []py.Value
		current := listOf(now[k].Get("themes"))
		for i, t := range listOf(g.Get("themes")) {
			for _, id := range listOf(current[i].Get("events")) {
				if cites[id.S] {
					t = withField(t, InFileField, py.Value{K: py.Bool, B: true})
					break
				}
			}
			themes = append(themes, t)
		}
		out = append(out, withField(g, "themes", arrOf(themes)))
	}
	return out
}
