// SPDX-FileCopyrightText: 2026 Yoshi Yamaguchi <ymotongpoo@gmail.com>
// SPDX-License-Identifier: Apache-2.0

package snippets

import (
	"fmt"
	"strings"
	"testing"

	"go.ymotongpoo.com/pbt"
)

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
