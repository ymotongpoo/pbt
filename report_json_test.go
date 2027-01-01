// SPDX-FileCopyrightText: 2026 Yoshi Yamaguchi <ymotongpoo@gmail.com>
// SPDX-License-Identifier: Apache-2.0

package pbt

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func readReports(t *testing.T, path string) []jsonReport {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var reports []jsonReport
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var report jsonReport
		if err := json.Unmarshal([]byte(line), &report); err != nil {
			t.Fatal(err, string(data))
		}
		if report.Schema != reportSchema {
			t.Fatal(report.Schema)
		}
		reports = append(reports, report)
	}
	return reports
}
func TestReportJSONOutcomes(t *testing.T) {
	defaultFlags(t)
	for _, mode := range []string{"passed", "failed", "gave_up", "no_witness", "witness", "error", "replay_error", "health", "coverage"} {
		t.Run(mode, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "report.jsonl")
			tb := &fakeTB{name: t.Name()}
			opts := []Option{ReportJSON(path), NoSave(), NoReplay(), Seed(1), Checks(3), ShrinkTime(0)}
			prop := Property(func(pt *T) { Just(12).Draw(pt, "value") })
			want := mode
			switch mode {
			case "failed", "no_witness":
				prop = func(pt *T) { Just(12).Draw(pt, "value"); pt.Error("broken") }
			case "gave_up":
				prop = func(pt *T) { pt.Skip("discard") }
			case "error":
				opts = append(opts, Checks(0))
			case "replay_error":
				opts = append(opts, ReplayFile(filepath.Join(t.TempDir(), "missing")))
				want = "error"
			case "witness":
				want = "passed"
			case "health":
				i := 0
				prop = func(pt *T) {
					i++
					if i <= 25 {
						pt.Skip("discard")
					}
				}
				opts = append(opts, CheckHealth(HealthFilter))
				want = "failed"
			case "coverage":
				prop = func(pt *T) { pt.Cover(false, 100, "required") }
				opts = append(opts, CheckCoverage())
				want = "failed"
			}
			if mode == "witness" || mode == "no_witness" {
				CheckExists(tb, prop, opts...)
			} else {
				Check(tb, prop, opts...)
			}
			reports := readReports(t, path)
			if len(reports) != 1 {
				t.Fatal(reports)
			}
			r := reports[0]
			if r.Status != want || r.Test != tb.Name() || r.Seed != "0x1" {
				t.Fatalf("%+v", r)
			}
			if mode == "replay_error" {
				if len(r.SavedCases) != 1 || r.SavedCases[0].Source != "replay" || r.SavedCases[0].Status != "invalid" || r.SavedCases[0].Error == "" {
					t.Fatal(r.SavedCases)
				}
			} else if r.SavedCases == nil || len(r.SavedCases) != 0 {
				t.Fatalf("saved_cases = %v, want an empty array", r.SavedCases)
			}
			if mode == "passed" && r.Passed != 3 {
				t.Fatal(r.Passed)
			}
			if mode == "no_witness" && (r.Rejected != 3 || r.Passed != 0) {
				t.Fatal(r)
			}
			if mode == "gave_up" && r.Discards != 31 {
				t.Fatal(r.Discards)
			}
			if mode == "health" && (len(r.Health) != 1 || r.Health[0].Kind != "HealthFilter") {
				t.Fatal(r.Health)
			}
			if mode == "witness" && (r.Witness == nil || r.Witness.Draws[0].Value != "12" || r.Passed != 1) {
				t.Fatal(r)
			}
			if mode == "failed" && (len(r.Failures) != 1 || r.Failures[0].Identity == "" || r.Failures[0].Draws[0].Value != "12") {
				t.Fatal(r)
			}
		})
	}
}
func TestReportJSONStatisticsAndBudget(t *testing.T) {
	defaultFlags(t)
	synctest.Test(t, func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "report.jsonl")
		Check(&fakeTB{name: t.Name()}, func(pt *T) {
			pt.Classify(true, "class")
			pt.Collect("label")
			pt.Aggregate("a", "a", "b")
			pt.Measure("length", 2)
			pt.Measure("infinity", math.Inf(1))
			pt.Cover(true, 50, "half")
			pt.Maximize("score", 7)
			time.Sleep(time.Second)
		}, ReportJSON(path), Seed(1), NoSave(), NoReplay(), Checks(100), Budget(2*time.Second))
		r := readReports(t, path)[0]
		s := r.Statistics
		if !r.BudgetEnded || r.Passed != 2 || r.Durations.Search != 2 || r.Durations.Total < 2 {
			t.Fatal(r)
		}
		if s.Labels["class"] != 2 || s.Labels["label"] != 2 || s.Classes["a"] != 4 || s.Samples != 6 || s.Measures["length"].Mean != float64(2) || s.Measures["infinity"].Max != "+Inf" || s.Covers["half"].Verdict != "undecided" {
			t.Fatal(s)
		}
		if len(r.Objectives) != 1 || r.Objectives[0].Best != float64(7) {
			t.Fatal(r.Objectives)
		}
	})
}

