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

// An empty queue can only issue a ticket, so its command generator draws
// no choice. The shrinker must still be able to delete an issue/close
// pair that leaves the queue empty (issue #27).
func TestShrinkDeletesCommandsThatDrawNoChoice(t *testing.T) {
	const capacity = 5
	prop := func(t *T) {
		var open []Var
		issue := Just(Command{
			Name: "issue",
			Run:  func(Env) any { return true }, // bug: accepts even when full
			Next: func(v Var) {
				if len(open) < capacity {
					open = append(open, v)
				}
			},
			Post: func(_ Env, got any) error {
				if got != (len(open) < capacity) {
					return fmt.Errorf("issue with %d open tickets returned %v", len(open), got)
				}
				return nil
			},
		})
		commands := func() CommandGen {
			if len(open) == 0 {
				return issue
			}
			closeTicket := Map(SampledFrom(open), func(v Var) Command {
				return Command{
					Name: "close", Args: []any{v},
					Pre:  func() bool { return slices.Contains(open, v) },
					Next: func(Var) { open = slices.DeleteFunc(open, func(o Var) bool { return o == v }) },
				}
			})
			return Frequency(W(3, issue), W(2, closeTicket))
		}
		Commands(func() { open = nil }, commands).Draw(t, "cmds").RunSequential(t)
	}
	seeds := uint64(100)
	if testing.Short() {
		seeds = 10
	}
	for seed := uint64(1); seed <= seeds; seed++ {
		c := counterexample(t, prop, Seed(seed))
		p := drawn[Program](t, c, 0)
		if p.Len() != capacity+1 || slices.ContainsFunc(p.Steps(), func(s Step) bool { return s.Command.Name != "issue" }) {
			t.Errorf("seed %d: want %d issue commands, got:\n%v", seed, capacity+1, p)
		}
	}
}
