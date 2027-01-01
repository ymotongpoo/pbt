// SPDX-FileCopyrightText: 2026 Yoshi Yamaguchi <ymotongpoo@gmail.com>
// SPDX-License-Identifier: Apache-2.0

package pbt

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestCheckFailsSharedReport(t *testing.T) {
	defaultFlags(t)
	path := filepath.Join(t.TempDir(), "report.jsonl")
	tb := &fakeTB{name: t.Name()}
	fail := func(pt *T) { pt.Error("broken") }
	opts := []Option{ReportJSON(path), Seed(1), NoReplay(), NoSave(), Verbose()}
	Check(tb, fail, opts...)
	CheckFails(tb, fail, opts...)
	CheckExists(tb, func(*T) {}, opts...)

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 3 {
		t.Fatal(lines)
	}
	// A missing key must stay distinguishable from an empty or null value.
	for i, want := range []string{"", `"failure"`, ""} {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal([]byte(lines[i]), &fields); err != nil {
			t.Fatal(err)
		}
		if got := string(fields["expect"]); got != want {
			t.Errorf("line %d: expect = %q, want %q", i+1, got, want)
		}
	}
	reports := readReports(t, path)
	for _, r := range reports[:2] {
		if r.Test != tb.Name() || r.Kind != "check" || r.Status != "failed" || len(r.Failures) != 1 {
			t.Fatal(r)
		}
	}
	if len(reports[0].Errors) != 1 || len(reports[1].Errors) != 0 || reports[2].Kind != "exists" {
		t.Fatal(reports)
	}
	if strings.Count(strings.Join(tb.logs, "\n"), "failed as expected") != 1 {
		t.Fatal(tb.logs)
	}
}

func TestCheckFailsRunErrors(t *testing.T) {
	attempts := 0
	for _, tt := range []struct {
		name     string
		prop     Property
		opts     []Option
		status   string
		passed   int
		discards int
		want     string
	}{
		{"pass", func(*T) {}, nil, "passed", 3, 0, "expected a failing case, but 3 checks passed"},
		{"invalid", func(*T) {}, []Option{Checks(0)}, "error", 0, 0, "Checks(0)"},
		{"give up", func(pt *T) { pt.Assume(false) }, nil, "gave_up", 0, 31, "gave up"},
		{"coverage", func(pt *T) { pt.Cover(false, 100, "required") }, []Option{CheckCoverage()}, "failed", 3, 0, "insufficient coverage"},
		{"health", func(pt *T) {
			attempts++
			pt.Assume(attempts > 25)
		}, []Option{CheckHealth(HealthFilter)}, "failed", 3, 25, "HealthFilter"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tb := &fakeTB{name: t.Name()}
			path := filepath.Join(t.TempDir(), "report.jsonl")
			opts := append([]Option{Checks(3), Verbose(), ReportJSON(path)}, tt.opts...)
			got := CheckFails(tb, tt.prop, opts...)
			if got != nil {
				t.Fatalf("unexpected counterexamples: %+v", got)
			}
			if len(tb.errors) != 1 || !strings.Contains(tb.errors[0], tt.want) {
				t.Fatalf("errors = %q, want %q", tb.errors, tt.want)
			}
			if logs := strings.Join(tb.logs, "\n"); strings.Contains(logs, "failed as expected") || strings.Contains(logs, "OK, passed") {
				t.Fatalf("unexpected success summary: %s", logs)
			}
			r := readReports(t, path)[0]
			if r.Expect != "failure" || r.Kind != "check" || r.Status != tt.status || len(r.Failures) != 0 ||
				r.Passed != tt.passed || r.Discards != tt.discards || r.Rejected != 0 || !slices.Equal(r.Errors, tb.errors) {
				t.Fatalf("unexpected report: %+v", r)
			}
			if tt.name == "health" && (len(r.Health) != 1 || r.Health[0].Kind != "HealthFilter") {
				t.Fatal(r.Health)
			}
			if tt.name == "coverage" && r.Statistics.Covers["required"].Verdict != "unmet" {
				t.Fatal(r.Statistics.Covers)
			}
		})
	}
}

