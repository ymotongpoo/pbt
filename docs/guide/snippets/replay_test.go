// SPDX-FileCopyrightText: 2026 Yoshi Yamaguchi <ymotongpoo@gmail.com>
// SPDX-License-Identifier: Apache-2.0

package snippets

import (
	"flag"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"go.ymotongpoo.com/pbt"
)

// snippet: discarded-replay
// An earlier version of this property failed for n = 500, and pbt saved the
// case. The Assume came with a later change and discards the saved case.
var halfProperty = func(t *pbt.T) {
	n := pbt.IntRange(0, 1000).Draw(t, "n")
	t.Assume(n < 500)
	if half := n / 2; half >= 250 {
		t.Fatalf("half of %d is %d", n, half)
	}
}

// snippet: end

// The guide quotes the warning with the line of the Assume above. This file
// holds nothing else, so that the line moves only with the listing.
func TestDiscardedReplayWarning(t *testing.T) {
	if f := flag.Lookup("pbt.nosave"); f != nil && f.Value.String() == "true" {
		t.Skip("the test saves a case and replays it, which -pbt.nosave prevents")
	}
	// PBT_NOSAVE of a run for a whole module would prevent it too. A test
	// cannot take a flag back, and it can clear the variable.
	t.Setenv("PBT_NOSAVE", "")
	// The saved case goes under testdata/pbt of an empty directory, so that
	// the warning names the path that a test of a package would show.
	t.Chdir(t.TempDir())
	dir := filepath.Join("testdata", "pbt", "TestHalf") + string(filepath.Separator)
	rec := &recorder{name: "TestHalf"}
	pbt.Check(rec, func(t *pbt.T) { // the version before the Assume
		n := pbt.IntRange(0, 1000).Draw(t, "n")
		if half := n / 2; half >= 250 {
			t.Fatalf("half of %d is %d", n, half)
		}
	}, pbt.Seed(1))
	if len(rec.errs) != 1 || !strings.Contains(rec.errs[0], "n (IntRange(0, 1000)) = 500") ||
		!strings.Contains(rec.errs[0], "saved to "+dir) {
		t.Fatalf("the earlier version did not save n = 500: %q", rec.errs)
	}
	logs := passingLogs(t, "TestHalf", halfProperty, pbt.Seed(1))
	mustContain(t, logs,
		"[pbt] health: HealthStale: saved case "+strings.TrimSuffix(strconv.Quote(dir), `"`),
		" is stale: the replay was discarded by Assume at replay_test.go:21 (assumption failed), so it does not count as a test (CheckHealth(HealthStale) makes this fail; IgnoreHealth(HealthStale) hides it)")
	rec = &recorder{name: "TestHalf"}
	pbt.Check(rec, halfProperty, pbt.Seed(1), pbt.NoSave(), pbt.CheckHealth(pbt.HealthStale))
	if len(rec.errs) != 1 || !strings.Contains(rec.errs[0], "HealthStale") {
		t.Fatalf("CheckHealth(HealthStale) did not fail the run: %q", rec.errs)
	}
}