func setReportFlag(t *testing.T, flag *int, value int) {
	t.Helper()
	old := *flag
	*flag = value
	t.Cleanup(func() { *flag = old })
}

// suiteVariables lists the environment variables that pbt reads, in the
// order in which it reports an invalid value.
var suiteVariables = []string{
	"PBT_CHECKS", "PBT_SEED", "PBT_BUDGET", "PBT_STARTSIZE", "PBT_MAXSIZE",
	"PBT_SEARCHSTEPS", "PBT_SHRINKTIME", "PBT_FAILURES", "PBT_NOSAVE", "PBT_V",
}

// clearSuiteEnv unsets the variables that pbt reads until the test ends, so
// that the shell of a developer does not change the result. A test that
// gives a flag variable a value needs it: a variable wins over a flag that
// the command line did not set.
func clearSuiteEnv(t *testing.T) {
	t.Helper()
	for _, name := range suiteVariables {
		t.Setenv(name, "") // registers the cleanup that restores the variable
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
}

// setSearchFlags gives the flags that the reproduce command can carry
// known values, so that flags passed to go test do not change the result.
// It clears the variables of pbt for the same reason.
func setSearchFlags(t *testing.T, checks, startSize, maxSize, search, failures int) {
	t.Helper()
	clearSuiteEnv(t)
	setReportFlag(t, flagChecks, checks)
	setReportFlag(t, flagStartSize, startSize)
	setReportFlag(t, flagMaxSize, maxSize)
	setReportFlag(t, flagSearch, search)
	setReportFlag(t, flagFailures, failures)
}

// defaultFlags gives tests that assert on what a run logs or finds the
// built-in defaults for all ten suite settings. setSearchFlags also clears
// the corresponding environment variables until the test ends.
func defaultFlags(t *testing.T) {
	t.Helper()
	setSearchFlags(t, defaultChecks, defaultStartSize, defaultMaxSize, defaultSearchSteps, 1)
	setFlagVar(t, flagSeed, 0)
	setFlagVar(t, flagBudget, 0)
	setFlagVar(t, flagShrinkTime, defaultShrink)
	setFlagVar(t, flagNoSave, false)
	setFlagVar(t, flagV, false)
}

func TestShellQuote(t *testing.T) {
	if got, want := shellQuote("pbt's cases"), `'pbt'"'"'s cases'`; got != want {
		t.Fatalf("shellQuote = %s, want %s", got, want)
	}
}

func TestReproduceChecks(t *testing.T) {
	defaultFlags(t)
	*flagChecks = 20000
	path := filepath.Join(t.TempDir(), "report.jsonl")
	tb := &fakeTB{name: "TestRare/a+b"}
	prop := func(pt *T) {
		if n := IntRange(0, 3000).Draw(pt, "n"); n == 1234 {
			pt.Fatalf("hit %d", n)
		}
	}
	Check(tb, prop, Seed(1), NoSave(), NoReplay(), ReportJSON(path), Verbose())
	report := readReports(t, path)[0]
	if report.Passed < defaultChecks || len(report.Failures) != 1 || len(tb.errors) != 1 {
		t.Fatalf("wanted a failure past the default check count: %+v", report)
	}
	const prefix = `go test -run '^TestRare$/^a\+b$'`
	const want = prefix + " -pbt.seed=0x1 -pbt.checks=20000"
	command := report.Failures[0].Reproduce
	if command != want || !slices.Contains(strings.Split(tb.errors[0], "\n"), "[pbt] reproduce: "+want) {
		t.Fatalf("want %s\nJSON: %s\ntext: %s", want, command, tb.errors[0])
	}
	if !slices.Contains(tb.logs, "[pbt] start: reproduce with "+command) {
		t.Fatalf("start line lacks %q: %q", command, tb.logs)
	}
	var seed uint64
	var checks int
	if _, err := fmt.Sscanf(strings.TrimPrefix(command, prefix), " -pbt.seed=0x%x -pbt.checks=%d", &seed, &checks); err != nil {
		t.Fatal(err)
	}
	*flagChecks = defaultChecks
	replay := &fakeTB{name: tb.name}
	Check(replay, prop, Seed(seed), Checks(checks), NoSave(), NoReplay(), ReportJSON(path))
	again := readReports(t, path)[1]
	if again.Passed != report.Passed || len(again.Failures) != 1 || !slices.Equal(again.Failures[0].Messages, []string{"hit 1234"}) {
		t.Fatal(again)
	}
}

func TestReproduceSizeAndSearchFlags(t *testing.T) {
	setSearchFlags(t, 250, 5, 60, 234, 1)
	setFlagVar(t, flagBudget, 0)
	for _, tc := range []struct {
		name string
		opts []Option
		want string
	}{
		{"flags", nil, " -pbt.checks=250 -pbt.startsize=5 -pbt.maxsize=60 -pbt.searchsteps=234"},
		{"failures", []Option{MaxFailures(3)}, " -pbt.checks=250 -pbt.startsize=5 -pbt.maxsize=60 -pbt.searchsteps=234 -pbt.failures=3"},
		{"checks option", []Option{Checks(7), MaxFailures(3)}, " -pbt.startsize=5 -pbt.maxsize=60 -pbt.searchsteps=234 -pbt.failures=3"},
		{"overrides", []Option{Sizes(2, 50), SearchSteps(12)}, " -pbt.checks=250"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tb := &fakeTB{name: "TestSize"}
			opts := []Option{Seed(42), NoSave(), NoReplay()}
			Check(tb, func(pt *T) { pt.Fatal("fail") }, append(opts, tc.opts...)...)
			want := "[pbt] reproduce: go test -run '^TestSize$' -pbt.seed=0x2a" + tc.want
			if len(tb.errors) != 1 || !slices.Contains(strings.Split(tb.errors[0], "\n"), want) {
				t.Fatalf("want %s\ngot %v", want, tb.errors)
			}
		})
	}
}