func TestCheckFailsFailureAndOutputError(t *testing.T) {
	tb := &fakeTB{name: t.Name()}
	got := CheckFails(tb, func(pt *T) { pt.Error("broken") }, Verbose(), ReportJSON(t.TempDir()))
	if len(got) != 1 || !slices.Equal(got[0].Messages, []string{"broken"}) {
		t.Fatalf("counterexamples = %+v", got)
	}
	if len(tb.errors) != 1 || !strings.Contains(tb.errors[0], "cannot write JSON report") {
		t.Fatal(tb.errors)
	}
	if !slices.Equal(tb.logs, []string{
		"[pbt] start: reproduce with go test -run '^" + t.Name() + "$'",
		"[pbt] failed as expected after 0 passed checks (seed 0x1)",
	}) {
		t.Fatal(tb.logs)
	}
}

func TestCheckFailsObservationError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.jsonl")
	// The observation directory is a regular file. JSON can still append to it.
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	tb := &fakeTB{name: t.Name()}
	got := CheckFails(tb, func(pt *T) { pt.Error("broken") }, Observations(path), ReportJSON(path))
	r := readReports(t, path)[0]
	if len(got) != 1 || len(tb.errors) != 1 || !strings.Contains(tb.errors[0], "cannot write observations") ||
		r.Expect != "failure" || r.Status != "failed" || len(r.Failures) != 1 || !slices.Equal(r.Errors, tb.errors) {
		t.Fatalf("failures = %v, errors = %q, report = %+v", got, tb.errors, r)
	}
}

func TestCheckFailsGiveUpAfterFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.jsonl")
	tb := &fakeTB{name: t.Name()}
	got := CheckFails(tb, func(pt *T) {
		pt.Assume(pt.Size() <= 2)
		if pt.Size() == 2 {
			pt.Error("broken")
		}
	}, Checks(3), MaxFailures(2), Verbose(), ReportJSON(path))
	if len(got) != 1 || len(tb.errors) != 1 || !strings.Contains(tb.errors[0], "gave up after 31 discarded") {
		t.Fatalf("failures = %v, errors = %q", got, tb.errors)
	}
	if !slices.Equal(tb.logs, []string{
		"[pbt] start: reproduce with go test -run '^" + t.Name() + "$'",
		"[pbt] failed as expected after 1 passed checks (seed 0x1)",
	}) {
		t.Fatal(tb.logs)
	}
	r := readReports(t, path)[0]
	if r.Expect != "failure" || r.Status != "failed" || len(r.Failures) != 1 || !slices.Equal(r.Errors, tb.errors) ||
		r.Passed != 1 || r.Rejected != 1 || r.Discards != 31 {
		t.Fatalf("unexpected report: %+v", r)
	}
}

func TestCheckFailsSummary(t *testing.T) {
	clearSuiteEnv(t)
	old := *flagV
	defer func() { *flagV = old }()
	*flagV = false
	for _, tt := range []struct {
		name    string
		verbose bool
		json    bool
	}{
		{"quiet", false, false},
		{"quiet JSON", false, true},
		{"verbose", true, false},
		{"verbose JSON", true, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := ""
			if tt.json {
				path = filepath.Join(t.TempDir(), "report.jsonl")
			}
			opts := []Option{Seed(42), ReportJSON(path)}
			var want []string
			if tt.verbose {
				opts = append(opts, Verbose())
				want = []string{
					"[pbt] start: reproduce with go test -run '^TestX$'",
					"[pbt] failed as expected after 2 passed checks (seed 0x2a)",
				}
			}
			tb := &fakeTB{name: "TestX"}
			calls := 0
			got := CheckFails(tb, func(pt *T) {
				pt.OnFail(func() {
					calls++
					pt.Log("callback")
				})
				if pt.Size() == 3 {
					panic("broken")
				}
			}, opts...)
			if len(tb.errors) != 0 || !slices.Equal(tb.logs, want) || calls != 1 {
				t.Fatalf("errors = %q, logs = %q, OnFail calls = %d", tb.errors, tb.logs, calls)
			}
			if len(got) != 1 || got[0].Kind != FailurePanic || !strings.Contains(got[0].Report, "panic: broken") ||
				!strings.Contains(got[0].Report, "log: callback") {
				t.Fatalf("failures = %+v", got)
			}
			if tt.json {
				r := readReports(t, path)[0]
				if r.Expect != "failure" || r.Status != "failed" || r.Passed != 2 || r.Rejected != 1 ||
					len(r.Errors) != 0 || len(r.Failures) != 1 {
					t.Fatalf("unexpected report: %+v", r)
				}
				f := r.Failures[0]
				if f.Panic == nil || f.Panic.Value != "broken" || len(f.Panic.Frames) == 0 || !slices.Equal(f.Logs, []string{"callback"}) {
					t.Fatalf("unexpected failure: %+v", f)
				}
			}
		})
	}
}

