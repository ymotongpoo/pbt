// SPDX-FileCopyrightText: 2026 Yoshi Yamaguchi <ymotongpoo@gmail.com>
// SPDX-License-Identifier: Apache-2.0

package pbt

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// deadlineTB is a TB with the Deadline method of *testing.T. fakeTB has no
// such method, so that the other tests keep running without a deadline.
type deadlineTB struct {
	*fakeTB
	deadline time.Time
	ok       bool
}

func (tb *deadlineTB) Deadline() (time.Time, bool) { return tb.deadline, tb.ok }

const (
	deadlineNote   = "the test deadline is near; raise go test -timeout to leave time for shrinking"
	shrinkTimeNote = "ShrinkTime budget expired; raise the time budget with ShrinkTime or -pbt.shrinktime"
)

// slowSum fails slowly on a list whose sum is large. Its shrink needs many
// more candidates than the tests below let it try.
func slowSum(starts *[]time.Time) Property {
	return func(pt *T) {
		*starts = append(*starts, time.Now())
		xs := SliceOfN(IntRange(0, 1000), 20, 20).Draw(pt, "xs")
		time.Sleep(time.Second)
		sum := 0
		for _, x := range xs {
			sum += x
		}
		if sum > 3000 {
			pt.Fatalf("sum %d", sum)
		}
	}
}

func jsonReports(t *testing.T, path string) []jsonReport {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var reports []jsonReport
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var report jsonReport
		if err := json.Unmarshal([]byte(line), &report); err != nil {
			t.Fatal(err, line)
		}
		reports = append(reports, report)
	}
	return reports
}

func savedFiles(t *testing.T, dir, name string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// The deadline falls inside the shrink: pbt starts no candidate after the
// cap, then saves the case and writes both reports. ReportJSON and
// Observations wrap the TB, which must not hide its deadline.
func TestDeadlineCapsShrink(t *testing.T) {
	defaultFlags(t)
	for _, mode := range []string{"plain", "json", "observations"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dir := t.TempDir()
				jsonPath := filepath.Join(dir, "report.jsonl")
				opts := []Option{Seed(1), Sizes(42, 42), TestdataDir(dir), ShrinkTime(time.Hour)}
				switch mode {
				case "json":
					opts = append(opts, ReportJSON(jsonPath))
				case "observations":
					opts = append(opts, Observations(filepath.Join(dir, "observations")))
				}
				start := time.Now()
				tb := &deadlineTB{fakeTB: &fakeTB{name: "capped"}, deadline: start.Add(13 * time.Second), ok: true}
				var starts []time.Time
				Check(tb, slowSum(&starts), opts...)

				// The first case fails after 1 s: 12 s are left, the reserve is
				// 1.2 s and the cap is at 11.8 s. The stability replay starts
				// at 1 s and the candidates at 2 s, 3 s, ..., 11 s.
				cap := start.Add(11800 * time.Millisecond)
				if len(starts) != 12 {
					t.Fatalf("got %d calls, want the failure, its replay and 10 candidates", len(starts))
				}
				for _, at := range starts {
					if !at.Before(cap) {
						t.Fatalf("a case started %s after the start, past the cap", at.Sub(start))
					}
				}
				out := healthOutput(tb.fakeTB)
				for _, want := range []string{
					"property failed after 0 passed checks and 10 shrink steps",
					"saved to ",
					"health: HealthShrink: shrinking stopped after 10 steps: " + deadlineNote + " (IgnoreHealth(HealthShrink) hides it)",
				} {
					if !strings.Contains(out, want) {
						t.Fatalf("missing %q:\n%s", want, out)
					}
				}
				if strings.Contains(out, "ShrinkTime") || len(tb.errors) != 1 {
					t.Fatal(out)
				}
				if files := savedFiles(t, dir, "capped"); len(files) != 1 {
					t.Fatal(files)
				}
				if mode == "json" {
					reports := jsonReports(t, jsonPath)
					want := []jsonHealth{{"HealthShrink", "shrinking stopped after 10 steps: " + deadlineNote}}
					if len(reports) != 1 || reports[0].Status != "failed" || len(reports[0].Failures) != 1 || !slices.Equal(reports[0].Health, want) {
						t.Fatalf("%+v", reports)
					}
				}
			})
		})
	}
}

