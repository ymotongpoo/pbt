// SPDX-FileCopyrightText: 2026 Yoshi Yamaguchi <ymotongpoo@gmail.com>
// SPDX-License-Identifier: Apache-2.0

package snippets

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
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

func TestNotificationOrders(t *testing.T) {
	pbt.Check(t, notificationProperty(func(a, b int) []int { return []int{a, b} }))
	pbt.Check(t, notificationProperty(func(a, b int) []int { return []int{b, a} }))
}

func TestNotificationPropertyCatchesDuplicate(t *testing.T) {
	twice := func(a, b int) []int { return []int{a, a} }
	report := failureReport(t, t.Name(), notificationProperty(twice), pbt.Seed(1), pbt.NoReplay())
	mustContain(t, report, "[pbt] error: notified ", ", want one of ")
}

// snippet: check-mutant
type mutantRecorder struct {
	name string
	errs []string
}

func (r *mutantRecorder) Helper()             {}
func (r *mutantRecorder) Name() string        { return r.name }
func (r *mutantRecorder) Logf(string, ...any) {}
func (r *mutantRecorder) Errorf(format string, args ...any) {
	r.errs = append(r.errs, fmt.Sprintf(format, args...))
}

func TestQueuePropertyCatchesLeak(t *testing.T) {
	rec := &mutantRecorder{name: t.Name()}
	pbt.Check(rec, queueProperty(func() ticketQueue {
		return &leakyQueue{Queue{open: map[int]bool{}}}
	}), pbt.Seed(1), pbt.NoSave(), pbt.NoReplay())

	want := "postcondition of open() failed: 1 open tickets, want 0"
	if len(rec.errs) != 1 || !strings.Contains(rec.errs[0], want) {
		t.Fatalf("expected %q, got %q", want, rec.errs)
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

func TestReverseOracleCatchesOffByOne(t *testing.T) {
	prop := &mutantRecorder{name: t.Name()}
	pbt.Check(prop, reverseTwiceProperty(offByOneReverse),
		pbt.Seed(1), pbt.NoSave(), pbt.NoReplay())

	reg := &mutantRecorder{name: t.Name()}
	checkReverseTwice(reg, offByOneReverse, []int{1})

	want := "reverse(reverse([1])) = [0]"
	if len(reg.errs) != 1 || reg.errs[0] != want {
		t.Fatalf("regression test: expected %q, got %q", want, reg.errs)
	}
	if len(prop.errs) != 1 || !strings.Contains(prop.errs[0], want) {
		t.Fatalf("property: expected %q, got %q", want, prop.errs)
	}
}

// snippet: end

func TestReverseLiteralFromJSONReport(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.jsonl")
	// snippet: draw-go-expression
	pbt.Check(&mutantRecorder{name: t.Name()}, reverseTwiceProperty(offByOneReverse),
		pbt.Seed(1), pbt.NoSave(), pbt.NoReplay(), pbt.ReportJSON(path))
	// snippet: end
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var run struct {
		Failures []struct{ Draws []json.RawMessage }
	}
	if err := json.Unmarshal(data, &run); err != nil || len(run.Failures) != 1 {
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