func failingPostcondition(pt *T) {
	post := Step{Result: Var{id: 1}, Command: Command{
		Name: "read", Run: func(Env) any { return 42 },
		Post: func(Env, any) error { return errors.New("broken") },
	}}
	Program{steps: []Step{post}}.RunSequential(pt)
}

func TestCheckFailsFailureKind(t *testing.T) {
	assertion := func(pt *T) { pt.Error("broken") }
	panics := func(*T) { panic("broken") }
	boom := Step{Result: Var{id: 1}, Command: Command{Name: "boom", Run: func(Env) any { panic("broken") }}}
	sequential := func(cmd Command) Property {
		return Program{steps: []Step{{Result: Var{id: 1}, Command: cmd}}}.RunSequential
	}
	blocked := Command{Name: "read", Pre: func() bool { return false }}
	impossible := ParallelProgram{branches: [][]Step{nil, {{Result: Var{id: 1}, Command: blocked}}}}
	for _, tt := range []struct {
		name string
		prop Property
		kind FailureKind
		want string
	}{
		{"assertion", assertion, FailureAssertion, "error: broken"},
		{"panic", panics, FailurePanic, "panic: broken"},
		{"NoPanic", NoPanic(func() { panic("broken") }), FailurePanic, "panic: broken"},
		{"deadline", Deadline(-time.Second, func(*T) {}), FailureDeadline, "longer than the deadline"},
		{"assertion before deadline", Deadline(-time.Second, assertion), FailureAssertion, "longer than the deadline"},
		{"precondition", sequential(blocked), FailurePrecondition, "precondition of read()"},
		{"postcondition", failingPostcondition, FailurePostcondition, "postcondition of read() failed: broken"},
		{"no interleaving", impossible.RunParallel, FailureNoInterleaving, "no interleaving"},
		{"sequential", sequential(boom.Command), FailureCommandPanic, "boom() panicked: broken"},
		{"parallel", ParallelProgram{branches: [][]Step{nil, {boom}}}.RunParallel, FailureCommandPanic, "branch 2: boom() panicked: broken"},
		{"Pre panic", sequential(Command{Pre: func() bool { panic("pre") }}), FailurePanic, "panic: pre"},
		{"Post panic", sequential(Command{Post: func(Env, any) error { panic("post") }}), FailurePanic, "panic: post"},
		{"Next panic", sequential(Command{Next: func(Var) { panic("next") }}), FailurePanic, "panic: next"},
		{"subproperty", Conjunction(Named{"one", panics}), FailurePanic, "panic: broken"},
		{"first failure", Conjunction(Named{"one", assertion}, Named{"two", panics}), FailureAssertion, "panic: broken"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tb := &fakeTB{name: t.Name()}
			got := CheckFails(tb, func(pt *T) {
				pt.Signature("shared")
				tt.prop(pt)
			})
			if len(tb.errors) != 0 || len(got) != 1 {
				t.Fatalf("errors = %q, counterexamples = %+v", tb.errors, got)
			}
			f := got[0]
			if f.Kind != tt.kind || !f.HasSignature || f.Signature != "shared" || !strings.Contains(f.Report, tt.want) {
				t.Fatalf("unexpected failure: %+v", f)
			}
		})
	}
}

func TestFailureKindString(t *testing.T) {
	for kind, want := range map[FailureKind]string{
		0: "FailureKind(0)", FailureAssertion: "FailureAssertion", FailurePanic: "FailurePanic",
		FailurePrecondition: "FailurePrecondition", FailurePostcondition: "FailurePostcondition",
		FailureCommandPanic: "FailureCommandPanic", FailureNoInterleaving: "FailureNoInterleaving",
		FailureDeadline: "FailureDeadline",
	} {
		if got := kind.String(); got != want {
			t.Errorf("FailureKind(%d).String() = %q, want %q", kind, got, want)
		}
	}
}

