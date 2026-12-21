// SPDX-FileCopyrightText: 2026 Yoshi Yamaguchi <ymotongpoo@gmail.com>
// SPDX-License-Identifier: Apache-2.0

package snippets

import (
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"go.ymotongpoo.com/pbt"
)

// snippet: check-fails
func TestPortPropertyCatchesBug(t *testing.T) {
	failures := pbt.CheckFails(t, portProperty)
	if len(failures) != 1 {
		t.Fatalf("got %d failures, want 1", len(failures))
	}
	f := failures[0]
	t.Logf("counterexample:\n%s", f.Report)
	if f.Kind != pbt.FailureAssertion {
		t.Errorf("kind = %v, want %v", f.Kind, pbt.FailureAssertion)
	}
	if want := []string{`parsePort("0") accepted 0`}; !slices.Equal(f.Messages, want) {
		t.Errorf("messages = %q, want %q", f.Messages, want)
	}
}

// snippet: end

// snippet: check-fails-causes
func TestPortPropertyCatchesBothBugs(t *testing.T) {
	failures := pbt.CheckFails(t, namedPortProperty, pbt.MaxFailures(2))
	if len(failures) != 2 {
		t.Fatalf("got %d failures, want 2", len(failures))
	}
	var causes []string
	for _, f := range failures {
		if f.Kind != pbt.FailureAssertion || !f.HasSignature {
			t.Errorf("kind = %v, named = %v", f.Kind, f.HasSignature)
		}
		causes = append(causes, f.Signature)
	}
	slices.Sort(causes)
	want := []string{"accepted invalid port", "rejected valid port"}
	if !slices.Equal(causes, want) {
		t.Errorf("causes = %q, want %q", causes, want)
	}
}

// snippet: end

// The guide quotes the report of the listing check-fails.
func TestCheckFailsReport(t *testing.T) {
	rec := &recorder{name: "TestPortPropertyCatchesBug"}
	failures := pbt.CheckFails(rec, portProperty)
	if len(failures) != 1 || len(rec.errs) != 0 {
		t.Fatalf("failures = %v, errors = %q", failures, rec.errs)
	}
	t.Logf("report:\n%s", failures[0].Report)
	want := strings.Join([]string{
		"[pbt] property failed after 3 passed checks and 9 shrink steps (size 4)",
		`[pbt] s (StringOf(SampledFrom(10 values))) = "0"`,
		`[pbt] error: parsePort("0") accepted 0`,
		"[pbt] reproduce: go test -run '^TestPortPropertyCatchesBug$'",
	}, "\n")
	if failures[0].Report != want {
		t.Fatalf("report =\n%s\nwant\n%s", failures[0].Report, want)
	}
}

// A property panic has its text in Report and no entry in Messages, and
// an empty signature still counts as a name.
func TestCheckFailsPanicAndEmptySignature(t *testing.T) {
	failures := pbt.CheckFails(t, func(t *pbt.T) {
		var xs []int
		_ = xs[pbt.IntRange(0, 3).Draw(t, "i")]
	})
	if len(failures) != 1 {
		t.Fatalf("got %d failures, want 1", len(failures))
	}
	f := failures[0]
	t.Logf("panic report:\n%s", f.Report)
	if f.Kind != pbt.FailurePanic || len(f.Messages) != 0 || f.HasSignature {
		t.Errorf("kind = %v, messages = %q, named = %v", f.Kind, f.Messages, f.HasSignature)
	}
	mustContain(t, f.Report, "index out of range [0] with length 0")

	failures = pbt.CheckFails(t, func(t *pbt.T) {
		t.Signature("")
		t.Fatalf("always")
	})
	if len(failures) != 1 {
		t.Fatalf("got %d failures, want 1", len(failures))
	}
	if f := failures[0]; !f.HasSignature || f.Signature != "" {
		t.Errorf("named = %v, signature = %q", f.HasSignature, f.Signature)
	}
}

