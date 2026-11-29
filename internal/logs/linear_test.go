package logs

import (
	"testing"
	"time"
)

// linear fails when f(4n) takes more than eight times f(n): linear work grows four times, quadratic work sixteen
// times, so the limit leaves room on both sides. It compares two sizes on the same machine at the same moment
// instead of a fixed time limit, so a slow runner, a race build or other test packages running alongside do not
// fail it. The fastest of three runs of each size counts (load only slows a run down), and 20 ms of noise are
// allowed.
func linear(t *testing.T, name string, n int, f func(n int)) {
	t.Helper()
	if a, b, ok := linearTimes(n, f); !ok {
		t.Errorf("%s: %v at size %d, %v at four times that: not linear", name, a, n, b)
	}
}

func linearTimes(n int, f func(n int)) (a, b time.Duration, ok bool) {
	best := func(n int) time.Duration {
		b := time.Duration(1<<63 - 1)
		for i := 0; i < 3; i++ {
			t0 := time.Now()
			f(n)
			if d := time.Since(t0); d < b {
				b = d
			}
		}
		return b
	}
	a, b = best(n), best(4*n)
	return a, b, b <= 8*a+20*time.Millisecond
}

var sink int

// The check passes linear work and catches quadratic work.
func TestLinearCheck(t *testing.T) {
	if a, b, ok := linearTimes(2000, func(n int) {
		for i := 0; i < n; i++ {
			for j := 0; j < n; j++ {
				sink += i ^ j
			}
		}
	}); ok {
		t.Errorf("quadratic work passed: %v, then %v", a, b)
	}
	if a, b, ok := linearTimes(5_000_000, func(n int) {
		for i := 0; i < n; i++ {
			sink += i
		}
	}); !ok {
		t.Errorf("linear work failed: %v, then %v", a, b)
	}
}
