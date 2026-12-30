// SPDX-FileCopyrightText: 2026 Yoshi Yamaguchi <ymotongpoo@gmail.com>
// SPDX-License-Identifier: Apache-2.0

package pbt_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"go.ymotongpoo.com/pbt"
)

const logPositionChild = "PBT_LOG_POSITION_CHILD"

// TestLogPositions runs TestLogPositionChild in a second process and reads
// the positions that package testing gave to the messages of pbt. Each one
// must name this file: a message with a source file of pbt as its position
// means that a function between the call to Check and the call to Logf or
// Errorf did not call Helper. The strict fakeTB of check_test.go checks the
// same for every test of the package, by its own copy of the rule of
// testing; this test checks it against testing itself.
func TestLogPositions(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestLogPositionChild$", "-test.v")
	// The child gets none of the PBT_* variables of the parent: a setting
	// from the shell of a developer would change what the scenarios log.
	// Windows does not tell the case of a name apart, so neither does the
	// filter. The marker comes last.
	cmd.Env = nil
	for _, kv := range os.Environ() {
		if len(kv) < 4 || !strings.EqualFold(kv[:4], "PBT_") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, logPositionChild+"=1")
	// An empty directory, so that no saved case under testdata/pbt of the
	// package is replayed in place of a scenario.
	cmd.Dir = t.TempDir()
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("child exit = %v, want status 1 from the failing properties\n%s", err, out)
	}

	coverage := "coverage-guided: run is not instrumented"
	if testing.CoverMode() != "" {
		coverage = `coverage-guided: \d+ of \d+ passing cases reached new code`
	}
	const start = "start: reproduce with go test"
	want := map[string][]string{
		"multiple":    {"failure 1 of"},
		"pass":        {start, "OK, passed"},
		"discard":     {"gave up after"},
		"replay":      {`replayed .+: the property passes on it`, "cannot replay"},
		"healthWarn":  {"health: HealthFilter"},
		"healthError": {"health: HealthFilter"},
		"saved":       {`saved counterexample .+ passes`, "skipping"},
		"coverage":    {start, coverage},
		"shrink":      {"shrink step "},
		"json":        {start, "property failed after"},
		"exists":      {start, "witness found"},
		"checkFails":  {"expected a failing case, but 3 checks passed"},
		"expected":    {start, `failed as expected after 0 passed checks \(seed 0x1\)`},
		"makeCheck":   {start, "property failed after"},
	}
	prefix := regexp.MustCompile(`^(\S+\.go):\d+: (.*)$`)
	messages := make(map[string][]string)
	var subtest string
	for line := range strings.SplitSeq(string(out), "\n") {
		if name, ok := strings.CutPrefix(line, "=== RUN   TestLogPositionChild/"); ok {
			subtest = name
		}
		match := prefix.FindStringSubmatch(strings.TrimSpace(line))
		if match == nil {
			continue
		}
		if match[1] != "log_position_test.go" {
			t.Errorf("%s: wrong source file in %s", subtest, line)
		}
		messages[subtest] = append(messages[subtest], match[2])
	}
	for name, patterns := range want {
		for _, pattern := range patterns {
			if !regexp.MustCompile(pattern).MatchString(strings.Join(messages[name], "\n")) {
				t.Errorf("%s: missing prefixed message matching %q\n%s", name, pattern, out)
			}
		}
	}
}

func TestLogPositionChild(t *testing.T) {
	if os.Getenv(logPositionChild) != "1" {
		t.Skip("run by TestLogPositions")
	}
	pass := func(*pbt.T) {}
	fail := func(pt *pbt.T) {
		if x := pbt.IntRange(0, 1000).Draw(pt, "x"); x >= 500 {
			pt.Fatal("x >= 500")
		}
	}
	t.Run("multiple", func(t *testing.T) {
		pbt.Check(t, fail, pbt.Seed(1), pbt.MaxFailures(2), pbt.NoSave())
	})
	t.Run("pass", func(t *testing.T) {
		pbt.Check(t, pass, pbt.Seed(1), pbt.MaxFailures(2), pbt.Verbose(), pbt.NoSave())
	})
	t.Run("discard", func(t *testing.T) {
		pbt.Check(t, (*pbt.T).SkipNow, pbt.Seed(1), pbt.MaxFailures(2), pbt.Checks(1), pbt.NoSave())
	})

	dir := t.TempDir()
	var saved string
	t.Run("saved", func(t *testing.T) {
		pbt.Check(t, func(pt *pbt.T) { pt.Fatal("save this case") }, pbt.Seed(1), pbt.TestdataDir(dir))
		caseDir := filepath.Join(dir, t.Name())
		files, err := os.ReadDir(caseDir)
		if err != nil || len(files) != 1 {
			t.Fatalf("saved cases = %v, err = %v", files, err)
		}
		saved = filepath.Join(caseDir, files[0].Name())
		if err := os.WriteFile(filepath.Join(caseDir, "stray"), []byte("invalid"), 0600); err != nil {
			t.Fatal(err)
		}
		pbt.Check(t, pass, pbt.Seed(1), pbt.TestdataDir(dir), pbt.Verbose())
	})
	t.Run("replay", func(t *testing.T) {
		pbt.Check(t, pass, pbt.Seed(1), pbt.MaxFailures(2), pbt.ReplayFile(saved), pbt.NoSave())
		pbt.Check(t, pass, pbt.Seed(1), pbt.MaxFailures(2), pbt.ReplayFile(filepath.Join(dir, "missing")), pbt.NoSave())
	})

	n := 0
	discardHalf := func(pt *pbt.T) {
		n++
		pt.Assume(n%2 == 0)
	}
	t.Run("healthWarn", func(t *testing.T) {
		pbt.Check(t, discardHalf, pbt.Seed(1), pbt.Checks(30), pbt.NoSave())
	})
	t.Run("healthError", func(t *testing.T) {
		pbt.Check(t, discardHalf, pbt.Seed(1), pbt.Checks(30), pbt.CheckHealth(pbt.HealthFilter), pbt.NoSave())
	})
	t.Run("coverage", func(t *testing.T) {
		pbt.Check(t, pass, pbt.Seed(1), pbt.CoverageGuided(), pbt.Verbose(), pbt.NoSave())
	})
	t.Run("shrink", func(t *testing.T) {
		pbt.Check(t, fail, pbt.Seed(1), pbt.Verbose(), pbt.NoSave())
	})
	t.Run("json", func(t *testing.T) {
		pbt.Check(t, fail, pbt.Seed(1), pbt.ReportJSON(filepath.Join(dir, "report.jsonl")), pbt.Verbose(), pbt.NoSave())
	})
	t.Run("exists", func(t *testing.T) {
		pbt.CheckExists(t, pass, pbt.Seed(1), pbt.Verbose(), pbt.NoSave())
	})
	t.Run("checkFails", func(t *testing.T) {
		pbt.CheckFails(t, pass, pbt.Checks(3), pbt.MaxFailures(2))
	})
	t.Run("expected", func(t *testing.T) {
		pbt.CheckFails(t, func(pt *pbt.T) { pt.Error("broken") }, pbt.Verbose())
	})
	// The test function is a closure of MakeCheck, so the position is the
	// call to Run.
	t.Run("makeCheck", pbt.MakeCheck(fail, pbt.Seed(1), pbt.Verbose(), pbt.NoSave()))
}
