// SPDX-FileCopyrightText: 2026 Yoshi Yamaguchi <ymotongpoo@gmail.com>
// SPDX-License-Identifier: Apache-2.0

package snippets

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"go.ymotongpoo.com/pbt"
)

func TestQueueJSONReport(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.jsonl")
	report := failureReport(t, "TestQueue", queueProperty(func() ticketQueue {
		return &leakyQueue{Queue{open: map[int]bool{}}}
	}), pbt.Seed(1), pbt.NoReplay(), pbt.ReportJSON(path))
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	type entry struct {
		Step   int
		Var    string
		Call   string
		Result string
		Panic  *string
	}
	var run struct {
		Schema   string
		Errors   []string
		Failures []struct {
			Messages []string
			Logs     []string
			Stateful *struct {
				Mode       string
				Failure    string
				Branch     int
				Step       int
				Command    string
				Error      string
				History    []entry
				Branches   [][]entry
				ModelState *string `json:"model_state"`
			}
		}
	}
	if err := json.Unmarshal(data, &run); err != nil {
		t.Fatal(err)
	}
	if run.Schema != "go.ymotongpoo.com/pbt/report/v1" || !slices.Equal(run.Errors, []string{report}) || len(run.Failures) != 1 {
		t.Fatalf("unexpected report %s", data)
	}
	f := run.Failures[0]
	s := f.Stateful
	if s == nil || s.Mode != "sequential" || s.Failure != "postcondition" || s.Branch != 0 || s.Step != 3 ||
		s.Command != "open()" || s.Error != "1 open tickets, want 0" || s.ModelState == nil || *s.ModelState != "[]" ||
		s.Branches == nil || len(s.Branches) != 0 {
		t.Fatalf("unexpected stateful failure %+v", s)
	}
	wantHistory := []entry{
		{Step: 1, Var: "var1", Call: "issue()", Result: "1"},
		{Step: 2, Var: "var2", Call: "close(var1)", Result: "<nil>"},
		{Step: 3, Var: "var3", Call: "open()", Result: "1"},
	}
	if !slices.Equal(s.History, wantHistory) {
		t.Fatalf("history = %+v, want %+v", s.History, wantHistory)
	}
	wantLogs := []string{
		"history:",
		"  1. var1 = issue() -> 1",
		"  2. var2 = close(var1) -> <nil>",
		"  3. var3 = open() -> 1",
		"model state before step 3: []",
	}
	if !slices.Equal(f.Logs, wantLogs) || !slices.Equal(f.Messages, []string{"step 3: postcondition of open() failed: 1 open tickets, want 0"}) {
		t.Fatalf("logs = %q, messages = %q", f.Logs, f.Messages)
	}
	t.Logf("JSON report:\n%s", data)
}
