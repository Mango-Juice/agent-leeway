package logs

import (
	"testing"
	"time"
)

// linear fails when f(4n) costs eight times f(n) or more: linear work grows four times, quadratic work sixteen
// times, so the limit is a factor of two away from both.
//
// The decision does not depend on how fast the runner is. It compares two costs measured on the same machine, one
// right after the other, as a ratio, with no allowance in milliseconds. Each cost is measured the way
// testing.Benchmark measures: the call is repeated until the repetitions take at least linearRun, and the time per
// call is kept. A fast runner repeats more, a slow runner or a race build fewer (a call that already takes longer runs
// once), so no measurement is too short for the clock. The sizes take turns, three rounds, and the lowest time per
// call of each counts: load from other tests only slows a measurement down, and slowing both sizes at once leaves the
// ratio as it is.
func linear(t *testing.T, name string, n int, f func(n int)) {
	t.Helper()
	if a, b, ok := linearCosts(n, f); !ok {
		t.Errorf("%s: %v per call at size %d, %v at four times that (%.1f times): not linear", name, a, n, b, float64(b)/float64(a))
	}
}

// linearRun is how long one measurement repeats a call.
const linearRun = 25 * time.Millisecond

func linearCosts(n int, f func(n int)) (a, b time.Duration, ok bool) {
	reps := 1
	for { // as many calls at size n as fill linearRun; the same count is used for 4n
		t0 := time.Now()
		for i := 0; i < reps; i++ {
			f(n)
		}
		if time.Since(t0) >= linearRun || reps >= 1<<20 {
			break
		}
		reps *= 2
	}
	per := func(size, reps int) time.Duration {
		t0 := time.Now()
		for i := 0; i < reps; i++ {
			f(size)
		}
		return time.Since(t0) / time.Duration(reps)
	}
	a, b = time.Duration(1<<62), time.Duration(1<<62)
	for round := 0; round < 3; round++ {
		if d := per(n, reps); d < a {
			a = d
		}
		if d := per(4*n, (reps+3)/4); d < b { // a quarter of the calls: about as long a measurement
			b = d
		}
	}
	if a <= 0 {
		a = 1
	}
	return a, b, b < 8*a
}

var sink int

// The check passes linear work and fails quadratic work, at sizes small enough to be quick on any runner: the
// measurement repeats them as often as it needs to.
func TestLinearCheck(t *testing.T) {
	if a, b, ok := linearCosts(300, func(n int) {
		for i := 0; i < n; i++ {
			for j := 0; j < n; j++ {
				sink += i ^ j
			}
		}
	}); ok {
		t.Errorf("quadratic work passed: %v per call, then %v", a, b)
	}
	if a, b, ok := linearCosts(100_000, func(n int) {
		for i := 0; i < n; i++ {
			sink += i
		}
	}); !ok {
		t.Errorf("linear work failed: %v per call, then %v", a, b)
	}
}