// Less than the minimal reserve is left when the search finds the failure:
// the stability replay still runs, no candidate does, and the case found is
// saved and reported.
func TestDeadlineNearAtFailure(t *testing.T) {
	defaultFlags(t)
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		jsonPath := filepath.Join(dir, "report.jsonl")
		tb := &deadlineTB{fakeTB: &fakeTB{name: "near"}, deadline: time.Now().Add(1900 * time.Millisecond), ok: true}
		var starts []time.Time
		Check(tb, slowSum(&starts), Seed(1), Sizes(42, 42), TestdataDir(dir), ReportJSON(jsonPath))
		out := healthOutput(tb.fakeTB)
		for _, want := range []string{
			"property failed after 0 passed checks and 0 shrink steps",
			"saved to ",
			"shrinking stopped after 0 steps: " + deadlineNote,
		} {
			if !strings.Contains(out, want) {
				t.Fatalf("missing %q:\n%s", want, out)
			}
		}
		if len(starts) != 2 || len(tb.errors) != 1 || len(savedFiles(t, dir, "near")) != 1 {
			t.Fatal(len(starts), out)
		}
		reports := jsonReports(t, jsonPath)
		if len(reports) != 1 || len(reports[0].Failures) != 1 || len(reports[0].Health) != 1 || !strings.Contains(reports[0].Health[0].Message, deadlineNote) {
			t.Fatalf("%+v", reports)
		}

		// IgnoreHealth hides this note as it hides the note of ShrinkTime.
		tb = &deadlineTB{fakeTB: &fakeTB{name: "near"}, deadline: time.Now().Add(1900 * time.Millisecond), ok: true}
		Check(tb, slowSum(&starts), Seed(1), Sizes(42, 42), NoSave(), NoReplay(), IgnoreHealth(HealthShrink))
		if out := healthOutput(tb.fakeTB); len(tb.errors) != 1 || strings.Contains(out, "health:") || !strings.Contains(out, "0 shrink steps") {
			t.Fatal(out)
		}
	})
}

// A TB without Deadline, one that reports no deadline and one whose deadline
// is far away shrink alike: ShrinkTime is the limit and the reason.
func TestDeadlineAbsentOrFar(t *testing.T) {
	defaultFlags(t)
	synctest.Test(t, func(t *testing.T) {
		run := func(wrap func(*fakeTB) TB) (string, int) {
			tb := &fakeTB{name: "same"}
			var starts []time.Time
			Check(wrap(tb), slowSum(&starts), Seed(1), Sizes(42, 42), NoSave(), NoReplay(), ShrinkTime(5*time.Second))
			if len(tb.errors) != 1 {
				t.Fatal(healthOutput(tb))
			}
			return healthOutput(tb), len(starts)
		}
		plain, calls := run(func(tb *fakeTB) TB { return tb })
		if calls != 7 || !strings.Contains(plain, "shrinking stopped after 5 steps: "+shrinkTimeNote) {
			t.Fatal(calls, plain)
		}
		for name, wrap := range map[string]func(*fakeTB) TB{
			"no deadline":   func(tb *fakeTB) TB { return &deadlineTB{fakeTB: tb} },
			"far deadline":  func(tb *fakeTB) TB { return &deadlineTB{fakeTB: tb, deadline: time.Now().Add(time.Hour), ok: true} },
			"past, ignored": func(tb *fakeTB) TB { return &deadlineTB{fakeTB: tb, deadline: time.Now().Add(-time.Hour)} },
		} {
			if out, n := run(wrap); out != plain || n != calls {
				t.Fatalf("%s: %d calls\n%s\nwant %d calls\n%s", name, n, out, calls, plain)
			}
		}
	})
}

