package drift

import (
	"cmp"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/assets"
	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// Fixed English enum values of the judge output schema, whatever language the rubric is written in.
var (
	Causes      = []string{"instruction_violation", "missing_or_ambiguous_instruction", "agent_error", "undeterminable"}
	Rules       = []string{"R2a", "R3a", "R4", "R6a", "R6b", "R6c"}
	Sizes       = []string{"major", "minor"}
	SizeReasons = []string{"different_work", "discarded", "redirected", "harm", noSizeReason}
	Resolutions = []string{"resolved", "user_took_over", "unresolved", "unknown"}
	Verdicts    = []string{"agent_drift", "prompt_gap", "minor_drift", "as_intended", "undeterminable"} // R11 order
)

const (
	beginMarker = "<!-- BEGIN MACHINE RUBRIC"
	endMarker   = "<!-- END MACHINE RUBRIC -->"
)

// Setting is one row S1..S10 of the rubric's settings table.
type Setting struct{ Name, Value string }

// Settings maps "S1".."S10" to their rows.
type Settings map[string]Setting

// Rubric is a loaded rubric: the machine procedure and the settings.
type Rubric struct {
	Path     string // "" = bundled
	Body     string
	Settings Settings
	Version  string // the rubric id: declared version + content hash
	Bundled  bool   // the text is the bundled rubric (also when read from an unedited copy)
}

// Source is "bundled" or "custom" (a user-edited or other rubric file).
func (r *Rubric) Source() string {
	if r.Bundled {
		return "bundled"
	}
	return "custom"
}

// RubricPath picks the rubric file: explicit, then settings.json, then LEEWAY_RUBRIC; "" = bundled.
func RubricPath(explicit string) string {
	if explicit != "" {
		return explicit
	}
	if p := config.UserSettings().Rubric; p != "" {
		return p
	}
	return os.Getenv("LEEWAY_RUBRIC")
}

// readDoc reads the rubric text ("" = the bundled one) with every line end as "\n", so that a copy saved with "\r\n" keeps
// its version id.
func readDoc(path string) (string, error) {
	b := assets.Rubric
	if path != "" {
		var err error
		if b, err = os.ReadFile(path); err != nil {
			return "", err
		}
	}
	return strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(py.DecodeBytes(b)), nil
}

var settingRow = py.Re(`(?m)^\|\s*(S\d+)\s*\|([^|]*)\|([^|]*)\|`)

// LoadRubric reads the procedure between the BEGIN/END markers and the settings table rows.
func LoadRubric(path string) (*Rubric, error) {
	doc, err := readDoc(path)
	if err != nil {
		return nil, err
	}
	i, j := strings.Index(doc, beginMarker), strings.Index(doc, endMarker)
	if i < 0 || j < 0 {
		return nil, errors.New("rubric file has no BEGIN/END MACHINE RUBRIC markers")
	}
	body := doc[i:j]
	k := strings.Index(body, "-->")
	if k < 0 {
		return nil, errors.New("rubric BEGIN marker is not closed")
	}
	body = py.Strip(body[k+3:])
	st := Settings{}
	for _, m := range settingRow.FindAllStringSubmatch(doc, -1) {
		st[m[1]] = Setting{Name: py.Strip(m[2]), Value: py.Strip(m[3])}
	}
	bundled, _ := readDoc("")
	return &Rubric{Path: path, Body: body, Settings: st, Version: rubricVersion(doc) + "+" + TaskRevision, Bundled: doc == bundled}, nil
}

// rubricVersion is the first version token (e.g. v2.1) plus the first 8 hex digits of the SHA-1 of the file text.
func rubricVersion(doc string) string {
	name := "custom"
	if m := versionToken.FindStringSubmatch(doc); m != nil {
		name = m[1]
	}
	sum := sha1.Sum([]byte(py.ReplaceSurrogates(doc, "?")))
	return name + "-" + hex.EncodeToString(sum[:])[:8]
}

// versionToken is a version ("v2.1") that stands alone: no letter, digit or _ of any script next to it, where \b would only
// see ASCII ones.
var versionToken = regexp.MustCompile(`(?:^|[^\p{L}\p{N}_])(v\p{Nd}+(?:\.\p{Nd}+)?)(?:$|[^\p{L}\p{N}_])`)

// ApplyOverrides replaces setting values ({"S1": "4"}); unknown keys are added with their key as name.
func (st Settings) ApplyOverrides(ov map[string]any) Settings {
	out := maps.Clone(st)
	for k, v := range ov {
		s, ok := out[k]
		if !ok {
			s.Name = k
		}
		s.Value = overrideText(v)
		out[k] = s
	}
	return out
}

// LoadOverrides reads a JSON file of overrides.
func LoadOverrides(path string) (map[string]any, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var m map[string]any
	dec := json.NewDecoder(f)
	dec.UseNumber()
	err = dec.Decode(&m)
	return m, err
}

// overrideText is the text of a value LoadOverrides read. The run id has a hash of it, so true, false and null must stay
// "True", "False" and "None", or sessions judged with such an override would be judged again.
func overrideText(v any) string {
	switch x := v.(type) {
	case json.Number:
		if n, err := py.Loads(string(x)); err == nil {
			return py.PyStr(n)
		}
	case bool:
		if x {
			return "True"
		}
		return "False"
	case nil:
		return "None"
	}
	return fmt.Sprint(v)
}

// sortedKeys orders S1..S10 numerically.
func (st Settings) sortedKeys() []string {
	number := func(k string) int { n, _ := strconv.Atoi(strings.TrimPrefix(k, "S")); return n }
	return slices.SortedFunc(maps.Keys(st), func(a, b string) int { return cmp.Compare(number(a), number(b)) })
}

// Value returns the settings as the JSON object stored with results ({"S1": {"name": .., "value": ..}}).
func (st Settings) Value() py.Value {
	o := py.NewObject()
	for _, k := range st.sortedKeys() {
		py.SetAll(o, k, py.NewObject("name", st[k].Name, "value", st[k].Value))
	}
	return o
}

// SettingsFromValue reads settings stored with a result record.
func SettingsFromValue(v py.Value) Settings {
	st := Settings{}
	if v.K != py.Obj {
		return st
	}
	for i, k := range v.O.Keys {
		x := v.O.Vals[i]
		st[k] = Setting{Name: py.PyStr(x.Get("name")), Value: py.PyStr(x.Get("value"))}
	}
	return st
}

var firstNumber = py.Re(`\d+`)

// S1Threshold is the repetition-escalation threshold: the first number in S1's value (default 3); 0 or no number
// (e.g. "off") turns escalation off (returns 0).
func (st Settings) S1Threshold() int {
	s, ok := st["S1"]
	if !ok {
		return 3
	}
	m := firstNumber.FindString(s.Value)
	if m == "" {
		return 0
	}
	n, ok := py.ParseInt(m)
	if !ok {
		return 1 << 30
	}
	return int(n)
}
