package drift

// agy judge safety paths and the credit text, as tests.

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// A tool step ran, then the run was cut (the caller's deadline): the safety checks still come first, so the
// error is ErrConfig (every further call stops), not an ordinary failure.
func TestAgyToolDoneThenDeadline(t *testing.T) {
	fakeAgy(t)
	t.Setenv("LEEWAY_FAKE_AGY", "tool-done-sleep")
	mark := filepath.Join(t.TempDir(), "mark")
	t.Setenv("LEEWAY_FAKE_AGY_MARK", mark)
	_, _, _, err := Call(limitAfterFile(t, mark), "agy:gemini-4-neon-medium", Task, "x", time.Minute)
	var ec *ErrConfig
	if !errors.As(err, &ec) {
		t.Fatalf("tool ran, then the deadline: %v (want ErrConfig)", err)
	}
	if cs := agyChecks(t); len(cs) != 1 || cs[0].ToolsExecuted != 1 {
		t.Errorf("safety record: %+v", cs)
	}
}

// agy answered with another model than the one asked for: never accepted silently (ErrModel stops the check).
func TestAgyModelSubstituted(t *testing.T) {
	fakeAgy(t)
	t.Setenv("LEEWAY_FAKE_AGY_MODEL", "gemini-3-flash")
	_, _, _, err := Call(context.Background(), "agy:gemini-4-neon-medium", Task, "x", time.Minute)
	if me, ok := IsErrModel(err); !ok || me.Tier != "agy:gemini-4-neon-medium" || !strings.Contains(me.Msg, "gemini-3-flash") {
		t.Fatalf("substituted model accepted: %v", err)
	}
	if cs := agyChecks(t); len(cs) != 1 || strings.Join(cs[0].AnsweredModels, ",") != "gemini-3-flash" {
		t.Errorf("safety record: %+v", cs)
	}
}

// The judge folder's files are written only when their content differs, and then whole (temporary file and
// rename): a reader never sees an empty or partial hooks.json while others prepare the folder. A file naming
// another (or a missing) Leeway binary is rewritten with this one.
func TestAgyJudgeFolderWrites(t *testing.T) {
	fakeAgy(t)
	dir, err := prepareAgyDir()
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, ".agents", "hooks.json")
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				_ = writeIfChanged(p, []byte(`{"stale": true}`)) // another Leeway binary preparing the folder: rewritten each time
				_, _ = prepareAgyDir()
			}
		}
	}()
	bad, total := 0, 0
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); total++ {
		b, err := os.ReadFile(p)
		var v any
		if err == nil && json.Unmarshal(b, &v) != nil {
			bad++
		}
	}
	close(stop)
	wg.Wait()
	if bad > 0 {
		t.Errorf("%d of %d reads saw a partial hooks.json", bad, total)
	}
	if _, err := prepareAgyDir(); err != nil {
		t.Fatal(err)
	}
	exe, _ := os.Executable()
	b, _ := os.ReadFile(p)
	if !strings.Contains(string(b), filepath.Base(exe)) || strings.Contains(string(b), "stale") {
		t.Errorf("hooks.json not rewritten for this binary: %s", b)
	}
	old := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) // a rewrite would give it the current time
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := prepareAgyDir(); err != nil {
		t.Fatal(err)
	}
	if st2, _ := os.Stat(p); !st2.ModTime().Equal(old) {
		t.Error("an unchanged hooks.json was written again")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".agents", ".*.tmp-*")); len(left) != 0 {
		t.Errorf("temporary files left: %v", left)
	}
}

// Judge calls running at the same time (the default concurrency) share no state when they check their saved
// runs. Run with -race.
func TestAgyConcurrentCalls(t *testing.T) {
	fakeAgy(t)
	t.Setenv("LEEWAY_FAKE_AGY_CONV", "own")
	var wg sync.WaitGroup
	errs := make([]error, 3)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, _, _, errs[i] = Call(context.Background(), "agy:gemini-4-neon-medium", Task, "x", time.Minute)
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("call %d: %v", i, err)
		}
	}
}

// After a judge run ran a tool, agy judging is refused on that agy version, also in a later run, until the
// user allows it again; another agy version is checked afresh.
func TestAgyBlockedAfterToolRan(t *testing.T) {
	fakeAgy(t)
	t.Setenv("LEEWAY_FAKE_AGY", "tool-done")
	if _, _, _, err := Call(context.Background(), "agy:gemini-4-neon-medium", Task, "x", time.Minute); err == nil {
		t.Fatal("tool ran: no error")
	}
	t.Setenv("LEEWAY_FAKE_AGY", "")
	_, _, _, err := Call(context.Background(), "agy:gemini-4-neon-medium", Task, "x", time.Minute)
	var ec *ErrConfig
	if !errors.As(err, &ec) || !strings.Contains(ec.Msg, "agy judging is refused: a tool may have run") || !strings.Contains(ec.Msg, "--agy-unlock") {
		t.Fatalf("next call: %v", err)
	}
	if why := AgyBlocked("1.5.20"); why != "" {
		t.Errorf("another agy version still refused: %s", why)
	}
	if res, err := AgyUnlock(); err != nil || len(res.Released) != 1 {
		t.Fatalf("unlock: %+v %v", res, err)
	}
	if _, _, _, err := Call(context.Background(), "agy:gemini-4-neon-medium", Task, "x", time.Minute); err != nil {
		t.Errorf("after --agy-unlock: %v", err)
	}
}