// Every identity shrinks against the cap of the run. A cap computed again
// for the second identity would be later, since the reserve is a share of
// the time left, and would let its shrink run.
func TestDeadlineMultipleFailuresShareCap(t *testing.T) {
	defaultFlags(t)
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		start := time.Now()
		tb := &deadlineTB{fakeTB: &fakeTB{name: "two"}, deadline: start.Add(135 * time.Second), ok: true}
		var starts []time.Time
		Check(tb, func(pt *T) {
			starts = append(starts, time.Now())
			x := IntRange(-1_000_000_000, 1_000_000_000).Draw(pt, "x")
			time.Sleep(5 * time.Second)
			if x > 10 {
				pt.Fatal("positive bug")
			}
			if x < -10 {
				pt.Fatal("negative bug")
			}
		}, Seed(1), Sizes(42, 42), MaxFailures(2), TestdataDir(dir), ShrinkTime(time.Hour))
		out := healthOutput(tb.fakeTB)
		if len(tb.errors) != 2 || len(savedFiles(t, dir, "two")) != 2 {
			t.Fatal(out)
		}
		for i, report := range tb.errors {
			if !strings.Contains(report, deadlineNote) {
				t.Fatalf("failure %d lacks the note:\n%s", i+1, out)
			}
		}
		if !strings.Contains(tb.errors[1], "failure 2 of 2: property failed after 3 passed checks and 0 shrink steps") ||
			strings.Contains(tb.errors[0], " 0 shrink steps") {
			t.Fatal(out)
		}
		// The search takes seven cases, 35 s: 100 s are left, the reserve is
		// 10 s and the cap is at 125 s. The first identity shrinks until
		// then. The stability replay of the second identity runs from 125 s
		// to 130 s, and a cap computed again at 125 s would be at 134 s.
		late := 0
		for _, at := range starts {
			if at.Sub(start) >= 125*time.Second {
				late++
			}
		}
		if late != 1 || len(starts) != 26 || starts[len(starts)-1].Sub(start) != 125*time.Second {
			t.Fatalf("%d cases started after the cap, the last at %s:\n%s", late, starts[len(starts)-1].Sub(start), out)
		}
	})
}

func TestDeadlineCapsWitnessShrink(t *testing.T) {
	defaultFlags(t)
	synctest.Test(t, func(t *testing.T) {
		run := func(tb TB) int {
			calls := 0
			CheckExists(tb, func(pt *T) {
				calls++
				SliceOfN(IntRange(0, 1000), 20, 20).Draw(pt, "xs")
				time.Sleep(time.Second)
			}, Seed(1), Sizes(42, 42), ShrinkTime(time.Hour))
			return calls
		}
		free := &fakeTB{name: "witness"}
		if calls := run(free); calls < 3 || len(free.errors) != 0 {
			t.Fatal(calls, healthOutput(free))
		}
		tb := &deadlineTB{fakeTB: &fakeTB{name: "witness"}, deadline: time.Now().Add(4500 * time.Millisecond), ok: true}
		// The witness arrives after 1 s: the reserve is 1 s and the cap is
		// at 3.5 s, so candidates start at 1 s, 2 s and 3 s.
		calls := run(tb)
		out := healthOutput(tb.fakeTB)
		if calls != 4 || len(tb.errors) != 0 || !strings.Contains(out, "witness found after 0 rejected cases and 3 shrink steps") || strings.Contains(out, "health:") {
			t.Fatal(calls, out)
		}
	})
}

func nearDeadlineTB(name string) *deadlineTB {
	// Less than the minimal reserve is left, so the cap has passed.
	return &deadlineTB{fakeTB: &fakeTB{name: name}, deadline: time.Now().Add(500 * time.Millisecond), ok: true}
}

func TestDeadlineSkipsCausality(t *testing.T) {
	defaultFlags(t)
	const header = "causality (8 continuations per prefix, seed 0x1):"
	const skipped = "[pbt]   skipped: the test deadline is near"
	check := func(out string) {
		t.Helper()
		lines := strings.Split(out, "\n")
		i := slices.IndexFunc(lines, func(line string) bool { return strings.Contains(line, header) })
		if i < 0 || i+1 >= len(lines) || lines[i+1] != skipped {
			t.Fatalf("want the header and the skipped line:\n%s", out)
		}
		if strings.Contains(out, "steps are generated commands") || strings.Contains(out, "fail with the same identity") {
			t.Fatalf("partial analysis reported:\n%s", out)
		}
	}
	dir := t.TempDir()
	calls := 0
	prop := func(pt *T) { calls++; causalCounter()(pt) }
	opts := []Option{Seed(1), Causality(8), Checks(1000), TestdataDir(dir), ShrinkTime(0)}

	tb := nearDeadlineTB("skip")
	Check(tb, prop, opts...)
	if len(tb.errors) != 1 || !strings.Contains(tb.errors[0], "property failed after") {
		t.Fatal(healthOutput(tb.fakeTB))
	}
	check(tb.errors[0])

	// The replay of the saved case: the stability replay and nothing else.
	calls = 0
	tb = nearDeadlineTB("skip")
	Check(tb, prop, opts...)
	if calls != 2 || len(tb.errors) != 1 || !strings.Contains(tb.errors[0], "still fails") {
		t.Fatal(calls, healthOutput(tb.fakeTB))
	}
	check(tb.errors[0])

	// The same holds with MaxFailures, which takes another path.
	calls = 0
	tb = nearDeadlineTB("skip")
	Check(tb, prop, append(opts, MaxFailures(2))...)
	if calls != 2 || len(tb.errors) != 1 || !strings.Contains(tb.errors[0], "still fails") {
		t.Fatal(calls, healthOutput(tb.fakeTB))
	}
	check(tb.errors[0])
}