func TestReportJSONMultipleSavedAndReplay(t *testing.T) {
	defaultFlags(t)
	*flagMaxSize = 60
	path := filepath.Join(t.TempDir(), "report.jsonl")
	dir := filepath.Join(t.TempDir(), "pbt's cases")
	tb := &fakeTB{name: t.Name()}
	prop := func(pt *T) {
		x := IntRange(0, 10).Draw(pt, "x")
		if x < 5 {
			pt.Error("low")
		} else {
			pt.Error("high")
		}
	}
	opts := []Option{ReportJSON(path), TestdataDir(dir), Seed(1), Checks(100), MaxFailures(2)}
	Check(tb, prop, opts...)
	first := readReports(t, path)[0]
	if len(first.Failures) != 2 || len(tb.errors) != 2 {
		t.Fatal(first, tb.errors)
	}
	var saved []jsonSavedCase
	prefix := "go test -run '^" + t.Name() + "$'"
	for i, f := range first.Failures {
		if _, err := os.Stat(f.SavedPath); err != nil {
			t.Fatal(err)
		}
		if f.Reproduce != prefix+" -pbt.replay="+shellQuote(f.SavedPath)+" -pbt.failures=2" || f.Headline == "" || len(f.Draws) != 1 {
			t.Fatal(f)
		}
		want := "[pbt] reproduce: " + prefix + " -pbt.seed=0x1 -pbt.maxsize=60 -pbt.failures=2"
		if !slices.Contains(strings.Split(tb.errors[i], "\n"), want) {
			t.Fatalf("want %s\ngot %s", want, tb.errors[i])
		}
		saved = append(saved, jsonSavedCase{Path: f.SavedPath, Source: "testdata", Status: "fails", Identity: f.Identity})
	}
	slices.SortFunc(saved, func(a, b jsonSavedCase) int { return strings.Compare(a.Path, b.Path) })
	tb.errors = nil
	Check(tb, prop, opts...)
	second := readReports(t, path)[1]
	if len(second.Failures) != 2 || len(tb.errors) != 2 || second.Passed != 0 || second.Rejected != 0 {
		t.Fatal(second, tb.errors)
	}
	if !slices.Equal(second.SavedCases, saved) {
		t.Fatalf("saved_cases = %+v, want %+v", second.SavedCases, saved)
	}
	for i, f := range second.Failures {
		want := prefix + " -pbt.replay=" + shellQuote(saved[i].Path) + " -pbt.failures=2"
		if f.Reproduce != want || !slices.Contains(strings.Split(tb.errors[i], "\n"), "[pbt] reproduce: "+want) {
			t.Fatalf("want %s\nJSON: %s\ntext: %s", want, f.Reproduce, tb.errors[i])
		}
	}

	Check(tb, prop, append(opts, MaxFailures(1))...)
	third := readReports(t, path)[2]
	if want := []jsonSavedCase{saved[0], {Path: saved[1].Path, Source: "testdata", Status: "not_replayed"}}; !slices.Equal(third.SavedCases, want) {
		t.Fatalf("saved_cases = %+v, want %+v", third.SavedCases, want)
	}
	if len(third.Failures) != 1 || third.Failures[0].Identity != saved[0].Identity {
		t.Fatal(third.Failures)
	}

	later := filepath.Join(dir, t.Name(), "zz-later")
	if err := os.WriteFile(later, []byte("corrupt"), 0o644); err != nil {
		t.Fatal(err)
	}
	explicit := filepath.Dir(saved[1].Path) + string(filepath.Separator) + "." + string(filepath.Separator) + filepath.Base(saved[1].Path)
	for _, limit := range []int{1, 2} {
		tb := &fakeTB{name: t.Name()}
		calls := 0
		report := filepath.Join(t.TempDir(), "report.jsonl")
		Check(tb, func(pt *T) { calls++; prop(pt) }, append(opts, ReportJSON(report), ReplayFile(explicit), MaxFailures(limit))...)
		r := readReports(t, report)[0]
		want := []jsonSavedCase{
			{Path: explicit, Source: "replay", Status: "fails", Identity: saved[1].Identity},
			{Path: saved[0].Path, Source: "testdata", Status: "not_replayed"},
			{Path: later, Source: "testdata", Status: "not_replayed"},
		}
		if limit == 2 {
			want[1] = saved[0]
		}
		if !slices.Equal(r.SavedCases, want) || len(r.Failures) != limit || calls != 2*limit {
			t.Fatalf("limit %d: saved_cases = %+v, want %+v; failures = %d, calls = %d", limit, r.SavedCases, want, len(r.Failures), calls)
		}
	}
}

