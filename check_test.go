// SPDX-FileCopyrightText: 2026 Yoshi Yamaguchi <ymotongpoo@gmail.com>
// SPDX-License-Identifier: Apache-2.0

package pbt

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
)

type fakeTB struct {
	name    string
	mu      sync.Mutex
	helpers map[string]bool
	logs    []string
	errors  []string
}

func (f *fakeTB) Helper() {
	var pc [1]uintptr
	n := runtime.Callers(2, pc[:]) // caller of Helper
	frame, _ := runtime.CallersFrames(pc[:n]).Next()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.helpers == nil {
		f.helpers = make(map[string]bool)
	}
	f.helpers[frame.Function] = true
}

func (f *fakeTB) Name() string { return f.name }
func (f *fakeTB) Logf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.checkPosition(msg)
	f.logs = append(f.logs, msg)
}
func (f *fakeTB) Errorf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.checkPosition(msg)
	f.errors = append(f.errors, msg)
}

var positionViolations struct {
	sync.Mutex
	lines []string
}

// checkPosition attributes the message as package testing does, to the first
// frame that did not call Helper, and records a violation when that frame is
// not in a test file. It looks at 50 frames, as testing does; testing falls
// back to the innermost frame when all of them are helpers, which is a wrong
// position, so checkPosition panics.
func (f *fakeTB) checkPosition(msg string) {
	var pcs [50]uintptr
	n := runtime.Callers(3, pcs[:]) // caller of Logf or Errorf
	frames := runtime.CallersFrames(pcs[:n])
	for {
		frame, more := frames.Next()
		if !f.helpers[frame.Function] {
			if !strings.HasSuffix(frame.File, "_test.go") {
				first, _, _ := strings.Cut(msg, "\n")
				line := fmt.Sprintf("%s:%d: %s: %s", filepath.Base(frame.File), frame.Line, frame.Function, first)
				positionViolations.Lock()
				positionViolations.lines = append(positionViolations.lines, line)
				positionViolations.Unlock()
			}
			return
		}
		if !more {
			panic("fakeTB: no non-helper frame")
		}
	}
}

func TestMain(m *testing.M) {
	suiteChildBeforeParse()
	code := m.Run()
	positionViolations.Lock()
	if len(positionViolations.lines) > 0 {
		fmt.Fprintf(os.Stderr, "%d fakeTB messages attributed to non-test files:\n", len(positionViolations.lines))
		slices.Sort(positionViolations.lines)
		for _, line := range slices.Compact(positionViolations.lines) {
			fmt.Fprintln(os.Stderr, line)
		}
		code = 1
	}
	positionViolations.Unlock()
	os.Exit(code)
}

func TestCheckReportsSavesAndReplays(t *testing.T) {
	defaultFlags(t)
	dir := t.TempDir()
	prop := func(t *T) {
		xs := SliceOf(Int()).Draw(t, "xs")
		t.Logf("drew %d elements", len(xs))
		if len(xs) >= 2 {
			t.Fatalf("too long: %d", len(xs))
		}
	}

	tb := &fakeTB{name: "TestSample/case_1"}
	Check(tb, prop, Seed(1), TestdataDir(dir))
	if len(tb.errors) != 1 {
		t.Fatalf("got %d errors, want 1: %q", len(tb.errors), tb.errors)
	}
	msg := tb.errors[0]
	for _, want := range []string{
		"property failed after",
		"xs (SliceOf(Int())) = []int{0, 0}",
		"log: drew 2 elements",
		"error: too long: 2",
		"saved to " + filepath.Join(dir, "TestSample", "case_1"),
		"-pbt.seed=0x1",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("report lacks %q:\n%s", want, msg)
		}
	}
	entries, err := os.ReadDir(filepath.Join(dir, "TestSample", "case_1"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("saved files: %v, %v", entries, err)
	}

	// A later run with another seed fails through the saved case before searching.
	tb2 := &fakeTB{name: "TestSample/case_1"}
	Check(tb2, prop, Seed(2), TestdataDir(dir))
	if len(tb2.errors) != 1 || !strings.Contains(tb2.errors[0], "still fails") {
		t.Errorf("replay did not report the saved case: %q", tb2.errors)
	}

	// Once the property holds, the saved case replays silently.
	tb3 := &fakeTB{name: "TestSample/case_1"}
	Check(tb3, func(t *T) { SliceOf(Int()).Draw(t, "xs") }, Seed(3), TestdataDir(dir))
	if len(tb3.errors) != 0 {
		t.Errorf("unexpected errors: %q", tb3.errors)
	}
}

