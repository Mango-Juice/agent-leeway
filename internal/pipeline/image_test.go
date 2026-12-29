package pipeline

import (
	"math"
	"testing"

	"github.com/Mango-Juice/agent-leeway/internal/logs"
)

// The vendors' own worked examples (pages read 2026-11-23), and what the API rejects or no rule covers (0).
func TestImageTokensVendorExamples(t *testing.T) {
	for _, c := range []struct {
		tool, model, detail string
		w, h, want          int
	}{
		{"claude", "claude-opus-5-5", "", 1000, 1000, 1296},
		{"claude", "claude-sonnet-4-5-20250929", "", 1000, 1000, 1296},
		{"claude", "claude-opus-5-5", "", 1920, 1080, 2691},            // high-resolution tier: not resized
		{"claude", "claude-sonnet-4-5-20250929", "", 1920, 1080, 1560}, // standard tier: downsized to 1456 × 819
		{"claude", "claude-opus-4-7", "", 8000, 8000, 4761},            // within 4,784 tokens
		{"codex", "gpt-6-astra", "high", 1024, 1024, 1229},
		{"codex", "gpt-6-astra", "high", 2048, 2048, 3000}, // reduced to 1600 × 1600, 2,500 patches
		{"codex", "gpt-6-astra", "high", 4096, 512, 2458},
		{"codex", "gpt-6.2-astra", "original", 2048, 2048, 4916},
		{"codex", "gpt-6-astra", "low", 2048, 1024, 154},        // fits 512 × 256: 16 × 8 patches,
		{"codex", "gpt-6-astra", "original", 100000, 100000, 0}, // over 30,000 patches: the API rejects it
		{"codex", "gpt-6.2-sol", "original", 1280, 720, 1104},   // not in the table: the gpt-6-astra rule (assumed)
		{"codex", "gpt-5.4-mini", "auto", 4096, 4096, 3000},     // auto is high for gpt-5.4: 2,500 patches
		{"codex", "gpt-5.5", "original", 6000, 6000, 12000},     // 10,000 patches, 6000 px
		{"codex", "gpt-5.2", "low", 2048, 2048, 4916},           // low also 2048 px and 6,144 patches
		{"codex", "gpt-4o", "high", 1024, 1024, 0},              // tile-based: not counted
		{"codex", "gpt-4.1-mini", "high", 1024, 1024, 1659},     // multiplier 1.62
		{"codex", "some-other-model", "high", 1024, 1024, 0},    // not covered
		{"claude", "claude-opus-5-5", "", 9000, 100, 0},         // over 8000 px: rejected
		{"claude", "claude-opus-5-5", "", 100, 9000, 0},
		{"claude", "claude-opus-5-5", "", 0, 10, 0}, // no size
	} {
		if got := ImageTokens(c.tool, c.model, c.detail, c.w, c.h); got != c.want {
			t.Errorf("%s %s %s %dx%d: %d, want %d", c.tool, c.model, c.detail, c.w, c.h, got, c.want)
		}
	}
}

// An image is counted for each later response that re-reads it, at the cache-read price, until compaction; its first
// read is not counted, nor is taking it; it is not counted again as oversized output.
func TestImageCarryOver(t *testing.T) {
	f := thread("claude", "c",
		opus(0, logs.Step{Uncached: 1000}),
		opus(1, logs.Step{Cached: 2300}),                         // first read
		opus(2, logs.Step{Cached: 2400}),                         // re-read
		opus(3, logs.Step{Cached: 2500}),                         // re-read
		opus(4, logs.Step{Uncached: 900, AfterCompaction: true}), // gone
		opus(5, logs.Step{Cached: 900}))
	f.Images = []logs.Image{{Step: 0, W: 1000, H: 1000}}
	f.Calls = []logs.Call{{TS: at(0), Kind: "read", Step: 0, OutChars: 0}}
	tb := tables(f)
	var img, over float64
	n := 0
	for _, w := range tb.Waste {
		img += w.Image
		over += w.Oversize
		n += w.NImage
		if w.Image > 0 && w.Seq != 1 {
			t.Errorf("counted on response %d, want the first read (1)", w.Seq)
		}
	}
	want := 1296 * tb.Steps[1].PRead * 2 / 1e6 // two re-reads before the compaction
	if n != 1 || math.Abs(img-want) > 1e-12 || over != 0 {
		t.Errorf("image %v (want %v), %d images, oversize %v", img, want, n, over)
	}
}

// The carried image tokens never exceed a later response's cached input, each response is priced at its own
// cache-read price, and an image stops counting when the input falls by about its size.
func TestImageCarryOverBounded(t *testing.T) {
	steps := []logs.Step{{TS: at(0), Model: logs.Some("claude-opus-5-5"), Uncached: 1000}, {TS: at(1), Model: logs.Some("claude-opus-5-5"), Cached: 20000, Uncached: 10}}
	for i := range 10 {
		steps = append(steps, opus(2+float64(i), logs.Step{Cached: 20000, Uncached: 10}))
	}
	f := thread("claude", "c", steps...)
	for range 40 {
		f.Images = append(f.Images, logs.Image{Step: 0, W: 1920, H: 1080})
	}
	tb := tables(f)
	img, reads := 0.0, 0.0
	for i, w := range tb.Waste {
		img += w.Image
		if i >= 2 {
			reads += float64(tb.Steps[i].Cached) * tb.Steps[i].PRead / 1e6
		}
	}
	// the 40 images cannot be larger than what their first read added (19,010 tokens), nor than what each later
	// response read from the cache (20,000)
	if want := 10 * 19010 * tb.Steps[2].PRead / 1e6; img > reads+1e-12 || math.Abs(img-want) > 1e-4 { // (each image rounds down to whole tokens)
		t.Errorf("40 images of 1920x1080 over ten responses with 20k cached: $%.6f, cache reads $%.6f", img, reads)
	}
	// the input falls by about one image: it left the context
	g := thread("claude", "d",
		opus(0, logs.Step{Uncached: 1000}),
		opus(1, logs.Step{Cached: 5000}),
		opus(2, logs.Step{Cached: 5000}),
		opus(3, logs.Step{Cached: 3700}),
		opus(4, logs.Step{Cached: 3800}))
	g.Images = []logs.Image{{Step: 0, W: 1000, H: 1000}} // 1,296 tokens
	tb = tables(g)
	img = 0
	for _, w := range tb.Waste {
		img += w.Image
	}
	if want := 1296 * tb.Steps[2].PRead / 1e6; math.Abs(img-want) > 1e-12 {
		t.Errorf("counted after it left: %v, want one re-read %v", img, want)
	}
}