func TestReportJSONPassingSavedCase(t *testing.T) {
	defaultFlags(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "report.jsonl")
	prop := func(pt *T) { Just(12).Draw(pt, "x") }
	opts := []Option{TestdataDir(dir), ReportJSON(path), Seed(1), Checks(1), ShrinkTime(0)}
	Check(&fakeTB{name: t.Name()}, func(pt *T) { prop(pt); pt.Fatal("broken") }, opts...)
	first := readReports(t, path)[0]
	if len(first.Failures) != 1 || first.Failures[0].SavedPath == "" {
		t.Fatalf("expected a saved counterexample, got %+v", first.Failures)
	}
	saved := first.Failures[0].SavedPath
	wantLog := "[pbt] saved counterexample " + saved + " passes; go test replays it until the file is deleted"
	for _, tc := range []struct {
		name string
		opts []Option
		logs int
	}{
		{"quiet", nil, 0},
		{"verbose", []Option{Verbose()}, 1},
		{"verbose_multiple", []Option{Verbose(), MaxFailures(2)}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tb := &fakeTB{name: first.Test}
			report := filepath.Join(t.TempDir(), "report.jsonl")
			runOpts := append(append([]Option(nil), opts...), ReportJSON(report))
			Check(tb, prop, append(runOpts, tc.opts...)...)
			r := readReports(t, report)[0]
			want := []jsonSavedCase{{Path: saved, Source: "testdata", Status: "passes"}}
			if r.Status != "passed" || !slices.Equal(r.SavedCases, want) || strings.Count(strings.Join(tb.logs, "\n"), wantLog) != tc.logs {
				t.Fatalf("saved_cases = %+v, want %+v; status = %q; logs = %q", r.SavedCases, want, r.Status, tb.logs)
			}
		})
	}

	tb := &fakeTB{name: first.Test}
	calls := 0
	Check(tb, func(pt *T) { calls++; prop(pt) }, append(opts, ReplayFile(saved))...)
	r := readReports(t, path)[1]
	if want := []jsonSavedCase{{Path: saved, Source: "replay", Status: "passes"}}; !slices.Equal(r.SavedCases, want) || calls != 2 {
		t.Fatalf("saved_cases = %+v, want %+v; calls = %d, want 2", r.SavedCases, want, calls)
	}
	Check(tb, prop, append(opts, NoReplay())...)
	CheckExists(tb, prop, append(opts, ReplayFile(saved))...)
	for _, r := range readReports(t, path)[2:] {
		if r.SavedCases == nil || len(r.SavedCases) != 0 {
			t.Fatalf("%s: saved_cases = %v, want an empty array", r.Kind, r.SavedCases)
		}
	}
}