func TestCheckPasses(t *testing.T) {
	Check(t, func(t *T) {
		xs := SliceOf(Int()).Draw(t, "xs")
		ys := slices.Clone(xs)
		slices.Sort(ys)
		if len(ys) != len(xs) {
			t.Fatalf("sorting changed the length")
		}
		for _, x := range xs {
			if !slices.Contains(ys, x) {
				t.Fatalf("%d went missing", x)
			}
		}
	}, NoSave())
}

func TestVerboseStart(t *testing.T) {
	setSearchFlags(t, defaultChecks, defaultStartSize, defaultMaxSize, defaultSearchSteps, 1)
	tb := &fakeTB{name: "TestX"}
	dir := t.TempDir()
	r := &runner{tb: tb, cfg: config{testdata: dir}}
	path, err := r.save(&T{size: 7})
	if err != nil {
		t.Fatal(err)
	}

	// Each call on the same TB must log its own command before the first case.
	opts := []Option{Verbose(), Seed(42), Checks(1), Budget(0), NoSave(), TestdataDir(dir), ReplayFile("")}
	for _, tc := range []struct {
		name   string
		run    func(TB, Property, ...Option)
		opts   []Option
		replay bool
		suffix string
	}{
		{"search", Check, []Option{NoReplay()}, false, ""},
		{"saved", Check, nil, true, ""},
		{"explicit", Check, []Option{ReplayFile(path), NoReplay()}, true, ""},
		{"multiple", Check, []Option{MaxFailures(2)}, true, " -pbt.failures=2"},
		{"exists", CheckExists, nil, false, ""},
	} {
		before := len(tb.logs)
		want := "[pbt] start: reproduce with go test -run '^TestX$' -pbt.seed=0x2a" + tc.suffix
		called := false
		tc.run(tb, func(pt *T) {
			if called {
				return
			}
			called = true
			if pt.savedReplay != tc.replay || len(tb.logs) == before || tb.logs[before] != want {
				t.Errorf("%s: first case replay = %t, logs = %q, want %q", tc.name, pt.savedReplay, tb.logs[before:], want)
			}
		}, append(opts, tc.opts...)...)
		if !called || len(tb.errors) != 0 || strings.Count(strings.Join(tb.logs[before:], "\n"), "[pbt] start:") != 1 {
			t.Fatalf("%s: called = %t, errors = %q, logs = %q", tc.name, called, tb.errors, tb.logs[before:])
		}
	}
}

func TestVerboseStartRandomSeed(t *testing.T) {
	verbose, seed := *flagV, *flagSeed
	defer func() { *flagV, *flagSeed = verbose, seed }()
	*flagV, *flagSeed = true, 0
	setSearchFlags(t, defaultChecks, defaultStartSize, defaultMaxSize, defaultSearchSteps, 1)
	tb := &fakeTB{name: "TestRandom"}
	Check(tb, func(*T) {}, Checks(1), Budget(0), NoReplay(), ReplayFile(""))
	if len(tb.errors) != 0 || len(tb.logs) < 2 {
		t.Fatalf("errors = %q, logs = %q", tb.errors, tb.logs)
	}
	var got uint64
	if _, err := fmt.Sscanf(tb.logs[len(tb.logs)-1], "[pbt] OK, passed 1 checks (seed 0x%x)", &got); err != nil {
		t.Fatalf("summary: %v, logs = %q", err, tb.logs)
	}
	want := fmt.Sprintf("[pbt] start: reproduce with go test -run '^TestRandom$' -pbt.seed=0x%x", got)
	if tb.logs[0] != want {
		t.Fatalf("got %q, want %q", tb.logs[0], want)
	}
}

