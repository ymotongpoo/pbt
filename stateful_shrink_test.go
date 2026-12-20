// SPDX-FileCopyrightText: 2026 Yoshi Yamaguchi <ymotongpoo@gmail.com>
// SPDX-License-Identifier: Apache-2.0

package pbt

import (
	"fmt"
	"slices"
	"strconv"
	"testing"
)

// reuseStore issues len(links)+1 as the code of a new link, so a code that
// is in use is issued again after a delete.
type reuseStore struct{ links map[string]string }

func (s *reuseStore) shorten(url string) string {
	code := strconv.Itoa(len(s.links) + 1)
	s.links[code] = url
	return code
}

type reuseLink struct {
	code Var
	url  string
}

// reuseProperty is the store of issue #1. The shortest failing program has
// five commands, and the failing resolve picks its link with SampledFrom,
// so deleting an earlier shorten shifts which link the same choice picks.
func reuseProperty(t *T) {
	s := &reuseStore{links: map[string]string{}}
	var model []reuseLink
	shorten := Map(IntRange(0, 99), func(n int) Command {
		url := fmt.Sprintf("https://example.com/%d", n)
		return Command{
			Name: "shorten", Args: []any{url},
			Run:  func(Env) any { return s.shorten(url) },
			Next: func(v Var) { model = append(model, reuseLink{v, url}) },
		}
	})
	resolve := func() CommandGen {
		return Map(SampledFrom(model), func(l reuseLink) Command {
			return Command{
				Name: "resolve", Args: []any{l.code},
				Pre: func() bool { return slices.Contains(model, l) },
				Run: func(env Env) any { return s.links[Resolve[string](env, l.code)] },
				Post: func(_ Env, got any) error {
					if got != l.url {
						return fmt.Errorf("resolve returned %q, want %q", got, l.url)
					}
					return nil
				},
			}
		})
	}
	remove := func() CommandGen {
		return Map(SampledFrom(model), func(l reuseLink) Command {
			return Command{
				Name: "delete", Args: []any{l.code},
				Pre: func() bool { return slices.Contains(model, l) },
				Run: func(env Env) any { delete(s.links, Resolve[string](env, l.code)); return nil },
				Next: func(Var) {
					model = slices.DeleteFunc(model, func(m reuseLink) bool { return m == l })
				},
			}
		})
	}
	commands := func() CommandGen {
		if len(model) == 0 {
			return shorten
		}
		return Frequency(W(3, shorten), W(2, resolve()), W(1, remove()))
	}
	Commands(func() { model = nil }, commands).Draw(t, "cmds").RunSequential(t)
}

// TestShrinkDeletesACommandAnEarlierSampleDependsOn checks that shrinking
// reaches the shortest program when a later command samples a result of an
// earlier one: deleting an earlier command must lower the later index in
// the same candidate, or the later command picks another result and the
// failure disappears (issue #1).
func TestShrinkDeletesACommandAnEarlierSampleDependsOn(t *testing.T) {
	seeds := 50
	if testing.Short() {
		seeds = 10
	}
	lengths := map[int]int{}
	for seed := range uint64(seeds) {
		c := counterexample(t, reuseProperty, Seed(seed+1))
		p := drawn[Program](t, c, 0)
		lengths[p.Len()]++
		if p.Len() != 5 {
			t.Errorf("seed %d: shrank to %d commands, want 5:\n%v", seed+1, p.Len(), p)
		}
	}
	t.Logf("lengths after shrinking: %v", lengths)
}

type ticketQueue struct {
	next int
	open []int
}

func (q *ticketQueue) issue() (int, bool) {
	const capacity = 5
	if len(q.open) == capacity {
		q.open = q.open[1:] // bug: drops oldest instead of refusing
	}
	q.next++
	q.open = append(q.open, q.next)
	return q.next, true
}

func (q *ticketQueue) close(id int) bool {
	i := slices.Index(q.open, id)
	if i < 0 {
		return false
	}
	q.open = slices.Delete(q.open, i, i+1)
	return true
}

type issuedTicket struct {
	id int
	ok bool
}

// zeroChoiceBranchProperty is the reproducer of issue #27: the command
// generator returns Just(issue) when the model is empty (drawing no choice)
// and a Frequency otherwise. The shortest failing program has 6 issue commands.
func zeroChoiceBranchProperty(t *T) {
	const capacity = 5
	var q *ticketQueue
	var open []Var

	issue := Just(Command{
		Name: "issue",
		Run: func(Env) any {
			id, ok := q.issue()
			return issuedTicket{id, ok}
		},
		Next: func(v Var) {
			if len(open) < capacity {
				open = append(open, v)
			}
		},
		Post: func(_ Env, got any) error {
			if ok := got.(issuedTicket).ok; ok != (len(open) < capacity) {
				return fmt.Errorf("issue with %d open tickets returned %t", len(open), ok)
			}
			return nil
		},
	})
	closeTicket := func() CommandGen {
		return Map(SampledFrom(open), func(v Var) Command {
			return Command{
				Name: "close", Args: []any{v},
				Pre:  func() bool { return slices.Contains(open, v) },
				Run:  func(env Env) any { return q.close(Resolve[issuedTicket](env, v).id) },
				Next: func(Var) { open = slices.DeleteFunc(open, func(o Var) bool { return o == v }) },
			}
		})
	}
	commands := func() CommandGen {
		if len(open) == 0 {
			return issue
		}
		return Frequency(W(3, issue), W(2, closeTicket()))
	}
	init := func() { q, open = &ticketQueue{}, nil }

	Commands(init, commands).Draw(t, "cmds").RunSequential(t)
}

// TestShrinkZeroChoiceCommandBranch checks that shrinking reaches the
// shortest failing program even when a branch of the command generator
// draws no choice (issue #27).
func TestShrinkZeroChoiceCommandBranch(t *testing.T) {
	seeds := 100
	if testing.Short() {
		seeds = 20
	}
	lengths := map[int]int{}
	for seed := range uint64(seeds) {
		c := counterexample(t, zeroChoiceBranchProperty, Seed(seed+1))
		p := drawn[Program](t, c, 0)
		lengths[p.Len()]++
		if p.Len() != 6 {
			t.Errorf("seed %d: shrank to %d commands, want 6:\n%v", seed+1, p.Len(), p)
		}
	}
	t.Logf("lengths after shrinking: %v", lengths)
}
