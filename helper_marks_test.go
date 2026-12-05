// SPDX-FileCopyrightText: 2026 Yoshi Yamaguchi <ymotongpoo@gmail.com>
// SPDX-License-Identifier: Apache-2.0

package pbt

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
)

// helperTB records which functions call Helper. When it logs, it checks that every
// frame between the logging call and the test that started the run was marked, so
// that package testing attributes the line to the pbt.Check call and not to a file
// of this package.
type helperTB struct {
	testFunc string
	helpers  map[string]bool
	unmarked []string
}

func newHelperTB(testFunc string) *helperTB {
	return &helperTB{testFunc: testFunc, helpers: map[string]bool{}}
}

func callerName(skip int) string {
	pc, _, _, ok := runtime.Caller(skip + 1)
	if !ok {
		return ""
	}
	return runtime.FuncForPC(pc).Name()
}

func (h *helperTB) Helper()      { h.helpers[callerName(1)] = true }
func (h *helperTB) Name() string { return "TestHelperMarks/case" }
func (h *helperTB) Logf(format string, args ...any) {
	h.check(fmt.Sprintf(format, args...))
}
func (h *helperTB) Errorf(format string, args ...any) {
	h.check(fmt.Sprintf(format, args...))
}

func (h *helperTB) check(line string) {
	pcs := make([]uintptr, 32)
	n := runtime.Callers(3, pcs)
	frames := runtime.CallersFrames(pcs[:n])
	for {
		frame, more := frames.Next()
		if frame.Function == h.testFunc || strings.HasPrefix(frame.Function, h.testFunc+".") {
			return
		}
		if !h.helpers[frame.Function] {
			short := line
			if len(short) > 60 {
				short = short[:60]
			}
			h.unmarked = append(h.unmarked, fmt.Sprintf("%s did not call Helper (line %q)", frame.Function, short))
		}
		if !more {
			return
		}
	}
}

func TestEveryLineWrittenThroughTBIsAttributedToTheCheckCall(t *testing.T) {
	self := callerName(0)
	dir := t.TempDir()
	fail := func(pt *T) {
		x := IntRange(0, 1000).Draw(pt, "x")
		if x >= 500 {
			pt.Fatalf("x = %d", x)
		}
	}
	assumes := func(pt *T) {
		x := IntRange(0, 1000).Draw(pt, "x")
		pt.Assume(x%3 == 0)
	}
	pass := func(pt *T) { IntRange(0, 10).Draw(pt, "x") }

	tests := []struct {
		name string
		runs []func(tb TB)
	}{
		{"several failures", []func(TB){func(tb TB) { Check(tb, fail, Seed(1), MaxFailures(3), NoSave()) }}},
		{"health notes", []func(TB){func(tb TB) { Check(tb, assumes, Seed(1), NoSave()) }}},
		{"saved counterexample, then its replay", []func(TB){
			func(tb TB) { Check(tb, fail, Seed(1), TestdataDir(dir)) },
			func(tb TB) { Check(tb, pass, Seed(1), TestdataDir(dir)) },
		}},
		{"coverage guidance without instrumentation", []func(TB){func(tb TB) { Check(tb, pass, Seed(1), NoSave(), CoverageGuided()) }}},
		{"verbose pass", []func(TB){func(tb TB) { Check(tb, pass, Seed(1), NoSave(), Verbose()) }}},
	}
	for _, tt := range tests {
		for _, run := range tt.runs {
			tb := newHelperTB(self)
			run(tb)
			for _, u := range tb.unmarked {
				t.Errorf("%s: %s", tt.name, u)
			}
		}
	}
}
