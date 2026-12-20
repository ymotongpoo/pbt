// SPDX-FileCopyrightText: 2026 Yoshi Yamaguchi <ymotongpoo@gmail.com>
// SPDX-License-Identifier: Apache-2.0

package snippets

import (
	"fmt"
	"testing"

	"go.ymotongpoo.com/pbt"
)

// snippet: limited-queue
const capacity = 5

type limitedQueue struct{ ticketQueue }

func (q limitedQueue) Issue() int {
	if q.Open() >= capacity {
		return 0
	}
	return q.ticketQueue.Issue()
}

// snippet: end

// snippet: full-queue
func fullQueueProperty(newQueue func() ticketQueue, opts ...pbt.StatefulOption) pbt.Property {
	return func(t *pbt.T) {
		q := limitedQueue{newQueue()}
		var open []pbt.Var
		var filled bool
		init := func() { open, filled = nil, false }

		issue := pbt.Just(pbt.Command{
			Name: "issue",
			Run:  func(pbt.Env) any { return q.Issue() },
			Next: func(v pbt.Var) {
				if len(open) < capacity {
					open = append(open, v)
				}
				filled = filled || len(open) == capacity
			},
			Post: func(_ pbt.Env, got any) error {
				refused := got == 0
				if refused != (len(open) == capacity) {
					return fmt.Errorf("issue returned %v with %d open tickets", got, len(open))
				}
				return nil
			},
		})
		commands := func() pbt.CommandGen {
			if !filled || len(open) == 0 {
				return issue
			}
			v := open[0]
			closeOldest := pbt.Just(pbt.Command{
				Name: "close", Args: []any{v},
				Pre:  func() bool { return len(open) > 0 && open[0] == v },
				Run:  func(env pbt.Env) any { return q.Close(pbt.Resolve[int](env, v)) },
				Next: func(pbt.Var) { open = open[1:] },
				Post: func(_ pbt.Env, got any) error {
					if got != nil {
						return fmt.Errorf("close failed: %v", got)
					}
					if n := q.Open(); n != len(open)-1 {
						return fmt.Errorf("%d open tickets, want %d", n, len(open)-1)
					}
					return nil
				},
			})
			return pbt.Frequency(pbt.W(3, issue), pbt.W(2, closeOldest))
		}

		prog := pbt.Commands(init, commands, opts...).Draw(t, "cmds")
		t.Cover(filled, 100, "full")
		prog.RunSequential(t)
	}
}

func TestFullQueue(t *testing.T) {
	prop := fullQueueProperty(func() ticketQueue { return NewQueue() }, pbt.Length(capacity, 30))
	pbt.Check(t, prop, pbt.CheckCoverage())
}

// snippet: end

func TestFullQueueWithoutLength(t *testing.T) {
	prop := fullQueueProperty(func() ticketQueue { return NewQueue() })
	report := failureReport(t, t.Name(), prop, pbt.CheckCoverage(), pbt.Seed(1), pbt.NoReplay())
	mustContain(t, report, "insufficient coverage", "full:", "required 100.0%")
}

func TestFullQueueReport(t *testing.T) {
	prop := fullQueueProperty(func() ticketQueue {
		return &leakyQueue{Queue{open: map[int]bool{}}}
	}, pbt.Length(capacity, 30))
	report := failureReport(t, t.Name(), prop, pbt.CheckCoverage(), pbt.Seed(1), pbt.NoReplay())
	for i := 1; i <= capacity; i++ {
		mustContain(t, report, fmt.Sprintf("var%d = issue()", i))
	}
	mustContain(t, report, "var6 = close(var1)", "step 6: postcondition of close(var1) failed: 5 open tickets, want 4")
}