func TestNoStartLine(t *testing.T) {
	clearSuiteEnv(t)
	verbose := *flagV
	defer func() { *flagV = verbose }()
	*flagV = false
	for _, run := range []func(TB, Property, ...Option){Check, CheckExists} {
		tb := &fakeTB{name: t.Name()}
		run(tb, func(*T) {}, Checks(1), Budget(0), NoReplay(), ReplayFile(""))
		run(tb, func(*T) {}, Checks(0), Verbose())
		if len(tb.errors) != 1 || !strings.Contains(tb.errors[0], "Checks(0)") || strings.Contains(strings.Join(tb.logs, "\n"), "[pbt] start:") {
			t.Fatalf("unexpected output for quiet or invalid run: errors = %q, logs = %q", tb.errors, tb.logs)
		}
	}
}

func TestCheckRejectsBadOptions(t *testing.T) {
	tb := &fakeTB{name: "TestBad"}
	Check(tb, func(*T) {}, Checks(0), NoSave())
	if len(tb.errors) != 1 || !strings.Contains(tb.errors[0], "Checks(0)") {
		t.Errorf("got %q", tb.errors)
	}
}

func TestEncodeDecodeRoundTrip(t *testing.T) {
	c := &T{size: 7, choices: []uint64{0, 1, 2, 18446744073709551615, 5}, draws: []drawRecord{{label: "xs", gen: "SliceOf(Int())", value: []int{1, -2}}}}
	for i := range 40 {
		c.choices = append(c.choices, uint64(i))
	}
	size, choices, err := decodeCase(encodeCase(c))
	if err != nil {
		t.Fatal(err)
	}
	if size != 7 || !slices.Equal(choices, c.choices) {
		t.Errorf("decoded size %d choices %v", size, choices)
	}
	if _, _, err := decodeCase([]byte("something else\n")); err == nil {
		t.Error("decoding garbage succeeded")
	}
}