// The credit / quota text: a limit message, not any "429" or "out of".
func TestAgyCreditText(t *testing.T) {
	for s, want := range map[string]bool{
		"You are out of quota; AI credits are off.": true, "429 Too Many Requests": true, "error: status 429": true,
		"rate limit exceeded": true, "out of credits": true, "RESOURCE_EXHAUSTED": true,
		"panic at line 429": false, "fatal: out of memory": false, "checked 429 files": false,
		"HTTP 429": true, "HTTP/1.1 429": true, "[429] Resource has been exhausted": true, "code=429": true, "statusCode 429": true,
		"Rate limits exceeded": true, "rate_limit_exceeded": true, "too_many_requests": true, "TerminalQuotaError": true,
	} {
		if got := agyCreditText.MatchString(s); got != want {
			t.Errorf("%q: %v", s, got)
		}
	}
}

// A stop that refuses agy judging is written to the default cache's judge log too, so a later run with the default
// cache refuses as well (after one with --cache); when it cannot be recorded, the call stops with ErrConfig.
func TestAgyRefusalInDefaultCache(t *testing.T) {
	fakeAgy(t)
	other := filepath.Join(t.TempDir(), "other-cache")
	AgyCache = other
	t.Cleanup(func() { AgyCache = "" })
	t.Setenv("LEEWAY_FAKE_AGY", "tool-done")
	if _, _, _, err := Call(context.Background(), "agy:gemini-4-neon-medium", Task, "x", time.Minute); err == nil {
		t.Fatal("tool ran: no error")
	}
	AgyCache = ""
	if why := AgyBlocked("1.5.19"); !strings.Contains(why, "a tool may have run") {
		t.Fatalf("the default cache does not refuse: %q", why)
	}
	if res, err := AgyUnlock(); err != nil || len(res.Released) != 1 {
		t.Fatal(res, err)
	}
	// a judge log that can be read but not written: the stop is not on record, so the call says so (ErrConfig)
	t.Setenv("LEEWAY_FAKE_AGY_CONV", "7a9e0000-0000-4000-8000-00000000f002")
	broken := filepath.Join(t.TempDir(), "broken-cache")
	_ = os.MkdirAll(filepath.Join(broken, "drift"), 0o700)
	_ = os.WriteFile(filepath.Join(broken, "drift", "agy-judge.jsonl"), nil, 0o400)
	AgyCache = broken
	_, _, _, err := Call(context.Background(), "agy:gemini-4-neon-medium", Task, "x", time.Minute)
	var ec *ErrConfig
	if !errors.As(err, &ec) || !strings.Contains(ec.Msg, "could not be recorded") {
		t.Errorf("refusal not recorded: %v", err)
	}
	// a judge log that cannot be read at all (a folder where the file should be) refuses before any call
	_ = os.Remove(filepath.Join(broken, "drift", "agy-judge.jsonl"))
	_ = os.MkdirAll(filepath.Join(broken, "drift", "agy-judge.jsonl"), 0o700)
	if _, err := AgyUnlock(); err == nil {
		t.Error("unlock with an unreadable judge log said nothing")
	}
	if _, _, _, err := Call(context.Background(), "agy:gemini-4-neon-medium", Task, "x", time.Minute); !errors.As(err, &ec) || !strings.Contains(ec.Msg, "cannot be read") {
		t.Errorf("an unreadable judge log: %v", err)
	}
}

// Model names are compared without case; a run that started but failed before init is said as it is, not as a
// permission mode; a run that is not excluded is an ErrConfig even when the model also differs.
func TestAgyCheckOrder(t *testing.T) {
	fakeAgy(t)
	t.Setenv("LEEWAY_FAKE_AGY_MODEL", "gemini-4-neon-medium")
	if _, _, _, err := Call(context.Background(), "agy:Gemini-4-Neon-Medium", Task, "x", time.Minute); err != nil {
		t.Errorf("same model, other case: %v", err)
	}
	t.Setenv("LEEWAY_FAKE_AGY_MODEL", "")
	t.Setenv("LEEWAY_FAKE_AGY", "no-init")
	_, _, _, err := Call(context.Background(), "agy:gemini-4-neon-medium", Task, "x", time.Minute)
	if err == nil || strings.Contains(err.Error(), "permission mode") || !strings.Contains(err.Error(), "Please sign in") {
		t.Errorf("failed before init: %v", err)
	}
	t.Setenv("LEEWAY_FAKE_AGY", "no-save")
	t.Setenv("LEEWAY_FAKE_AGY_CONV", "7a9e0000-0000-4000-8000-00000000f003") // a run of its own, never saved
	t.Setenv("LEEWAY_FAKE_AGY_MODEL", "gemini-3-flash")
	_, _, _, err = Call(context.Background(), "agy:gemini-4-neon-medium", Task, "x", time.Minute)
	var ec *ErrConfig
	if !errors.As(err, &ec) || !strings.Contains(ec.Msg, "not caught by every exclusion") {
		t.Errorf("not excluded and another model: %v", err)
	}
}
