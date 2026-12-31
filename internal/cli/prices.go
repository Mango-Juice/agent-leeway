package cli

import (
	"cmp"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/Mango-Juice/agent-leeway/internal/assets"
	"github.com/Mango-Juice/agent-leeway/internal/config"
	"github.com/Mango-Juice/agent-leeway/internal/messages"
	"github.com/Mango-Juice/agent-leeway/internal/py"
)

func cmdPrices(args []string, out, errw io.Writer) int {
	fs := newFlags("prices", errw)
	edit := fs.Bool("edit", false, "copy the built-in table to "+config.PricesPath()+" (an existing file is kept)")
	if err := fs.Parse(args); err != nil {
		return helpRC(err)
	}
	if *edit {
		return copyPrices(out, errw)
	}
	t := config.Prices()
	if err := config.PricesError(); err != nil {
		say(errw, py.Fill(messages.CliIn(config.Language(""), "prices_unreadable"), "path", config.PricesPath(), "err", err.Error()))
	}
	fmt.Fprintf(out, "Price table (%s), read %s. USD per million tokens: input / cache read / cache write / output.\n", cmp.Or(t.Path, "built in"), t.Read)
	var like []string
	for _, tool := range config.ToolNames() {
		if m := t.Fallback[tool]; m != "" { // a prices.json made before the Antigravity CLI may have no agy row
			like = append(like, messages.Tool[tool]+" "+m)
		}
	}
	fmt.Fprintf(out, "Unknown models are priced like: %s (and reported).\n\n", strings.Join(like, ", "))
	now := config.Now()
	for _, m := range t.Models {
		fmt.Fprintln(out, priceLine(m, now))
	}
	fmt.Fprintln(out, "\nSources:")
	var sources []string
	for _, m := range t.Models {
		sources = append(sources, m.Source)
	}
	for _, k := range []string{"claude_source", "openai_source", "google_source"} {
		if v := t.Caching[k]; v != "" {
			sources = append(sources, v)
		}
	}
	for i, v := range sources {
		if !slices.Contains(sources[:i], v) {
			fmt.Fprintln(out, "  "+v)
		}
	}
	return 0
}

// copyPrices is --edit: the built-in table as a file the user can change.
func copyPrices(out, errw io.Writer) int {
	p := config.PricesPath()
	if _, err := os.Stat(p); err == nil {
		fmt.Fprintf(errw, "%s already exists; edit it directly.\n", p)
		return 1
	}
	err := os.MkdirAll(config.ConfigDir(), 0o700)
	if err == nil {
		err = os.WriteFile(p, assets.Prices, 0o644)
	}
	if err != nil {
		fmt.Fprintf(errw, "could not write %s: %v\n", p, err)
		return 1
	}
	fmt.Fprintf(out, "Wrote %s. Change a row (and its \"read\" date); agent-leeway uses this file instead of the built-in table.\n", p)
	return 0
}

// priceLine is a model's row: the rates in force now, what else changes its price, and its price changes still to come.
func priceLine(m config.ModelPrice, now time.Time) string {
	line := fmt.Sprintf("  %-18s %s", m.ID, ratesText(m, now))
	if m.TTLMinutes > 0 {
		line += fmt.Sprintf("; cache %g min", m.TTLMinutes)
	}
	if m.PromoUntil != "" {
		line += "; promotional until " + m.PromoUntil
	}
	for _, c := range m.Changes {
		if from, err := time.Parse(time.DateOnly, c.From); err == nil && from.After(now) {
			line += "; from " + c.From + ": " + ratesText(m, from)
		}
	}
	return line
}

// ratesText is a row's rates at a time, input / cache read / cache write / output, and those of long prompts.
func ratesText(m config.ModelPrice, at time.Time) string {
	r, long := m.RatesAt(at)
	w := fmt.Sprintf("%g", r.CacheWrite)
	if m.Provider == "anthropic" {
		w = fmt.Sprintf("%g (5m) %g (1h)", r.CacheWrite5m, r.CacheWrite1h)
	} else if r.CacheWrite == 0 {
		w = "none"
	}
	text := fmt.Sprintf("%g / %g / %s / %g", r.Input, r.CacheRead, w, r.Output)
	if long != nil {
		text += fmt.Sprintf("; above %dk tokens %g / %g / %g", long.Above/1000, long.Input, long.CacheRead, long.Output)
	}
	return text
}