func TestSanitizeName(t *testing.T) {
	got := sanitizeName("TestFoo/sub test#1/..")
	want := filepath.Join("TestFoo", "sub_test_1", "_..")
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestExampleProducesValues(t *testing.T) {
	g := SliceOfN(IntRange(0, 9), 3, 3)
	if xs := g.Example(1); len(xs) != 3 {
		t.Errorf("Example() = %v", xs)
	}
	if a, b := g.Example(5), g.Example(5); !slices.Equal(a, b) {
		t.Errorf("Example with the same seed gave %v and %v", a, b)
	}
}

// nestedPair draws labeled values inside a generator, with an unlabeled
// generator in between, to exercise the nesting of the report.
var nestedPair = Custom("pair", func(t *T) [2]int {
	a := IntRange(0, 5).Draw(t, "a")
	inner := Custom("inner", func(t *T) int { return IntRange(0, 5).Draw(t, "deep") })
	b := Map(inner, func(x int) int { return x }).Draw(t, "b")
	return [2]int{a, b}
})

func TestReportNestsLabeledDrawsUnderTheirParent(t *testing.T) {
	defaultFlags(t)
	var drawLine int
	prop := func(t *T) {
		nestedPair.Draw(t, "pair")
		_, _, drawLine, _ = runtime.Caller(0)
		SliceOfN(nestedPair, 1, 1).Draw(t, "")
		t.Fatalf("boom")
	}
	report := func(opts ...Option) string {
		tb := &fakeTB{name: "TestNested"}
		Check(tb, prop, append([]Option{NoSave(), Seed(1)}, opts...)...)
		if len(tb.errors) != 1 {
			t.Fatalf("errors %q", tb.errors)
		}
		return tb.errors[0]
	}
	full := report()
	want := []string{
		"[pbt] pair (pair) = [2]int{0, 0}",
		"[pbt]   a (IntRange(0, 5)) = 0",
		"[pbt]   b (Map(inner)) = 0",
		"[pbt]     deep (IntRange(0, 5)) = 0",
		fmt.Sprintf("[pbt] SliceOfN(pair, 1, 1) at check_test.go:%d = [][2]int{[2]int{0, 0}}", drawLine+1),
		"[pbt]   a (IntRange(0, 5)) = 0",
		"[pbt]   b (Map(inner)) = 0",
		"[pbt]     deep (IntRange(0, 5)) = 0",
		"[pbt] error: boom",
	}
	if got := strings.Join(want, "\n"); !strings.Contains(full, got) {
		t.Errorf("report:\n%s\nwant the lines:\n%s", full, got)
	}
	shallow := report(ReportDepth(1))
	if strings.Contains(shallow, "deep (IntRange") || !strings.Contains(shallow, "(2 labeled draws nested deeper than 1 levels omitted; raise the depth with ReportDepth)") {
		t.Errorf("ReportDepth(1):\n%s", shallow)
	}
	top := report(ReportDepth(0))
	if strings.Contains(top, " a (") || !strings.Contains(top, "[pbt] pair (pair) = [2]int{0, 0}\n[pbt] SliceOfN") {
		t.Errorf("ReportDepth(0):\n%s", top)
	}
	if _, err := newConfig([]Option{ReportDepth(-1)}); err == nil {
		t.Error("ReportDepth(-1) was accepted")
	}
}

func TestReportMarksADrawThatDidNotFinish(t *testing.T) {
	defaultFlags(t)
	tb := &fakeTB{name: "TestUndrawn"}
	Check(tb, func(t *T) {
		Custom("bad", func(t *T) int {
			Int().Draw(t, "inner")
			t.Fatalf("inside the generator")
			return 0
		}).Draw(t, "v")
	}, NoSave(), Seed(1))
	if len(tb.errors) != 1 || !strings.Contains(tb.errors[0], "[pbt] v (bad) = (the draw did not finish)\n[pbt]   inner (Int()) = ") {
		t.Errorf("report:\n%s", strings.Join(tb.errors, "\n"))
	}
}

func TestReplayFileAndNoReplay(t *testing.T) {
	defaultFlags(t)
	dir := t.TempDir()
	failing := func(t *T) {
		if xs := SliceOf(Int()).Draw(t, "xs"); len(xs) >= 2 {
			t.Fatalf("too long")
		}
	}
	tb := &fakeTB{name: "TestA"}
	Check(tb, failing, Seed(1), TestdataDir(dir))
	entries, err := os.ReadDir(filepath.Join(dir, "TestA"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("saved files: %v, %v", entries, err)
	}
	path := filepath.Join(dir, "TestA", entries[0].Name())

	// Another test replays the file by name and reports it when it fails.
	tb2 := &fakeTB{name: "TestB"}
	Check(tb2, failing, Seed(1), TestdataDir(dir), ReplayFile(path))
	if len(tb2.errors) != 1 || !strings.Contains(tb2.errors[0], "replayed "+path+", which still fails") ||
		!strings.Contains(tb2.errors[0], "xs (SliceOf(Int())) = []int{0, 0}") {
		t.Errorf("errors %q", tb2.errors)
	}
	// When the property passes on the file, the run goes on as usual.
	tb3 := &fakeTB{name: "TestB"}
	runs := 0
	Check(tb3, func(t *T) { runs++; SliceOf(Int()).Draw(t, "xs") }, Seed(1), TestdataDir(dir), ReplayFile(path), Checks(5))
	if len(tb3.errors) != 0 || runs != 6 || !strings.Contains(strings.Join(tb3.logs, "\n"), "replayed "+path+": the property passes on it") {
		t.Errorf("errors %q, runs %d, logs %q", tb3.errors, runs, tb3.logs)
	}
	// A file that cannot be read is an error, unlike a stray file in testdata.
	tb4 := &fakeTB{name: "TestB"}
	Check(tb4, failing, Seed(1), TestdataDir(dir), ReplayFile(filepath.Join(dir, "missing")))
	if len(tb4.errors) != 1 || !strings.Contains(tb4.errors[0], "cannot replay") {
		t.Errorf("errors %q", tb4.errors)
	}

	// NoReplay skips the saved cases of the test itself.
	runs = 0
	tb5 := &fakeTB{name: "TestA"}
	Check(tb5, func(t *T) { runs++; SliceOf(Int()).Draw(t, "xs") }, Seed(1), TestdataDir(dir), Checks(5))
	if runs != 6 {
		t.Errorf("without NoReplay the property ran %d times, want 6", runs)
	}
	runs = 0
	tb6 := &fakeTB{name: "TestA"}
	Check(tb6, func(t *T) { runs++; SliceOf(Int()).Draw(t, "xs") }, Seed(1), TestdataDir(dir), Checks(5), NoReplay())
	if runs != 5 || len(tb5.errors)+len(tb6.errors) != 0 {
		t.Errorf("with NoReplay the property ran %d times, want 5; errors %q %q", runs, tb5.errors, tb6.errors)
	}
}

func TestReplayFileDiscarded(t *testing.T) {
	defaultFlags(t)
	path := filepath.Join(t.TempDir(), "case")
	if err := os.WriteFile(path, encodeCase(&T{}), 0o644); err != nil {
		t.Fatal(err)
	}
	check := func(t *testing.T, discard Property, want string, opts ...Option) {
		t.Helper()
		tb := &fakeTB{name: t.Name()}
		calls := 0
		Check(tb, func(pt *T) {
			calls++
			if calls == 1 { // Discard the explicit replay, then let the generated case pass.
				discard(pt)
			}
		}, append([]Option{ReplayFile(path), NoReplay(), Seed(1), Checks(1)}, opts...)...)
		if calls != 2 || len(tb.errors) != 0 {
			t.Errorf("property ran %d times, want 2; errors %q", calls, tb.errors)
		}
		want = "[pbt] replayed " + path + ": " + want
		if !slices.Contains(tb.logs, want) || strings.Contains(strings.Join(tb.logs, "\n"), "passes on it") {
			t.Errorf("logs %q, want %q and no passing replay message", tb.logs, want)
		}
	}
	t.Run("Assume", func(t *testing.T) {
		report := filepath.Join(t.TempDir(), "report.jsonl")
		check(t, func(pt *T) { pt.Assume(false) }, "the case was discarded (assumption failed)", ReportJSON(report))
		saved := readReports(t, report)[0].SavedCases
		if len(saved) != 1 || saved[0].Status != "discarded" {
			t.Errorf("saved_cases = %+v, want one discarded case", saved)
		}
	})
	t.Run("Filter", func(t *testing.T) {
		check(t, func(pt *T) {
			Filter(Just(0), func(int) bool { return false }).Draw(pt, "x")
		}, fmt.Sprintf("the case was discarded (Filter(Just(0)): no value satisfied the predicate in %d tries)", maxFilterTries))
	})
	t.Run("Skip", func(t *testing.T) {
		check(t, func(pt *T) { pt.Skip() }, "the case was discarded")
	})
	t.Run("MaxFailures", func(t *testing.T) {
		check(t, func(pt *T) { pt.Skip("expired") }, "the case was discarded (expired)", MaxFailures(2))
	})
}