// The reasons that cost no execution keep their lines and come first.
func TestDeadlineKeepsOtherCausalitySkips(t *testing.T) {
	defaultFlags(t)
	tb := nearDeadlineTB("draws")
	Check(tb, func(pt *T) {
		Int().Draw(pt, "x")
		pt.Fatal("bad")
	}, Seed(1), Causality(8), NoSave(), NoReplay())
	out := healthOutput(tb.fakeTB)
	if !strings.Contains(out, "skipped: no sequential command steps") || strings.Contains(out, "skipped: the test deadline") {
		t.Fatal(out)
	}
}

// The cap passes between two prefixes: the analysis stops there and the
// report drops the rates it has measured.
func TestDeadlineStopsCausalityBetweenPrefixes(t *testing.T) {
	defaultFlags(t)
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		start := time.Now()
		tb := &deadlineTB{fakeTB: &fakeTB{name: "between"}, deadline: start.Add(7 * time.Second), ok: true}
		Check(tb, func(pt *T) {
			calls++
			Commands(nil, func() CommandGen { return Just(Command{Name: "Nop"}) }, Length(8, 8)).Draw(pt, "program")
			time.Sleep(time.Second)
			pt.Fatal("bad")
		}, Seed(1), Causality(1), NoSave(), NoReplay())
		// The failure takes 1 s: 6 s are left and the cap is at 6 s. The
		// replay ends at 2 s and the prefixes start at 2 s, 3 s, 4 s and 5 s.
		out := healthOutput(tb.fakeTB)
		if calls != 6 || !strings.Contains(out, "causality (1 continuations per prefix, seed 0x1):\n[pbt]   skipped: the test deadline is near") ||
			strings.Contains(out, "fail with the same identity") || !strings.Contains(out, "0 shrink steps") {
			t.Fatal(calls, out)
		}
	})
}

func TestDeadlineReserve(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, c := range []struct{ left, reserve time.Duration }{
			{500 * time.Millisecond, time.Second},
			{5 * time.Second, time.Second},
			{10 * time.Second, time.Second},
			{30 * time.Second, 3 * time.Second},
			{100 * time.Second, 10 * time.Second},
			{10 * time.Minute, 10 * time.Second},
		} {
			deadline := time.Now().Add(c.left)
			r := &runner{deadline: deadline, hasDeadline: true}
			r.setShrinkCap()
			if got := deadline.Sub(r.shrinkCap); !r.hasCap || got != c.reserve {
				t.Fatalf("%s left: reserve %s, want %s", c.left, got, c.reserve)
			}
			if passed := r.capPassed(); passed != (c.left <= c.reserve) {
				t.Fatalf("%s left: cap passed = %t", c.left, passed)
			}
			// The cap belongs to the run: a later call keeps it.
			time.Sleep(c.left / 2)
			old := r.shrinkCap
			if r.setShrinkCap(); r.shrinkCap != old {
				t.Fatalf("%s left: the cap moved", c.left)
			}
		}
		r := &runner{}
		if r.setShrinkCap(); r.hasCap || r.capPassed() {
			t.Fatal("a cap without a deadline")
		}
	})
}

// *testing.T has the method that Check looks for.
func TestDeadlineOfTestingT(t *testing.T) {
	clearSuiteEnv(t) // a budget for the whole module would end the run of the sleeping cases
	want, wantOK := t.Deadline()
	if got, ok := testDeadline(t); ok != wantOK || !got.Equal(want) {
		t.Fatal(got, ok)
	}
	if _, ok := testDeadline(&fakeTB{}); ok {
		t.Fatal("fakeTB has no deadline")
	}
	// Inside a bubble, Deadline panics: Check then runs without a cap.
	synctest.Test(t, func(t *testing.T) {
		if _, ok := testDeadline(t); ok {
			t.Fatal("a deadline inside a bubble")
		}
		calls := 0
		Check(t, func(pt *T) { calls++; time.Sleep(time.Hour) }, Seed(1), Checks(3), NoSave(), NoReplay())
		if calls != 3 {
			t.Fatal(calls)
		}
		CheckExists(t, func(pt *T) { time.Sleep(time.Hour) }, Seed(1), NoReplay())
	})
}
