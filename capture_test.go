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

func captureCases(dst *[]caseFailure) Option {
	return func(c *config) {
		c.captureCase = func(f caseFailure) { *dst = append(*dst, f) }
	}
}

func TestCaptureRunErrors(t *testing.T) {
	attempts := 0
	for _, tt := range []struct {
		name string
		prop Property
		opts []Option
		want string
	}{
		{"pass", func(*T) {}, nil, ""},
		{"invalid", func(*T) {}, []Option{Checks(0)}, "Checks(0)"},
		{"give up", func(pt *T) { pt.Assume(false) }, nil, "gave up"},
		{"coverage", func(pt *T) { pt.Cover(false, 100, "required") }, []Option{CheckCoverage()}, "insufficient coverage"},
		{"health", func(pt *T) {
			attempts++
			pt.Assume(attempts > 25)
		}, []Option{CheckHealth(HealthFilter)}, "HealthFilter"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var got []caseFailure
			tb := &fakeTB{name: t.Name()}
			opts := []Option{Seed(1), Checks(3), NoSave(), NoReplay(), captureCases(&got)}
			Check(tb, tt.prop, append(opts, tt.opts...)...)
			if len(got) != 0 {
				t.Fatalf("unexpected counterexamples: %+v", got)
			}
			if tt.want == "" {
				if len(tb.errors) != 0 {
					t.Fatal(tb.errors)
				}
			} else if len(tb.errors) != 1 || !strings.Contains(tb.errors[0], tt.want) {
				t.Fatalf("errors = %q, want %q", tb.errors, tt.want)
			}
		})
	}
}

func TestCaptureFailureAndOutputError(t *testing.T) {
	var got []caseFailure
	tb := &fakeTB{name: t.Name()}
	Check(tb, func(pt *T) { pt.Error("broken") }, Seed(1), NoSave(), NoReplay(), ReportJSON(t.TempDir()), captureCases(&got))
	if len(got) != 1 || !slices.Equal(got[0].messages, []string{"broken"}) {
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

func TestCaptureFailureKind(t *testing.T) {
	assertion := func(pt *T) { pt.Error("broken") }
	panics := func(*T) { panic("broken") }
	boom := Step{Result: Var{id: 1}, Command: Command{Name: "boom", Run: func(Env) any { panic("broken") }}}
	for _, tt := range []struct {
		name string
		prop Property
		kind failureKind
		want string
	}{
		{"assertion", assertion, failureAssertion, "error: broken"},
		{"panic", panics, failurePanic, "panic: broken"},
		{"NoPanic", NoPanic(func() { panic("broken") }), failurePanic, "panic: broken"},
		{"deadline", Deadline(-time.Second, func(*T) {}), failureDeadline, "longer than the deadline"},
		{"postcondition", failingPostcondition, failureStateful, "postcondition of read() failed: broken"},
		{"sequential", Program{steps: []Step{boom}}.RunSequential, failureCommandPanic, "boom() panicked: broken"},
		{"parallel", ParallelProgram{branches: [][]Step{nil, {boom}}}.RunParallel, failureCommandPanic, "branch 2: boom() panicked: broken"},
		{"subproperty", Conjunction(Named{"one", panics}), failurePanic, "panic: broken"},
		{"first failure", Conjunction(Named{"one", assertion}, Named{"two", panics}), failureAssertion, "panic: broken"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var got []caseFailure
			tb := &fakeTB{name: t.Name()}
			Check(tb, func(pt *T) {
				pt.Signature("shared")
				tt.prop(pt)
			}, Seed(1), NoSave(), NoReplay(), captureCases(&got))
			if len(tb.errors) != 0 || len(got) != 1 {
				t.Fatalf("errors = %q, counterexamples = %+v", tb.errors, got)
			}
			f := got[0]
			if f.kind != tt.kind || !f.hasSignature || f.signature != "shared" || !strings.Contains(f.report, tt.want) {
				t.Fatalf("unexpected failure: %+v", f)
			}
		})
	}
}

func TestCaptureFinalFailures(t *testing.T) {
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
			opts := []Option{Seed(1), Checks(1), MaxFailures(2), NoReplay(), NoSave(), ShrinkTime(time.Second), ReportJSON(path)}
			tb := &fakeTB{name: t.Name()}
			var got []caseFailure
			Check(tb, prop, append(opts, captureCases(&got))...)
			if len(tb.errors) != 0 || len(got) != 2 || !slices.Equal(calls, []int{1, 0}) {
				t.Fatalf("errors = %q, counterexamples = %+v, OnFail = %v", tb.errors, got, calls)
			}
			plain := &fakeTB{name: tb.name}
			Check(plain, prop, append(opts, ReportJSON(""))...)
			if len(plain.errors) != len(got) {
				t.Fatal(plain.errors)
			}
			want := []caseFailure{
				{kind: failureAssertion, hasSignature: true, messages: []string{"value 1", "callback 1"}},
				{kind: failureStateful, messages: []string{"step 1: postcondition of read() failed: broken", "callback 0"}},
			}
			for i, f := range got {
				if f.kind != want[i].kind || f.hasSignature != want[i].hasSignature || f.signature != "" ||
					!slices.Equal(f.messages, want[i].messages) || f.report != plain.errors[i] {
					t.Fatalf("failure %d = %+v, ordinary report = %q", i, f, plain.errors[i])
				}
				for _, msg := range f.messages {
					if !strings.Contains(f.report, "[pbt] error: "+msg) {
						t.Errorf("report lacks %q:\n%s", msg, f.report)
					}
				}
			}
			if mode == "json" {
				r := readReports(t, path)[0]
				if len(r.Failures) != len(got) || len(r.Errors) != 0 {
					t.Fatalf("unexpected JSON report: %+v", r)
				}
				for i, f := range r.Failures {
					if !slices.Equal(f.Messages, got[i].messages) {
						t.Fatalf("JSON messages = %q, captured = %q", f.Messages, got[i].messages)
					}
				}
			}
		})
	}
}
