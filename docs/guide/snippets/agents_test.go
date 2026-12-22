// SPDX-FileCopyrightText: 2026 Yoshi Yamaguchi <ymotongpoo@gmail.com>
// SPDX-License-Identifier: Apache-2.0

package snippets

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"go.ymotongpoo.com/pbt"
)

// snippet: allowed-set
func notificationProperty(notify func(int, int) []int) pbt.Property {
	id := pbt.IntRange(1, 100)
	pair := pbt.SliceOfNDistinct(id, 2, 2, func(n int) int { return n })
	return func(t *pbt.T) {
		ids := pair.Draw(t, "recipients")
		a, b := ids[0], ids[1]
		allowed := [][]int{{a, b}, {b, a}}
		got := notify(a, b)
		if !slices.ContainsFunc(allowed, func(order []int) bool {
			return slices.Equal(got, order)
		}) {
			t.Fatalf("notified %v, want one of %v", got, allowed)
		}
	}
}

// snippet: end

// snippet: allowed-set-mutants
func TestNotificationProperty(t *testing.T) {
	inOrder := func(a, b int) []int { return []int{a, b} }
	reversed := func(a, b int) []int { return []int{b, a} }
	pbt.Check(t, notificationProperty(inOrder))
	pbt.Check(t, notificationProperty(reversed))

	twice := func(a, b int) []int { return []int{a, a} }
	failures := pbt.CheckFails(t, notificationProperty(twice))
	if len(failures) != 1 {
		t.Fatalf("got %d failures, want 1", len(failures))
	}
	f := failures[0]
	t.Logf("counterexample:\n%s", f.Report)
	if f.Kind != pbt.FailureAssertion {
		t.Errorf("kind = %v, want %v", f.Kind, pbt.FailureAssertion)
	}
	want := []string{"notified [1 1], want one of [[1 2] [2 1]]"}
	if !slices.Equal(f.Messages, want) {
		t.Errorf("messages = %q, want %q", f.Messages, want)
	}
}

// snippet: end

// snippet: check-mutant
func TestQueuePropertyCatchesLeak(t *testing.T) {
	failures := pbt.CheckFails(t, queueProperty(func() ticketQueue {
		return &leakyQueue{Queue{open: map[int]bool{}}}
	}))
	if len(failures) != 1 {
		t.Fatalf("got %d failures, want 1", len(failures))
	}
	f := failures[0]
	t.Logf("counterexample:\n%s", f.Report)
	if f.Kind != pbt.FailurePostcondition {
		t.Errorf("kind = %v, want %v", f.Kind, pbt.FailurePostcondition)
	}
	want := []string{"step 3: postcondition of open() failed: 1 open tickets, want 0"}
	if !slices.Equal(f.Messages, want) {
		t.Errorf("messages = %q, want %q", f.Messages, want)
	}
}

// snippet: end

// snippet: shared-oracle
func reverseInts(xs []int) []int {
	ys := slices.Clone(xs)
	slices.Reverse(ys)
	return ys
}

// checkReverseTwice is the oracle. The property and the regression test
// both call it, so they fail with the same message.
func checkReverseTwice(t pbt.TB, reverse func([]int) []int, xs []int) {
	t.Helper()
	got := reverse(reverse(xs))
	if len(got) != len(xs) {
		t.Errorf("reverse(reverse(%v)) has %d elements", xs, len(got))
		return // pbt.TB has no Fatalf
	}
	for i := range xs {
		if got[i] != xs[i] {
			t.Errorf("reverse(reverse(%v)) = %v", xs, got)
			return
		}
	}
}

func reverseTwiceProperty(reverse func([]int) []int) pbt.Property {
	return func(t *pbt.T) {
		checkReverseTwice(t, reverse, pbt.SliceOf(pbt.Int()).Draw(t, "xs"))
	}
}

func TestReverseInvolution(t *testing.T) {
	pbt.Check(t, reverseTwiceProperty(reverseInts))
}

func TestReverseInvolutionRegression(t *testing.T) {
	checkReverseTwice(t, reverseInts, []int{1})
}

// snippet: end

// snippet: fatal-helper
// fatalTB is what a shared helper needs when it stops the test or
// registers a cleanup. *testing.T and *pbt.T both satisfy it.
type fatalTB interface {
	pbt.TB
	Fatalf(format string, args ...any)
	Cleanup(func())
}

// snippet: end

var (
	_ fatalTB = (*testing.T)(nil)
	_ fatalTB = (*pbt.T)(nil)
)

// snippet: shared-oracle-mutant
// offByOneReverse never writes ys[0], so it loses the last element of xs.
func offByOneReverse(xs []int) []int {
	ys := make([]int, len(xs))
	for i := 1; i < len(xs); i++ {
		ys[i] = xs[len(xs)-1-i]
	}
	return ys
}

// errorRecorder is a pbt.TB that keeps the errors of a helper.
type errorRecorder struct {
	name string
	errs []string
}

func (r *errorRecorder) Helper()             {}
func (r *errorRecorder) Name() string        { return r.name }
func (r *errorRecorder) Logf(string, ...any) {}
func (r *errorRecorder) Errorf(format string, args ...any) {
	r.errs = append(r.errs, fmt.Sprintf(format, args...))
}

func TestReverseOracleCatchesOffByOne(t *testing.T) {
	want := []string{"reverse(reverse([1])) = [0]"}

	failures := pbt.CheckFails(t, reverseTwiceProperty(offByOneReverse))
	if len(failures) != 1 {
		t.Fatalf("got %d failures, want 1", len(failures))
	}
	if f := failures[0]; f.Kind != pbt.FailureAssertion || !slices.Equal(f.Messages, want) {
		t.Errorf("property: kind = %v, messages = %q, want %q", f.Kind, f.Messages, want)
	}

	rec := &errorRecorder{name: t.Name()}
	checkReverseTwice(rec, offByOneReverse, []int{1})
	if !slices.Equal(rec.errs, want) {
		t.Errorf("regression test: errors = %q, want %q", rec.errs, want)
	}
}

// snippet: end

func TestReverseLiteralFromJSONReport(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.jsonl")
	// snippet: draw-go-expression
	failures := pbt.CheckFails(t, reverseTwiceProperty(offByOneReverse), pbt.ReportJSON(path))
	// snippet: end
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var run struct {
		Expect   string
		Failures []struct{ Draws []json.RawMessage }
	}
	if err := json.Unmarshal(data, &run); err != nil || len(failures) != 1 || len(run.Failures) != 1 || run.Expect != "failure" {
		t.Fatalf("unexpected report %s: %v", data, err)
	}
	var draws []string
	for _, d := range run.Failures[0].Draws {
		draws = append(draws, string(d))
	}
	// The guide quotes this line.
	want := []string{`{"label":"xs","generator":"SliceOf(Int())","value":"[]int{1}","depth":0,"go":"[]int{1}","go_reason":""}`}
	if !slices.Equal(draws, want) {
		t.Fatalf("draws = %q, want %q", draws, want)
	}
}
