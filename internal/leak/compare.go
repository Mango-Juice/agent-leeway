package leak

import (
	"slices"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/logs"
	"github.com/Mango-Juice/agent-leeway/internal/messages"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// Compare is the `compare` text for two `leak --json` documents (per-cause leak per $100 of spend).
func Compare(A, B py.Value) string {
	T := messages.Compare
	var p page
	p.add(T["head"])
	p.line(T["windows"], "a", py.Head(A.Get("window_start").S, 10), "b", py.Head(B.Get("window_start").S, 10),
		"ta", A.Get("total_usd"), "tb", B.Get("total_usd"))
	p.compareLengths(A, B)
	inA, inB := rowsBy(A, "causes", "cause"), rowsBy(B, "causes", "cause")
	for _, k := range CauseKeys {
		a, b := inA[k], inB[k]
		if a.IsNull() || b.IsNull() {
			continue
		}
		x, y := per100(a, A), per100(b, B)
		p.line(T["line"], "x", x, "y", y, "d", y-x, "na", a.Get("count"), "nb", b.Get("count"), "label", messages.Causes[k][0])
	}
	if causeSet(A) != causeSet(B) { // another set of causes: the totals and habits are not like for like
		p.add(T["warn_causes"], T["caveat"])
		return p.String()
	}
	x, y := 100*leakShare(A), 100*leakShare(B)
	p.line(T["total"], "x", x, "y", y, "d", y-x)
	if A.Has("habits") && B.Has("habits") {
		p.add(T["habits"])
		p.compareHabits(A, B, "")
	}
	if A.Has("by_origin") && B.Has("by_origin") {
		for _, origin := range []string{"human", "auto"} {
			X, Y := A.Get("by_origin").Get(origin), B.Get("by_origin").Get(origin)
			x, y := 100*leakShare(X), 100*leakShare(Y)
			p.line(T["origin"], "name", messages.Leak["origin_"+origin], "a", X.Get("total_usd"), "b", Y.Get("total_usd"), "x", x, "y", y, "d", y-x)
			if origin == "human" {
				p.compareHabits(X, Y, "  ")
			} else {
				p.compareAutomation(X, Y)
			}
		}
	}
	p.add(T["caveat"])
	return p.String()
}

// compareLengths tells the windows' lengths, and warns when they differ or overlap (a busier or shared stretch skews
// the rates).
func (p *page) compareLengths(A, B py.Value) {
	T := messages.Compare
	span := func(X py.Value) (int64, int64) {
		return logs.ParseTime(X.Get("window_start").S), logs.ParseTime(X.Get("window_end").S)
	}
	as, ae := span(A)
	bs, be := span(B)
	if slices.Contains([]int64{as, ae, bs, be}, logs.NaT) {
		return
	}
	const day = float64(24 * time.Hour)
	la, lb := float64(ae-as)/day, float64(be-bs)/day
	p.line(T["lengths"], "a", la, "b", lb)
	if la > 0 && (lb/la > 1.05 || lb/la < 0.95) {
		p.add(T["warn_lengths"])
	}
	if as < be && ae-bs > int64(2*time.Minute) {
		p.add(T["warn_overlap"])
	}
}

func (p *page) compareHabits(X, Y py.Value, indent string) {
	inY := rowsBy(Y, "habits", "habit")
	for _, h := range X.Get("habits").A {
		key := h.Get("habit").S
		label := h.Get("label").S
		if l, ok := messages.Habits[key]; ok {
			label = l[0]
		}
		x, y := num(h.Get("per100")), num(inY[key].Get("per100"))
		p.line(indent+messages.Compare["habit_line"], "x", x, "y", y, "d", y-x, "label", label)
	}
}

func (p *page) compareAutomation(X, Y py.Value) {
	inY := rowsBy(Y, "causes", "cause")
	for _, c := range X.Get("causes").A {
		key := c.Get("cause").S
		x, y := c.Get("usd"), py.Value{K: py.Int}
		if o := inY[key]; o.Has("usd") {
			y = o.Get("usd")
		}
		if !x.Truthy() && !y.Truthy() {
			continue
		}
		label := c.Get("label").S
		if l, ok := messages.Causes[key]; ok {
			label = l[0]
		}
		p.line(messages.Compare["auto_line"], "a", x, "b", y, "label", label)
	}
}

// rowsBy is a table of a document by the text in one of its columns.
func rowsBy(doc py.Value, table, column string) map[string]py.Value {
	rows := map[string]py.Value{}
	for _, x := range doc.Get(table).A {
		rows[x.Get(column).S] = x
	}
	return rows
}

func num(v py.Value) float64 { f, _ := v.Num(); return f }

// per100 is a cause's leak per $100 of the document's spend.
func per100(cause, doc py.Value) float64 {
	if t := num(doc.Get("total_usd")); t != 0 {
		return 100 * num(cause.Get("usd")) / t
	}
	return 0
}

// leakShare is the leak's share of the document's spend.
func leakShare(doc py.Value) float64 {
	if t := num(doc.Get("total_usd")); t != 0 {
		return num(doc.Get("leak_usd")) / t
	}
	return 0
}

// causeSet is the set of causes a `leak --json` file counted (files without the field: 1, up to 0.1.7).
func causeSet(X py.Value) int64 {
	if v := X.Get("cause_set"); v.K == py.Int {
		return v.I
	}
	return 1
}
