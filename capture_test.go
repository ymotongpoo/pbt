// SPDX-FileCopyrightText: 2026 Yoshi Yamaguchi <ymotongpoo@gmail.com>
// SPDX-License-Identifier: Apache-2.0

package pbt

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestCheckFailsRunErrors(t *testing.T) {
	attempts := 0
	for _, tt := range []struct {
		name string
		prop Property
		opts []Option
		want string
	}{
		{"pass", func(*T) {}, nil, "expected a failing case, but 3 checks passed"},
		{"invalid", func(*T) {}, []Option{Checks(0)}, "Checks(0)"},
		{"give up", func(pt *T) { pt.Assume(false) }, nil, "gave up"},
		{"coverage", func(pt *T) { pt.Cover(false, 100, "required") }, []Option{CheckCoverage()}, "insufficient coverage"},
		{"health", func(pt *T) {
			attempts++
			pt.Assume(attempts > 25)
		}, []Option{CheckHealth(HealthFilter)}, "HealthFilter"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tb := &fakeTB{name: t.Name()}
			got := CheckFails(tb, tt.prop, append([]Option{Checks(3)}, tt.opts...)...)
			if got != nil {
				t.Fatalf("unexpected counterexamples: %+v", got)
			}
			if len(tb.errors) != 1 || !strings.Contains(tb.errors[0], tt.want) {
				t.Fatalf("errors = %q, want %q", tb.errors, tt.want)
			}
		})
	}
}

func TestCheckFailsFailureAndOutputError(t *testing.T) {
	tb := &fakeTB{name: t.Name()}
	got := CheckFails(tb, func(pt *T) { pt.Error("broken") }, ReportJSON(t.TempDir()))
	if len(got) != 1 || !slices.Equal(got[0].Messages, []string{"broken"}) {
		t.Fatalf("counterexamples = %+v", got)
	}
	if len(tb.errors) != 1 || !strings.Contains(tb.errors[0], "cannot write JSON report") {
		t.Fatal(tb.errors)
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
			opts := []Option{Checks(1), MaxFailures(2), ShrinkTime(time.Second), ReportJSON(path)}
			tb := &fakeTB{name: t.Name()}
			got := CheckFails(tb, prop, opts...)
			if len(tb.errors) != 0 || len(got) != 2 || !slices.Equal(calls, []int{1, 0}) {
				t.Fatalf("errors = %q, counterexamples = %+v, OnFail = %v", tb.errors, got, calls)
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
				if len(r.Failures) != len(got) || len(r.Errors) != 0 {
					t.Fatalf("unexpected JSON report: %+v", r)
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
