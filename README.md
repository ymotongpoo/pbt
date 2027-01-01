# pbt

[![Go Reference][godev-badge]][godev]
[![User guide][guide-badge]][guide]
[![日本語ガイド][guide-ja-badge]][guide-ja]
[![llms.txt][llms-badge]][llms]
<br>
[![Release][release-badge]][release]
[![Coverage][codecov-badge]][codecov]
[![Go version][go-badge]](go.mod)
[![Dependencies][deps-badge]](go.mod)
[![License][license-badge]](LICENSE.md)

Property-based testing for Go, with the feature set of Erlang's
[PropEr](https://proper-testing.github.io/), in pure Go without
dependencies.

> [!TIP]
> **Start with the [user guide][guide]** ([日本語][guide-ja]).
> It explains pbt chapter by chapter, from a first property to stateful,
> parallel and targeted testing. Its examples are tests in this
> repository, and the reports it quotes are their real output.

> [!NOTE]
> pbt is under development. The API may change before v1.0; see
> [CHANGELOG.md](CHANGELOG.md).

## Install

pbt requires Go 1.25 or later.

```sh
go get go.ymotongpoo.com/pbt
```

```go
import "go.ymotongpoo.com/pbt"
import "go.ymotongpoo.com/pbt/format" // strings in standard formats
```

## A stateless property

```go
func TestBiggest(t *testing.T) {
	pbt.Check(t, func(t *pbt.T) {
		xs := pbt.SliceOfN(pbt.Int(), 1, -1).Draw(t, "xs")
		sorted := slices.Clone(xs)
		slices.Sort(sorted)
		if got, want := biggest(xs), sorted[len(sorted)-1]; got != want {
			t.Fatalf("biggest(%v) = %d, want %d", xs, got, want)
		}
	})
}
```

When the property fails, `Check` shrinks the input and reports every value
the property drew:

```text
[pbt] property failed after 12 passed checks and 20 shrink steps (size 13)
[pbt] xs (SliceOfN(Int(), 1, -1)) = []int{-1}
[pbt] error: biggest([-1]) = 0, want -1
[pbt] saved to testdata/pbt/TestBiggest/6a6ace295659fcc6a8c2fb16837afdaa; go test replays it until the file is deleted
[pbt] reproduce: go test -run '^TestBiggest$' -pbt.seed=0x1
```

Every later `go test` run replays the saved case, so a fixed bug stays
fixed. [Getting started][guide] explains the report, the saved case and
the replay.

## A stateful property

A command carries its arguments, knows how it changes the model (`Next`)
and checks what the real system answers (`Post`). The model and the system
are variables of the test, and the commands are closures over them.
`Commands` generates a sequence of commands, and `RunSequential` runs it
and checks every postcondition.

```go
func TestCache(t *testing.T) {
	pbt.Check(t, func(t *pbt.T) {
		c := newCache()        // the system under test
		model := map[int]int{} // what the test believes it holds
		put := pbt.Custom("put", func(t *pbt.T) pbt.Command {
			k, v := pbt.IntRange(1, 10).Draw(t, ""), pbt.Int().Draw(t, "")
			return pbt.Command{Name: "put", Args: []any{k, v},
				Run:  func(pbt.Env) any { c.Put(k, v); return nil },
				Next: func(pbt.Var) { model[k] = v }}
		})
		get := pbt.Map(pbt.IntRange(1, 10), func(k int) pbt.Command {
			return pbt.Command{Name: "get", Args: []any{k},
				Run: func(pbt.Env) any { v, _ := c.Get(k); return v },
				Post: func(_ pbt.Env, got any) error {
					if want := model[k]; got != want {
						return fmt.Errorf("get(%d) = %v, want %v", k, got, want)
					}
					return nil
				}}
		})
		commands := func() pbt.CommandGen { return pbt.Frequency(pbt.W(3, put), pbt.W(1, get)) }
		prog := pbt.Commands(func() { clear(model) }, commands).Draw(t, "cmds")
		prog.RunSequential(t)
	})
}
```

[Stateful testing][ch05] explains the model, symbolic results (`pbt.Var`)
and the report of a stateful failure.

## Features

Each item links to the chapter of the guide that explains it.

- Typed generators with automatic shrinking, including times, `net/netip`
  addresses, Unicode classes and regular expressions
  ([Generators][ch01], [Shrinking][ch03]).
- Control over distributions, with statistics and coverage requirements
  that check them, and health checks that warn about wasted input
  ([Size, distribution and statistics][ch02]).
- Saved failing cases, several distinct failures per run, time budgets,
  JSON reports and observations for
  [Tyche](https://github.com/tyche-pbt/tyche-extension)
  ([Properties and runs][ch04]).
- `CheckFails`, which runs a property against a planted bug and returns
  the counterexamples, so that a test can check that an oracle fails for
  the expected cause ([Expecting a failure][checkfails]).
- Stateful and parallel command testing, and an analysis that finds the
  command that caused a failure ([Stateful testing][ch05],
  [Parallel testing][ch06]).
- State machines with named states and weighted transitions
  ([State machines][ch07]).
- Targeted search, coverage-guided search and existential properties
  ([Targeted search and existence][ch08]).
- Generators derived from types, at run time with `Make` or as source with
  `pbtgen` ([Generators from types][ch09]).
- Strings in the formats that RFCs and ISO standards define, in the
  package `format` ([Standard formats][ch10]).

The flags and options of a run are in the table of
[Options and flags][flags]. [Running properties in CI][ch13] shows how to
check pull requests, schedule longer searches and replay failures locally.

## Testing a project with a coding agent

Coding agents start from [llms.txt][llms], which lists the steps of testing
a project with pbt and indexes the Markdown version of every guide page.
To have an agent look for bugs in a project, give it a prompt such as this
one. The chapter [Testing a project with an agent][ch12] explains each
step.

```text
Test <package or project> with pbt (go.ymotongpoo.com/pbt). Start from
https://go.ymotongpoo.com/pbt/llms.txt and follow its section "Testing a
project with pbt". Write properties for the places where a bug would hurt
most, run them until they find bugs or the evidence says to move on,
triage every failure, and report each real bug to me with its reproducer.
Do not change the code under test, weaken a property or delete a saved
case to make a run pass.
```

## More

- [Package documentation][godev] on pkg.go.dev, with runnable examples.
- [MIGRATION.md](MIGRATION.md) maps rapid's API onto pbt, and
  [BENCHMARK.md](BENCHMARK.md) compares the two.
- [DESIGN.md](DESIGN.md) ([日本語](DESIGN.ja.md)) records the design
  decisions and compares pbt with PropEr, QuickCheck, Hypothesis, rapid,
  Hegel and ephyra.
- [examples/](examples) ports every chapter of the book *PropEr Testing*
  by Fred Hebert, tests realistic systems in `practical/`, and holds the
  Go examples of the Japanese book 『プロパティはどう思いつくのか』 in
  `discovery/` (work in progress). [Where to go next][ch11] describes them.
- [CHANGELOG.md](CHANGELOG.md) lists the changes of each release.
- [AGENTS.md](AGENTS.md) is for coding agents that work on this repository.

## Contributing

Issues are welcome at any time. A pull request must resolve an open issue
that has the `pr-ready` label, and must declare the AI models that helped
to write it, with their reasoning levels. An automated check closes a pull
request that breaks either rule. A person must also read and understand
the change, and the description must say what that person did.
[CONTRIBUTING.md](CONTRIBUTING.md) has the details.

## License

[Apache License 2.0](LICENSE.md)

[godev]: https://pkg.go.dev/go.ymotongpoo.com/pbt
[godev-badge]: https://pkg.go.dev/badge/go.ymotongpoo.com/pbt.svg
[guide]: https://go.ymotongpoo.com/pbt/guide/
[guide-badge]: https://img.shields.io/badge/docs-user%20guide-blue
[guide-ja]: https://go.ymotongpoo.com/pbt/guide/ja/
[guide-ja-badge]: https://img.shields.io/badge/docs-%E6%97%A5%E6%9C%AC%E8%AA%9E%E3%82%AC%E3%82%A4%E3%83%89-blue
[llms]: https://go.ymotongpoo.com/pbt/llms.txt
[llms-badge]: https://img.shields.io/badge/agents-llms.txt-8A2BE2
[release]: https://github.com/ymotongpoo/pbt/releases/latest
[release-badge]: https://img.shields.io/github/v/release/ymotongpoo/pbt
[codecov]: https://codecov.io/gh/ymotongpoo/pbt
[codecov-badge]: https://codecov.io/gh/ymotongpoo/pbt/graph/badge.svg
[go-badge]: https://img.shields.io/github/go-mod/go-version/ymotongpoo/pbt
[deps-badge]: https://img.shields.io/badge/dependencies-none-brightgreen
[license-badge]: https://img.shields.io/github/license/ymotongpoo/pbt
[ch01]: https://go.ymotongpoo.com/pbt/guide/01-generators
[ch02]: https://go.ymotongpoo.com/pbt/guide/02-distribution
[ch03]: https://go.ymotongpoo.com/pbt/guide/03-shrinking
[ch04]: https://go.ymotongpoo.com/pbt/guide/04-properties
[ch05]: https://go.ymotongpoo.com/pbt/guide/05-stateful
[ch06]: https://go.ymotongpoo.com/pbt/guide/06-parallel
[ch07]: https://go.ymotongpoo.com/pbt/guide/07-fsm
[ch08]: https://go.ymotongpoo.com/pbt/guide/08-targeted
[ch09]: https://go.ymotongpoo.com/pbt/guide/09-types
[ch10]: https://go.ymotongpoo.com/pbt/guide/10-formats
[ch11]: https://go.ymotongpoo.com/pbt/guide/11-reference
[ch12]: https://go.ymotongpoo.com/pbt/guide/12-agents
[ch13]: https://go.ymotongpoo.com/pbt/guide/13-ci
[flags]: https://go.ymotongpoo.com/pbt/guide/04-properties#options-and-flags
[checkfails]: https://go.ymotongpoo.com/pbt/guide/04-properties#expecting-a-failure