func TestReportJSONInvalidSavedCase(t *testing.T) {
	dir := t.TempDir()
	caseDir := filepath.Join(dir, t.Name())
	if err := os.Mkdir(caseDir, 0o755); err != nil {
		t.Fatal(err)
	}
	saved := filepath.Join(caseDir, "corrupt")
	if err := os.WriteFile(saved, []byte("corrupt"), 0o644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "report.jsonl")
	Check(&fakeTB{name: t.Name()}, func(*T) {}, TestdataDir(dir), ReportJSON(path), Seed(1), Checks(1))
	r := readReports(t, path)[0]
	want := []jsonSavedCase{{Path: saved, Source: "testdata", Status: "invalid", Error: fmt.Sprintf("missing header %q", persistHeader)}}
	if r.Status != "passed" || !slices.Equal(r.SavedCases, want) {
		t.Fatalf("saved_cases = %+v, want %+v; status = %q", r.SavedCases, want, r.Status)
	}
}

func TestReportJSONStaleAndDiscardedSavedCase(t *testing.T) {
	dir, saved := savedStaleFixture(t)
	for _, tc := range []struct {
		name, runStatus, caseStatus string
		opts                        []Option
		health                      bool
	}{
		{"warn", "passed", "passes", nil, true},
		{"ignore", "passed", "passes", []Option{IgnoreHealth(HealthStale)}, false},
		{"upgrade", "failed", "passes", []Option{CheckHealth(HealthStale)}, true},
		{"discarded", "passed", "discarded", []Option{MaxFailures(2)}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "report.jsonl")
			opts := []Option{TestdataDir(dir), ReportJSON(path), Seed(1), Checks(1)}
			calls := 0
			fixed := staleProperty(1, false)
			Check(&fakeTB{name: "stale"}, func(pt *T) {
				calls++
				pt.Assume(tc.caseStatus != "discarded" || calls > 1)
				fixed(pt)
			}, append(opts, tc.opts...)...)
			r := readReports(t, path)[0]
			want := []jsonSavedCase{{Path: saved, Source: "testdata", Status: tc.caseStatus, Stale: true}}
			if r.Status != tc.runStatus || !slices.Equal(r.SavedCases, want) {
				t.Fatalf("saved_cases = %+v, want %+v; status = %q, want %q", r.SavedCases, want, r.Status, tc.runStatus)
			}
			if got := slices.ContainsFunc(r.Health, func(n jsonHealth) bool { return n.Kind == "HealthStale" }); got != tc.health {
				t.Fatalf("health = %+v, want HealthStale present = %v", r.Health, tc.health)
			}
		})
	}
}
func TestReportJSONConcurrentAppend(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.jsonl")
	t.Run("parallel", func(t *testing.T) {
		for i := range 24 {
			t.Run(fmt.Sprint(i), func(t *testing.T) {
				t.Parallel()
				for range 3 {
					Check(t, func(pt *T) { Int().Draw(pt, "x") }, ReportJSON(path), NoReplay(), NoSave(), Seed(1), Checks(2))
				}
			})
		}
	})
	if got := len(readReports(t, path)); got != 72 {
		t.Fatal(got)
	}
}
func TestReportJSONWriteErrorAndDisabled(t *testing.T) {
	defaultFlags(t)
	tb := &fakeTB{}
	Check(tb, func(pt *T) {}, ReportJSON(t.TempDir()), Seed(1), NoSave(), NoReplay(), Checks(1))
	if len(tb.errors) != 1 || !strings.Contains(tb.errors[0], "cannot write JSON report") {
		t.Fatal(tb)
	}
	var draws [2][]int
	var logs [2][]string
	for i := range draws {
		tb := &fakeTB{name: "same"}
		opts := []Option{Seed(1), Checks(20), NoSave(), NoReplay(), Verbose()}
		if i == 1 {
			opts = append(opts, ReportJSON(filepath.Join(t.TempDir(), "report.jsonl")))
		}
		Check(tb, func(pt *T) { draws[i] = append(draws[i], Int().Draw(pt, "x")) }, opts...)
		logs[i] = tb.logs
	}
	if !slices.Equal(draws[0], draws[1]) || !slices.Equal(logs[0], logs[1]) {
		t.Fatal("reporting changed random choices or text output")
	}
	old := *flagJSON
	t.Cleanup(func() { *flagJSON = old })
	*flagJSON = "flag.jsonl"
	cfg, err := newConfig([]Option{ReportJSON("")})
	if err != nil || cfg.reportJSON != "" {
		t.Fatal(cfg, err)
	}
}

