// SPDX-FileCopyrightText: 2026 Yoshi Yamaguchi <ymotongpoo@gmail.com>
// SPDX-License-Identifier: Apache-2.0

package snippets

import (
	"strings"
	"testing"
	"time"

	"go.ymotongpoo.com/pbt"
)

// nearDeadline is a recorder whose test deadline has come, as that of a
// *testing.T has at the end of go test -timeout. The cap before the deadline
// has then passed when Check finds a failure.
type nearDeadline struct{ recorder }

func (*nearDeadline) Deadline() (time.Time, bool) { return time.Now(), true }

func nearDeadlineReport(t *testing.T, name string, prop pbt.Property, opts ...pbt.Option) string {
	t.Helper()
	rec := &nearDeadline{recorder{name: name}}
	pbt.Check(rec, prop, append([]pbt.Option{pbt.NoSave(), pbt.NoReplay()}, opts...)...)
	if len(rec.errs) != 1 {
		t.Fatalf("expected one failure report, got %d: %q (logs %q)", len(rec.errs), rec.errs, rec.logs)
	}
	t.Logf("report:\n%s", rec.errs[0])
	return rec.errs[0]
}

// The note of chapter 3: the case is reported as found, without a shrink.
func TestDeadlineStopsShrinking(t *testing.T) {
	report := nearDeadlineReport(t, "TestSum", func(t *pbt.T) {
		xs := pbt.SliceOf(pbt.IntRange(0, 100)).Draw(t, "xs")
		if len(xs) > 3 {
			t.Fatalf("%d elements", len(xs))
		}
	}, pbt.Seed(1))
	mustContain(t, report, " and 0 shrink steps",
		"[pbt] health: HealthShrink: shrinking stopped after 0 steps: the test deadline is near; raise go test -timeout to leave time for shrinking (IgnoreHealth(HealthShrink) hides it)")
}

// The lines of chapter 5: the analysis is skipped and gives no rates.
func TestDeadlineSkipsCausality(t *testing.T) {
	report := nearDeadlineReport(t, "TestDelayedWrite", delayedWriteProperty,
		pbt.Seed(1), pbt.Causality(32))
	mustContain(t, report, "step 6: postcondition of read() failed",
		"[pbt] causality (32 continuations per prefix, seed 0x1):\n[pbt]   skipped: the test deadline is near")
	if got := "fail with the same identity"; strings.Contains(report, got) {
		t.Errorf("unexpected %q in:\n%s", got, report)
	}
}
