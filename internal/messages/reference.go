package messages

import (
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/py"
)

// Money is MoneyNote with the price table date.
func Money(read string) string { return strings.ReplaceAll(MoneyNote, "{read}", read) }

// Times is "1 time" or "N times".
func Times(n int) string {
	if n == 1 {
		return "1 time"
	}
	return py.Format("{n:,} times", map[string]any{"n": n})
}