func TestReportJSONDrawLimitsAndFlagError(t *testing.T) {
	defaultFlags(t)
	path := filepath.Join(t.TempDir(), "report.jsonl")
	g := Custom("nested", func(pt *T) string { Just("inner").Draw(pt, "child"); return "abcdef" })
	Check(&fakeTB{name: t.Name()}, func(pt *T) { g.Draw(pt, "value"); Just("second").Draw(pt, "value"); pt.Error("failure") },
		ReportJSON(path), Seed(1), NoSave(), NoReplay(), ShrinkTime(0), ReportDepth(0), ReportLimit(3))
	r := readReports(t, path)[0]
	if len(r.Failures[0].Draws) != 2 || !strings.Contains(r.Failures[0].Draws[0].Value, "more characters") {
		t.Fatal(r.Failures)
	}
	old := *flagCheckHealth
	t.Cleanup(func() { *flagCheckHealth = old })
	*flagCheckHealth = "invalid"
	Check(&fakeTB{}, func(pt *T) { t.Fatal("invalid config ran property") }, ReportJSON(path))
	r = readReports(t, path)[1]
	if r.Status != "error" {
		t.Fatal(r)
	}
}

func reportedFailure(t *testing.T, prop Property, opts ...Option) (jsonCase, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "report.jsonl")
	tb := &fakeTB{name: t.Name()}
	Check(tb, prop, append([]Option{ReportJSON(path), Seed(1), NoSave(), NoReplay(), Checks(1), Budget(0), ShrinkTime(0)}, opts...)...)
	reports := readReports(t, path)
	if len(reports) != 1 || reports[0].Status != "failed" || len(reports[0].Failures) != 1 || len(tb.errors) != 1 {
		t.Fatalf("expected one failure, got %+v and %q", reports, tb.errors)
	}
	if !slices.Equal(reports[0].Errors, tb.errors) {
		t.Fatalf("JSON errors %q differ from text report %q", reports[0].Errors, tb.errors)
	}
	return reports[0].Failures[0], tb.errors[0]
}

func TestReportJSONMessagesAndLogs(t *testing.T) {
	f, report := reportedFailure(t, func(pt *T) {
		pt.Logf("log %d", 1)
		pt.OnFail(func() { pt.Logf("callback %d", 2) })
		pt.Error("first error")
		pt.Fatalf("fatal %d", 3)
	}, ReportLimit(1))
	if !slices.Equal(f.Messages, []string{"first error", "fatal 3"}) ||
		!slices.Equal(f.Logs, []string{"log 1", "callback 2"}) || f.Panic != nil || f.Stateful != nil {
		t.Fatalf("unexpected case %+v", f)
	}
	if strings.Count(report, "[pbt] log: callback 2") != 1 {
		t.Fatal(report)
	}
}

type reportPanicValue struct{ calls int }

func (v *reportPanicValue) String() string {
	v.calls++
	return fmt.Sprintf("property panic %d", v.calls)
}

func TestReportJSONPropertyPanic(t *testing.T) {
	f, report := reportedFailure(t, func(*T) { panic(&reportPanicValue{}) })
	if f.Panic == nil || f.Panic.Value != "property panic 1" || !strings.Contains(report, "[pbt] panic: property panic 1\n") || f.Stateful != nil ||
		f.Messages == nil || len(f.Messages) != 0 || f.Logs == nil || len(f.Logs) != 0 {
		t.Fatalf("unexpected case %+v", f)
	}
	if !slices.ContainsFunc(f.Panic.Frames, func(frame string) bool {
		return strings.Contains(frame, "report_json_test.go:") && strings.Contains(report, "[pbt]   "+frame)
	}) {
		t.Fatalf("expected a test frame in both reports, got %q and %q", f.Panic.Frames, report)
	}
}

func TestReportJSONSequentialPanic(t *testing.T) {
	f, report := reportedFailure(t, func(pt *T) {
		boom := Just(Command{Name: "boom", Run: func(Env) any { panic("exploded") }})
		Commands(nil, func() CommandGen { return boom }, Length(1, 1)).Draw(pt, "cmds").RunSequential(pt)
	})
	s := f.Stateful
	if s == nil || s.Mode != "sequential" || s.Failure != "panic" || s.Branch != 0 || s.Step != 1 ||
		s.Command != "boom()" || s.Error != "exploded" || s.ModelState != nil || s.Branches == nil || len(s.Branches) != 0 || len(s.History) != 1 {
		t.Fatalf("unexpected stateful failure %+v", s)
	}
	h := s.History[0]
	if h.Step != 1 || h.Var != "var1" || h.Call != "boom()" || h.Result != "" || h.Panic == nil || *h.Panic != "exploded" {
		t.Fatalf("unexpected history %+v", h)
	}
	if !strings.Contains(report, "[pbt] log:   1. boom() panicked: exploded\n[pbt] error: step 1: boom() panicked: exploded") {
		t.Fatal(report)
	}
}

