// SPDX-FileCopyrightText: 2026 Yoshi Yamaguchi <ymotongpoo@gmail.com>
// SPDX-License-Identifier: Apache-2.0

package pbt

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestCheckFailsSearchFlags(t *testing.T) {
	for _, tt := range []struct {
		name     string
		targeted bool
		opts     []Option
		want     int
	}{
		{"defaults", false, nil, defaultChecks},
		{"explicit", false, []Option{Seed(77), Checks(8), Sizes(3, 5)}, 8},
		{"targeted", true, nil, defaultSearchSteps},
		{"targeted explicit", true, []Option{Seed(0), SearchSteps(7)}, 7},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				seed, budget, coverage := *flagSeed, *flagBudget, *flagCoverage
				defer func() { *flagSeed, *flagBudget, *flagCoverage = seed, budget, coverage }()
				type input struct{ size, x int }
				var inputs []input
				prop := func(pt *T) {
					x := IntRange(0, 1000).Draw(pt, "x")
					inputs = append(inputs, input{pt.Size(), x})
					if tt.targeted {
						pt.Maximize("x", float64(x))
					}
					time.Sleep(time.Second)
				}

				// Use ordinary Check with the intended settings as the reference.
				setSearchFlags(t, defaultChecks, defaultStartSize, defaultMaxSize, defaultSearchSteps, 1)
				*flagSeed, *flagBudget, *flagCoverage = 1, 0, false
				tb := &fakeTB{name: t.Name()}
				Check(tb, prop, append([]Option{NoReplay(), NoSave(), ReplayFile("")}, tt.opts...)...)
				if len(tb.errors) != 0 || len(inputs) != tt.want {
					t.Fatalf("reference ran %d checks, errors = %q", len(inputs), tb.errors)
				}
				want := inputs

				setSearchFlags(t, 4, 9, 10, 3, 2)
				*flagSeed, *flagBudget, *flagCoverage = 123, 2*time.Second, true
				for range 2 {
					tb = &fakeTB{name: t.Name()}
					inputs = nil
					got := CheckFails(tb, prop, tt.opts...)
					if got != nil || !slices.Equal(inputs, want) || strings.Contains(healthOutput(tb), "coverage-guided:") {
						t.Fatalf("search changed under suite flags: %d inputs, %v, %s", len(inputs), got, healthOutput(tb))
					}
					if len(tb.errors) != 1 || !strings.Contains(tb.errors[0], fmt.Sprintf("%d checks passed", tt.want)) {
						t.Fatal(tb.errors)
					}
				}
				// The same flags must still reach an ordinary Check.
				tb = &fakeTB{name: t.Name()}
				inputs = nil
				Check(tb, prop, NoSave(), NoReplay(), ReplayFile(""))
				if len(tb.errors) != 0 || len(inputs) != 2 || inputs[0].size != 9 ||
					!strings.Contains(healthOutput(tb), "2s budget (seed 0x7b)") || !strings.Contains(healthOutput(tb), "coverage-guided:") {
					t.Fatalf("ordinary Check: inputs = %v, output = %s", inputs, healthOutput(tb))
				}
			})
		})
	}
}

func TestCheckFailsBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tb := &fakeTB{name: t.Name()}
		got := CheckFails(tb, func(*T) { time.Sleep(time.Second) }, Budget(2*time.Second), MaxFailures(2))
		if got != nil || len(tb.errors) != 1 || !strings.Contains(tb.errors[0], "2s budget ended after 2 passed checks") {
			t.Fatalf("failures = %v, errors = %q", got, tb.errors)
		}
		tb = &fakeTB{name: t.Name()}
		got = CheckFails(tb, func(pt *T) {
			pt.Cover(false, 100, "required")
			time.Sleep(time.Second)
		}, Budget(2*time.Second), CheckCoverage())
		if got != nil || len(tb.errors) != 1 || !strings.Contains(tb.errors[0], "insufficient coverage") ||
			!strings.Contains(healthOutput(tb), "2s budget ended after 2 passed checks") {
			t.Fatalf("failures = %v, output = %s", got, healthOutput(tb))
		}
	})
}

