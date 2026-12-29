package pipeline

import (
	"encoding/json"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/assets"
)

// Image tokens by each vendor's published rule, from internal/assets/image_tokens.json (page and date read there).

type imgSize struct {
	MaxDim  float64 `json:"max_dim"`
	Patches int     `json:"patches"`
}

type imgModel struct {
	Prefixes   []string           `json:"prefixes"`
	Multiplier float64            `json:"multiplier"`
	Auto       string             `json:"auto"`
	Detail     map[string]imgSize `json:"detail"`
	TileBased  bool               `json:"tile_based"`
}

type imgRules struct {
	Anthropic struct {
		Patch          int     `json:"patch"`
		RejectAbovePx  int     `json:"reject_above_px"`
		HighResFrom    string  `json:"high_resolution_from"`
		HighResolution imgTier `json:"high_resolution"`
		Standard       imgTier `json:"standard"`
	} `json:"anthropic"`
	OpenAI struct {
		Patch              int        `json:"patch"`
		RejectAbovePatches int        `json:"reject_above_patches"`
		Models             []imgModel `json:"models"`
	} `json:"openai"`
}

type imgTier struct {
	MaxDim    float64 `json:"max_dim"`
	MaxTokens int     `json:"max_tokens"`
}

var rules = func() imgRules {
	var r imgRules
	if err := json.Unmarshal(assets.ImageTokens, &r); err != nil {
		panic("image_tokens.json: " + err.Error())
	}
	slices.SortStableFunc(r.OpenAI.Models, func(a, b imgModel) int { return longest(b) - longest(a) })
	return r
}()

func longest(m imgModel) int {
	n := 0
	for _, p := range m.Prefixes {
		n = max(n, len(p))
	}
	return n
}

// fitted is the size an image is scaled to (never up) to fit maxEdge (0: no limit) and limit patches (0: no limit).
func fitted(w, h int, maxEdge float64, patch, limit int) (int, int) {
	at := func(s float64) (int, int) { return int(float64(w) * s), int(float64(h) * s) }
	hi := 1.0
	if long := float64(max(w, h)); maxEdge > 0 && long > maxEdge {
		hi = maxEdge / long
	}
	sw, sh := at(hi)
	if limit > 0 && patches(patch, sw, sh) > limit {
		lo := 0.0
		for range 40 {
			m := (lo + hi) / 2
			if mw, mh := at(m); patches(patch, mw, mh) <= limit {
				lo = m
			} else {
				hi = m
			}
		}
		sw, sh = at(lo)
	}
	return max(sw, 1), max(sh, 1)
}

func patches(size, w, h int) int { return ((w + size - 1) / size) * ((h + size - 1) / size) }

var claudeVer = regexp.MustCompile(`claude-(?:[a-z]+-)?(\d+)(?:[-.](\d+))?`)

// claudeVersion is a Claude model's version as major*100+minor (unknown names count as new ones).
func claudeVersion(model string) int {
	m := claudeVer.FindStringSubmatch(model)
	if m == nil {
		return math.MaxInt32
	}
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	if len(m[2]) > 2 { // "claude-opus-4-20250514": the date is not a minor version
		minor = 0
	}
	return major*100 + minor
}

// openaiModel is the rule row for a model (longest prefix), nil when the model is not covered.
func openaiModel(model string) *imgModel {
	for i := range rules.OpenAI.Models {
		for _, p := range rules.OpenAI.Models[i].Prefixes {
			if strings.HasPrefix(model, p) {
				return &rules.OpenAI.Models[i]
			}
		}
	}
	return nil
}

// ImageTokens is what one image costs in input tokens each time a request carries it; 0 when the API would reject
// it or the model's rule is not implemented (tile-based or unknown models).
func ImageTokens(tool, model, detail string, w, h int) int {
	if w <= 0 || h <= 0 {
		return 0
	}
	if tool == "claude" {
		a := rules.Anthropic
		if w > a.RejectAbovePx || h > a.RejectAbovePx {
			return 0
		}
		t := a.Standard
		if claudeVersion(model) >= claudeVersion("claude-"+a.HighResFrom) {
			t = a.HighResolution
		}
		w, h = fitted(w, h, t.MaxDim, a.Patch, t.MaxTokens)
		return patches(a.Patch, w, h)
	}
	m := openaiModel(model)
	if m == nil || m.TileBased {
		return 0
	}
	if detail == "" || detail == "auto" {
		detail = m.Auto
	}
	sz, ok := m.Detail[detail]
	if !ok {
		sz = m.Detail[m.Auto]
	}
	o := rules.OpenAI
	w, h = fitted(w, h, sz.MaxDim, o.Patch, sz.Patches)
	n := patches(o.Patch, w, h)
	if n > o.RejectAbovePatches {
		return 0
	}
	return int(math.Ceil(float64(n) * m.Multiplier))
}