func TestReportJSONExecutionPrecondition(t *testing.T) {
	f, _ := reportedFailure(t, func(pt *T) {
		executing := false
		guard := Just(Command{Name: "guard", Pre: func() bool { return !executing }})
		p := Commands(nil, func() CommandGen { return guard }, Length(1, 1)).Draw(pt, "cmds")
		executing = true
		p.RunSequential(pt)
	})
	s := f.Stateful
	if s == nil || s.Mode != "sequential" || s.Failure != "precondition" || s.Branch != 0 || s.Step != 1 ||
		s.Command != "guard()" || s.Error != "precondition of guard() does not hold at execution time" ||
		s.History == nil || len(s.History) != 0 {
		t.Fatalf("unexpected stateful failure %+v", s)
	}
}

func TestReportJSONParallelNoInterleaving(t *testing.T) {
	f, report := reportedFailure(t, func(pt *T) {
		var counter atomic.Int64
		var loaded sync.WaitGroup
		loaded.Add(2)
		count := int64(0)
		inc := Command{Name: "inc", Run: func(Env) any {
			n := counter.Load()
			// Both branches read before either can write.
			loaded.Done()
			loaded.Wait()
			counter.Store(n + 1)
			return n + 1
		}, Next: func(Var) { count++ }, Post: func(_ Env, result any) error {
			if result != count+1 {
				return errors.New("lost update")
			}
			return nil
		}}
		prefix := inc
		prefix.Run = func(Env) any { return counter.Add(1) }
		ParallelProgram{
			model:  model{init: func() { count = 0 }, show: []func() any{func() any { return count }}},
			prefix: []Step{{Command: prefix, Result: Var{id: 1}}},
			branches: [][]Step{
				{{Command: inc, Result: Var{id: 2}}},
				{{Command: inc, Result: Var{id: 3}}},
			},
		}.RunParallel(pt)
	})
	s := f.Stateful
	if s == nil || s.Mode != "parallel" || s.Failure != "no_interleaving" || s.Branch != 0 || s.Step != 0 || s.Command != "" ||
		s.Error != "no interleaving of the 2 branches satisfies the postconditions" || s.ModelState == nil || *s.ModelState != "1" ||
		!slices.Equal(s.History, []jsonHistory{{Step: 1, Var: "var1", Call: "inc()", Result: "1"}}) || len(s.Branches) != 2 {
		t.Fatalf("unexpected stateful failure %+v", s)
	}
	for i, branch := range s.Branches {
		want := []jsonHistory{{Step: 1, Var: fmt.Sprintf("var%d", i+2), Call: "inc()", Result: "2"}}
		if !slices.Equal(branch, want) {
			t.Fatalf("branch %d = %+v, want %+v", i+1, branch, want)
		}
	}
	if !strings.Contains(report, "[pbt] log: model state after the prefix: 1\n[pbt] error: "+s.Error) {
		t.Fatal(report)
	}
}

func TestReportJSONParallelBranchPanic(t *testing.T) {
	f, report := reportedFailure(t, func(pt *T) {
		ok := Command{Name: "ok", Run: func(Env) any { return 1 }}
		boom := Command{Name: "boom", Run: func(Env) any { panic("branch panic") }}
		never := Command{Name: "never", Run: func(Env) any { panic("branch kept going") }}
		ParallelProgram{
			model: model{show: []func() any{func() any { return "unused" }}},
			branches: [][]Step{nil, {
				{Command: ok, Result: Var{id: 1}},
				{Command: boom, Result: Var{id: 2}},
				{Command: never, Result: Var{id: 3}},
			}},
		}.RunParallel(pt)
	})
	s := f.Stateful
	if s == nil || s.Mode != "parallel" || s.Failure != "panic" || s.Branch != 2 || s.Step != 2 ||
		s.Command != "boom()" || s.Error != "branch panic" || s.ModelState != nil ||
		len(s.Branches) != 2 || s.Branches[0] == nil || len(s.Branches[0]) != 0 || len(s.Branches[1]) != 2 {
		t.Fatalf("unexpected stateful failure %+v", s)
	}
	h := s.Branches[1][1]
	if h.Step != 2 || h.Var != "var2" || h.Call != "boom()" || h.Result != "" || h.Panic == nil || *h.Panic != "branch panic" {
		t.Fatalf("unexpected history %+v", h)
	}
	if !strings.Contains(report, "[pbt] log:     1. var1 = ok() -> 1\n[pbt] log:     boom() panicked: branch panic\n[pbt] error: branch 2: boom() panicked: branch panic") {
		t.Fatal(report)
	}
}