func TestCheckFailsOutputFlags(t *testing.T) {
	clearSuiteEnv(t)
	path, dir := *flagJSON, *flagObserve
	shrink, verbose := *flagShrinkTime, *flagV
	defer func() {
		*flagJSON, *flagObserve = path, dir
		*flagShrinkTime, *flagV = shrink, verbose
	}()
	*flagJSON, *flagObserve = filepath.Join(t.TempDir(), "report.jsonl"), t.TempDir()
	*flagShrinkTime, *flagV = 0, true
	setReportFlag(t, flagCausality, 2)
	tb := &fakeTB{name: t.Name()}
	got := CheckFails(tb, func(pt *T) {
		x := ShrinkTo(Just(42), Just(0)).Draw(pt, "x")
		pt.Errorf("value %d", x)
	}, CoverageGuided())
	if len(tb.errors) != 0 || len(got) != 1 || !slices.Equal(got[0].Messages, []string{"value 42"}) ||
		!strings.Contains(got[0].Report, "causality (2 continuations") || !strings.Contains(healthOutput(tb), "coverage-guided:") {
		t.Fatalf("failures = %v, output = %s", got, healthOutput(tb))
	}
	if !slices.Contains(tb.logs, "[pbt] failed as expected after 0 passed checks (seed 0x1)") {
		t.Fatal(tb.logs)
	}
	reports := readReports(t, *flagJSON)
	if len(reports) != 1 || reports[0].Expect != "failure" || reports[0].Seed != "0x1" ||
		reports[0].Status != "failed" || len(reports[0].Failures) != 1 {
		t.Fatal(reports)
	}
	if cases, infos := readObservations(t, *flagObserve, tb.name); len(cases) == 0 || len(infos) != 1 {
		t.Fatal(cases, infos)
	}
}

func TestCheckFailsHealthFlag(t *testing.T) {
	saved := *flagCheckHealth
	defer func() { *flagCheckHealth = saved }()
	*flagCheckHealth = "duplicate"
	tb := &fakeTB{name: t.Name()}
	got := CheckFails(tb, func(*T) {})
	if got != nil || len(tb.errors) != 1 || !strings.Contains(tb.errors[0], "HealthDuplicate") {
		t.Fatalf("failures = %v, errors = %q", got, tb.errors)
	}
}

func TestCheckFailsFailureLimit(t *testing.T) {
	clearSuiteEnv(t)
	setReportFlag(t, flagFailures, 3)
	for _, tt := range []struct {
		name string
		opts []Option
		want int
	}{
		{"default", nil, 1},
		{"one cause", []Option{MaxFailures(2)}, 3},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tb := &fakeTB{name: t.Name()}
			generated := 0
			got := CheckFails(tb, func(pt *T) {
				if pt.rng != nil {
					generated++
				}
				pt.Fatal("same failure")
			}, append([]Option{Checks(3)}, tt.opts...)...)
			if len(tb.errors) != 0 || len(got) != 1 || generated != tt.want {
				t.Fatalf("generated %d cases, failures = %v, errors = %q", generated, got, tb.errors)
			}
		})
	}
}

func TestCheckFailsNeverReadsOrSavesCases(t *testing.T) {
	clearSuiteEnv(t)
	oldReplay, oldNoSave := *flagReplay, *flagNoSave
	defer func() { *flagReplay, *flagNoSave = oldReplay, oldNoSave }()
	*flagNoSave = false
	dir := t.TempDir()
	caseDir := filepath.Join(dir, "saved")
	if err := os.Mkdir(caseDir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(caseDir, "case")
	data := encodeCase(&T{size: 17, choices: []uint64{9}})
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "missing")
	for _, tt := range []struct {
		name string
		flag string
		opts []Option
	}{
		{"automatic", "", nil},
		{"explicit", "", []Option{ReplayFile(path), NoSave()}},
		{"missing", "", []Option{ReplayFile(missing), MaxFailures(2)}},
		{"flag", path, []Option{MaxFailures(2)}},
		{"missing flag", missing, []Option{NoSave()}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			*flagReplay = tt.flag
			tb := &fakeTB{name: "saved"}
			var sizes []int
			got := CheckFails(tb, func(pt *T) {
				sizes = append(sizes, pt.Size())
				pt.Fatal("broken")
			}, append([]Option{TestdataDir(dir), Checks(1)}, tt.opts...)...)
			// Only the fresh case and its in-memory stability replay should run.
			if len(tb.errors) != 0 || len(got) != 1 || !slices.Equal(sizes, []int{1, 1}) {
				t.Fatalf("sizes = %v, failures = %v, errors = %q", sizes, got, tb.errors)
			}
			if files, err := os.ReadDir(caseDir); err != nil || len(files) != 1 {
				t.Fatalf("unexpected saved cases: %v, %v", files, err)
			}
			if after, err := os.ReadFile(path); err != nil || !bytes.Equal(after, data) {
				t.Fatalf("saved case changed: %q, %v", after, err)
			}
		})
	}
}