// The limit of MaxFailures is an upper bound: one cause gives one failure
// and no error.
func TestCheckFailsLimitIsUpperBound(t *testing.T) {
	rec := &recorder{name: "TestOneCause"}
	failures := pbt.CheckFails(rec, func(t *pbt.T) {
		if n := pbt.IntRange(0, 9).Draw(t, "n"); n > 4 {
			t.Fatalf("n = %d", n)
		}
	}, pbt.MaxFailures(2))
	if len(failures) != 1 || len(rec.errs) != 0 {
		t.Fatalf("failures = %v, errors = %q", failures, rec.errs)
	}
}

// The guide quotes what CheckFails reports when it returns no failure.
func TestCheckFailsWithoutCounterexample(t *testing.T) {
	run := func(name string, prop pbt.Property, opts ...pbt.Option) string {
		t.Helper()
		rec := &recorder{name: name}
		if failures := pbt.CheckFails(rec, prop, opts...); failures != nil {
			t.Fatalf("%s: unexpected failures %v", name, failures)
		}
		if len(rec.errs) != 1 {
			t.Fatalf("%s: want one error, got %q", name, rec.errs)
		}
		t.Logf("%s:\n%s", name, rec.errs[0])
		return rec.errs[0]
	}
	passing := func(t *pbt.T) { pbt.Int().Draw(t, "n") }
	if got, want := run("TestPass", passing), "[pbt] expected a failing case, but 100 checks passed"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	// synctest advances time without waiting three real seconds.
	synctest.Test(t, func(*testing.T) {
		got := run("TestBudget", func(*pbt.T) { time.Sleep(time.Second) },
			pbt.Checks(1000), pbt.Budget(3*time.Second))
		if want := "[pbt] expected a failing case, but the 3s budget ended after 3 passed checks"; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})
	// The guide quotes these three diagnostics, which have no "expected a failing case".
	gaveUp := run("TestGiveUp", func(t *pbt.T) {
		t.Assume(pbt.IntRange(0, 9).Draw(t, "n") > 9)
	}, pbt.Checks(10))
	shortfall := run("TestShortfall", func(t *pbt.T) {
		t.Cover(pbt.IntRange(0, 9).Draw(t, "n") > 9, 50, "large")
	}, pbt.CheckCoverage())
	health := run("TestHealth", longNameProperty, pbt.CheckHealth())
	for i, want := range []string{
		"[pbt] gave up after 101 discarded test cases (0 passed); last reason: assumption failed; sources: Assume at check_fails_test.go:146 (101 discards)",
		"[pbt] insufficient coverage:\n[pbt]   large: 0.0% of 100 cases, required 50.0%",
		"[pbt] health: HealthFilter: 629 of 729 cases were discarded; most by Assume at health_test.go:18 (629) (IgnoreHealth(HealthFilter) hides it)",
	} {
		if got := []string{gaveUp, shortfall, health}[i]; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

// The guide quotes the verbose summaries.
func TestCheckFailsVerboseSummary(t *testing.T) {
	rec := &recorder{name: "TestPortPropertyCatchesBug"}
	pbt.CheckFails(rec, portProperty, pbt.Verbose())
	logs := strings.Join(rec.logs, "\n")
	t.Logf("logs:\n%s", logs)
	if len(rec.errs) != 0 || rec.logs[len(rec.logs)-1] != "[pbt] failed as expected after 3 passed checks (seed 0x1)" {
		t.Fatalf("errors = %q, last log = %q", rec.errs, rec.logs[len(rec.logs)-1])
	}
	rec = &recorder{name: "TestPortPropertyCatchesBothBugs"}
	pbt.CheckFails(rec, namedPortProperty, pbt.Verbose(), pbt.MaxFailures(2))
	if len(rec.errs) != 0 || rec.logs[len(rec.logs)-1] != "[pbt] failed as expected with 2 failures after 6 passed checks (seed 0x1)" {
		t.Fatalf("errors = %q, last log = %q", rec.errs, rec.logs[len(rec.logs)-1])
	}
}