func TestReportJSONParallelPrefixAndLimits(t *testing.T) {
	f, report := reportedFailure(t, func(pt *T) {
		cmd := Just(Command{Name: "check", Run: func(Env) any { return "abcdefgh" }, Post: func(Env, any) error {
			return errors.New("too long")
		}})
		ParallelCommands(nil, func() CommandGen { return cmd }, Length(1, 1), ModelState(func() any { return "before" })).
			Draw(pt, "cmds").RunParallel(pt)
	}, ReportLimit(4))
	s := f.Stateful
	if s == nil || s.Mode != "parallel" || s.Failure != "postcondition" || s.Branch != 0 || s.Step != 1 ||
		s.Command != "check()" || !strings.HasPrefix(s.Error, "too … (4 more characters;") ||
		s.ModelState == nil || !strings.HasPrefix(*s.ModelState, "befo… (2 more characters;") ||
		s.Branches == nil || len(s.Branches) != 0 || len(s.History) != 1 || !strings.HasPrefix(s.History[0].Result, `"abc… (6 more characters;`) {
		t.Fatalf("unexpected stateful failure %+v", s)
	}
	if !strings.Contains(report, "[pbt] log:   1. var1 = check() -> \"abcdefgh\"\n[pbt] log: model state before step 1: before\n[pbt] error: step 1: postcondition of check() failed: too long") {
		t.Fatal(report)
	}
}

func TestReportJSONFirstStatefulFailure(t *testing.T) {
	prop := func(name string) Property {
		return func(pt *T) {
			Program{steps: []Step{{Command: Command{Name: name, Pre: func() bool { return false }}}}}.RunSequential(pt)
		}
	}
	f, _ := reportedFailure(t, Conjunction(Named{"a", prop("first")}, Named{"b", prop("second")}))
	if f.Stateful == nil || f.Stateful.Command != "first()" || len(f.Messages) != 3 {
		t.Fatalf("unexpected case %+v", f)
	}
}

func TestReportJSONWitnessLogs(t *testing.T) {
	defaultFlags(t)
	path := filepath.Join(t.TempDir(), "report.jsonl")
	tb := &fakeTB{name: t.Name()}
	CheckExists(tb, func(pt *T) {
		pt.Logf("log %d", 1)
		pt.OnFail(func() { pt.Logf("callback %d", 2) })
	}, ReportJSON(path), Seed(1), Checks(1), ShrinkTime(0))
	w := readReports(t, path)[0].Witness
	if w == nil || w.Messages == nil || len(w.Messages) != 0 ||
		!slices.Equal(w.Logs, []string{"log 1", "callback 2"}) || w.Panic != nil || w.Stateful != nil {
		t.Fatalf("unexpected witness %+v", w)
	}
	if report := strings.Join(tb.logs, "\n"); strings.Count(report, "[pbt] log: callback 2") != 1 {
		t.Fatal(report)
	}
}

func TestReportJSONReplayFileAbsoluteAndRelative(t *testing.T) {
	defaultFlags(t)
	t.Chdir(t.TempDir())
	opts := []Option{TestdataDir("td"), Seed(1), Checks(1), ShrinkTime(0)}
	Check(&fakeTB{name: t.Name()}, func(pt *T) { Just(3).Draw(pt, "x"); pt.Fatal("broken") }, opts...)
	entries, err := os.ReadDir(filepath.Join("td", t.Name()))
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected one saved case: %v %v", entries, err)
	}
	abs, err := filepath.Abs(filepath.Join("td", t.Name(), entries[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "report.jsonl")
	calls := 0
	Check(&fakeTB{name: t.Name()}, func(pt *T) { calls++; Just(3).Draw(pt, "x") }, append(opts, ReportJSON(path), ReplayFile(abs))...)
	r := readReports(t, path)[0]
	if want := []jsonSavedCase{{Path: abs, Source: "replay", Status: "passes"}}; !slices.Equal(r.SavedCases, want) || calls != 2 {
		t.Fatalf("saved_cases = %+v, want %+v; calls = %d, want 2", r.SavedCases, want, calls)
	}
}

func TestReportJSONDoesNotEscapeHTML(t *testing.T) {
	defaultFlags(t)
	path := filepath.Join(t.TempDir(), "report.jsonl")
	type point struct{ X int }
	Check(&fakeTB{name: t.Name()}, func(pt *T) {
		p := Just(&point{1}).Draw(pt, "p")
		var err error
		pt.Fatalf("%#v %v <&>", p, err)
	}, Seed(1), Checks(1), NoSave(), ReportJSON(path))
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	line := string(data)
	if strings.Contains(line, `\u003c`) || strings.Contains(line, `\u0026`) || !strings.Contains(line, `"&pbt.point{X:1} <nil> <&>"`) {
		t.Fatalf("expected unescaped <, > and &: %s", line)
	}
	if r := readReports(t, path)[0]; len(r.Failures) != 1 || r.Failures[0].Messages[0] != "&pbt.point{X:1} <nil> <&>" {
		t.Fatalf("decoded report differs: %+v", r.Failures)
	}
}
