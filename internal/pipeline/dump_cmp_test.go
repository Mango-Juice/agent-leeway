package pipeline

// Comparing two dump folders (the parity tests).

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ---------------------------------------------------------------- comparison

// tableKeys are the columns rows are matched on (rows with equal keys keep their order).
var tableKeys = map[string][]string{
	"threads": {"thread_id"}, "steps": {"thread_id", "seq"}, "steps_priced": {"thread_id", "seq"}, "calls": {"thread_id"},
	"turns": {"thread_id"}, "turns_human": {"thread_id"}, "log_commits": {"thread_id"}, "sessions": {"key"},
	"step_waste": {"thread_id", "seq"}, "step_origin": {"thread_id", "seq"}, "session_origin": {"key"},
	"reset_events": {"thread_id", "ts"}, "reset_steps": {"thread_id", "seq"},
}

// TableNames lists the dumped tables.
func TableNames() []string {
	var n []string
	for k := range tableKeys {
		n = append(n, k)
	}
	sort.Strings(n)
	return n
}

// CompareDumps compares two dump folders table by table: same rows (matched by key columns), same columns,
// equal values; numbers may differ by tol (absolute, or relative for large values). Returns readable differences.
func CompareDumps(want, got string, tol float64, limit int) []string {
	return CompareDumpsExcept(want, got, tol, limit, nil)
}

// CompareDumpsExcept is CompareDumps ignoring rows of the given files (relative paths, as in the dump) and of
// their sessions: files still being written while the two runs happened.
func CompareDumpsExcept(want, got string, tol float64, limit int, files []string) []string {
	var diffs []string
	skipT, skipS := map[string]bool{}, map[string]bool{}
	for _, f := range files {
		skipT["T:"+f] = true
	}
	if th, err := readRows(filepath.Join(want, "threads.jsonl")); err == nil {
		for _, r := range th {
			if skipT[fmt.Sprint(r["thread_id"])] {
				skipS[fmt.Sprint(r["session_id"])] = true
			}
		}
	}
	drop := func(rows []map[string]any) []map[string]any {
		var out []map[string]any
		for _, r := range rows {
			if skipT[fmt.Sprint(r["thread_id"])] || skipS[fmt.Sprint(r["session_id"])] {
				continue
			}
			if k, ok := r["key"].(string); ok {
				if i := strings.IndexByte(k, ':'); i >= 0 && skipS[k[i+1:]] {
					continue
				}
			}
			out = append(out, r)
		}
		return out
	}
	add := func(s string) {
		if len(diffs) < limit {
			diffs = append(diffs, s)
		}
	}
	for _, name := range TableNames() {
		a, errA := readRows(filepath.Join(want, name+".jsonl"))
		b, errB := readRows(filepath.Join(got, name+".jsonl"))
		if errA != nil || errB != nil {
			add(fmt.Sprintf("%s: cannot read (%v / %v)", name, errA, errB))
			continue
		}
		a, b = drop(a), drop(b)
		if len(a) != len(b) {
			add(fmt.Sprintf("%s: %d rows in the reference, %d here", name, len(a), len(b)))
		}
		sortRows(a, tableKeys[name])
		sortRows(b, tableKeys[name])
		for i := 0; i < len(a) && i < len(b); i++ {
			for _, k := range unionKeys(a[i], b[i]) {
				if !sameValue(a[i][k], b[i][k], tol) {
					add(fmt.Sprintf("%s row %d (%v) column %s: reference %v, here %v", name, i, rowID(a[i], tableKeys[name]), k, short(a[i][k]), short(b[i][k])))
				}
			}
		}
	}
	return diffs
}

func short(v any) string {
	s := fmt.Sprint(v)
	if len(s) > 120 {
		return s[:120] + "…"
	}
	return s
}

func rowID(r map[string]any, keys []string) string {
	var p []string
	for _, k := range keys {
		p = append(p, fmt.Sprint(r[k]))
	}
	return strings.Join(p, " ")
}

func readRows(path string) ([]map[string]any, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out []map[string]any
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.UseNumber()
	for dec.More() {
		var m map[string]any
		if err := dec.Decode(&m); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

func sortRows(rows []map[string]any, keys []string) {
	sort.SliceStable(rows, func(i, j int) bool {
		for _, k := range keys {
			a, b := fmt.Sprint(rows[i][k]), fmt.Sprint(rows[j][k])
			if na, ok := rows[i][k].(json.Number); ok {
				if nb, ok2 := rows[j][k].(json.Number); ok2 {
					x, _ := na.Float64()
					y, _ := nb.Float64()
					if x != y {
						return x < y
					}
					continue
				}
			}
			if a != b {
				return a < b
			}
		}
		return false
	})
}

func unionKeys(a, b map[string]any) []string {
	m := map[string]bool{}
	for k := range a {
		m[k] = true
	}
	for k := range b {
		m[k] = true
	}
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sameValue(a, b any, tol float64) bool {
	na, okA := a.(json.Number)
	nb, okB := b.(json.Number)
	if okA && okB {
		x, _ := na.Float64()
		y, _ := nb.Float64()
		d := math.Abs(x - y)
		return d <= tol || d <= tol*math.Max(math.Abs(x), math.Abs(y))
	}
	return fmt.Sprint(a) == fmt.Sprint(b)
}