func TestCheckFailsFinalFailures(t *testing.T) {
	for _, mode := range []string{"console", "json"} {
		t.Run(mode, func(t *testing.T) {
			var calls []int
			// Only shrinking can discover the unnamed failure at zero.
			// The original failure shrinks from 2 to 1.
			gen := ShrinkTo(Just(2), Just(0), Just(1))
			prop := func(pt *T) {
				x := gen.Draw(pt, "x")
				pt.OnFail(func() {
					calls = append(calls, x)
					pt.Signature("too late")
					pt.Errorf("callback %d", x)
				})
				if x == 0 {
					failingPostcondition(pt)
				}
				pt.Signature("")
				pt.Fatalf("value %d", x)
			}
			path := ""
			if mode == "json" {
				path = filepath.Join(t.TempDir(), "report.jsonl")
			}
			opts := []Option{Checks(1), MaxFailures(2), ShrinkTime(time.Second), ReportJSON(path), Verbose()}
			tb := &fakeTB{name: t.Name()}
			got := CheckFails(tb, prop, opts...)
			if len(tb.errors) != 0 || len(got) != 2 || !slices.Equal(calls, []int{1, 0}) {
				t.Fatalf("errors = %q, counterexamples = %+v, OnFail = %v", tb.errors, got, calls)
			}
			const summary = "[pbt] failed as expected with 2 failures after 0 passed checks (seed 0x1)"
			if !slices.Contains(tb.logs, summary) || strings.Count(strings.Join(tb.logs, "\n"), "failed as expected") != 1 {
				t.Fatal(tb.logs)
			}
			// Match CheckFails even if the suite supplies its own search or replay flags.
			plain := &fakeTB{name: tb.name}
			setSearchFlags(t, defaultChecks, defaultStartSize, defaultMaxSize, defaultSearchSteps, 1)
			Check(plain, prop, append(opts, Seed(1), Budget(0), NoSave(), NoReplay(), ReplayFile(""), ReportJSON(""))...)
			if len(plain.errors) != len(got) {
				t.Fatal(plain.errors)
			}
			want := []Failure{
				{Kind: FailureAssertion, HasSignature: true, Messages: []string{"value 1", "callback 1"}},
				{Kind: FailurePostcondition, Messages: []string{"step 1: postcondition of read() failed: broken", "callback 0"}},
			}
			command := "go test -run '^TestCheckFailsFinalFailures$/^" + mode + "$'"
			line := "[pbt] reproduce: " + command
			plainLine := line + " -pbt.seed=0x1 -pbt.failures=2"
			for i, f := range got {
				// Only the ordinary Check needs the seed and failure limit on rerun.
				if !strings.Contains(plain.errors[i], plainLine) {
					t.Fatalf("ordinary report lacks %q:\n%s", plainLine, plain.errors[i])
				}
				wantReport := strings.Replace(plain.errors[i], plainLine, line, 1)
				if f.Kind != want[i].Kind || f.HasSignature != want[i].HasSignature || f.Signature != "" ||
					!slices.Equal(f.Messages, want[i].Messages) || f.Report != wantReport || strings.Contains(f.Report, "saved to") {
					t.Fatalf("failure %d = %+v, ordinary report = %q", i, f, plain.errors[i])
				}
				for _, msg := range f.Messages {
					if !strings.Contains(f.Report, "[pbt] error: "+msg) {
						t.Errorf("report lacks %q:\n%s", msg, f.Report)
					}
				}
			}
			if mode == "json" {
				r := readReports(t, path)[0]
				if r.Expect != "failure" || r.Status != "failed" || len(r.Failures) != len(got) || len(r.Errors) != 0 {
					t.Fatalf("unexpected JSON report: %+v", r)
				}
				s := r.Failures[1].Stateful
				if s == nil || s.Mode != "sequential" || s.Failure != "postcondition" || s.Command != "read()" ||
					s.Error != "broken" || len(s.History) != 1 || s.History[0].Result != "42" {
					t.Fatalf("unexpected stateful failure: %+v", s)
				}
				for i, f := range r.Failures {
					if !slices.Equal(f.Messages, got[i].Messages) || f.Reproduce != command || f.SavedPath != "" {
						t.Fatalf("unexpected JSON failure: %+v", f)
					}
				}
			}
		})
	}
}
