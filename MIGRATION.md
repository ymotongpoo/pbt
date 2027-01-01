# Migrating from rapid

pbt and [rapid](https://github.com/flyingmutant/rapid) share the same
engine design: generators are deterministic functions of a sequence of
choices, and shrinking rewrites the sequence. Most rapid tests translate
line by line. This page lists the correspondences and the differences.

## Running properties

| rapid | pbt |
| --- | --- |
| `rapid.Check(t, func(t *rapid.T) {...})` | `pbt.Check(t, func(t *pbt.T) {...})` |
| `rapid.MakeCheck(prop)` | `pbt.MakeCheck(prop)` |
| `rapid.MakeFuzz(prop)` | not provided; see the design document. Under `go test -cover`, `pbt.CoverageGuided()` or `-pbt.coverage` steers the search with the coverage of the run instead |
| `-rapid.checks`, `-rapid.seed`, `-rapid.shrinktime` | `-pbt.checks`, `-pbt.seed`, `-pbt.shrinktime` |
| fail files, saved under `testdata/rapid/<Test>/` and replayed before the search | saved cases, saved under `testdata/pbt/<Test>/` and replayed before the search; `pbt.NoReplay()` skips them |
| `-rapid.failfile=FILE` | `-pbt.replay=FILE` or `pbt.ReplayFile(path)` replays one file that pbt saved, in any test; pbt cannot read a rapid fail file |
| `-rapid.nofailfile` | `-pbt.nosave` or `pbt.NoSave()` |
| `-rapid.steps`, the average number of `Repeat` actions | `pbt.Length(min, max)`, an option of `pbt.Commands`, bounds the number of commands instead |
| `-rapid.v`, `-rapid.debug`, `-rapid.log` | `-pbt.v` or `pbt.Verbose()` logs the rerun command before the first case, the summary and every accepted shrink step |
| `t.Skip`, `t.SkipNow` | the same, or `t.Assume(cond)` |

Options exist per call too: `pbt.Checks`, `pbt.Seed`, `pbt.Sizes`,
`pbt.ShrinkTime`, `pbt.SearchSteps`, `pbt.Setup`, `pbt.CheckCoverage`,
`pbt.NoSave`, `pbt.TestdataDir`, `pbt.ReplayFile`, `pbt.NoReplay`,
`pbt.Verbose`, `pbt.ReportLimit`, `pbt.ReportDepth`, `pbt.MaxFailures`,
`pbt.CheckHealth`, `pbt.WarnHealth`, `pbt.IgnoreHealth`, `pbt.Causality`,
`pbt.Budget`, `pbt.ReportJSON`, `pbt.Observations`, `pbt.CoverageGuided`.

Shrinking in pbt keeps the kind of failure it started from, the assertion
site or the panic site, so the counterexample reports the bug the search
found rather than a simpler, unrelated one. `t.Signature(name)` names that
identity when one assertion covers several causes.

## Running in CI

rapid and pbt differ in three ways that a CI job can depend on.

- **Environment variables.** rapid reads a default for each of its flags
  from an environment variable, such as `RAPID_CHECKS` or `RAPID_SEED`.
  `RAPID_CHECKS=10000 go test -count=1 ./...` runs more checks in every
  package that uses rapid, and the test binaries of the other packages do
  not see the setting. pbt reads a variable for ten of its flags, named in
  the same way, so the job becomes
  `PBT_CHECKS=10000 go test -count=1 ./...`. A
  variable of rapid maps to the variable of the pbt flag in the table of
  [Running properties](#running-properties) when that flag is one of the
  ten: `RAPID_CHECKS` to `PBT_CHECKS`, `RAPID_SEED` to `PBT_SEED`,
  `RAPID_SHRINKTIME` to `PBT_SHRINKTIME`, `RAPID_NOFAILFILE` to
  `PBT_NOSAVE`, and `RAPID_V`, `RAPID_DEBUG` and `RAPID_LOG` to `PBT_V`.
  `RAPID_FAILFILE`, `RAPID_STEPS` and `RAPID_DEBUGVIS` have no
  counterpart: `-pbt.replay` has no variable, `pbt.Length` is an option in
  the test code, and that table has no row for `-rapid.debugvis`. The
  [guide](https://go.ymotongpoo.com/pbt/guide/04-properties#environment-variables)
  lists all ten variables of pbt. In both libraries a flag on the command
  line wins over the variable. They differ in two ways. rapid reads the
  variables before `go test` starts to record them, so without `-count=1`
  a cached result can come back for another value. pbt reads them when a
  `Check` starts, so `go test` does not reuse a result that it stored for
  another value. With pbt, `-count=1` has its usual purpose only: keep it
  in a job that must run the tests in every run, for example to get a new
  random seed, and omit it when a cached result for the same values is
  acceptable. rapid panics when the test binary starts if a variable
  other than `RAPID_FAILFILE` is empty or does not parse. pbt ignores an
  empty variable, and a value that does not parse fails each `Check` with
  one line that names the variable.
- **`-short`.** Under `-short`, rapid divides the number of checks by five
  and the average number of `Repeat` actions by two, with integer
  division, so `-rapid.checks=4` runs no new random check; saved fail
  files still replay. pbt ignores `-short`. To keep a short
  mode, choose the count in the test, for example with `pbt.Checks(20)`
  when `testing.Short()` is true.
- **The test deadline.** rapid reads the deadline of the test, which
  `go test -timeout` sets. From the second case on, it ends the search when
  less time is left than five average cases take, and the run passes if
  at least one valid check passed. Its shrinking stops at the earlier of
  its shrink-time limit and 10 seconds before the deadline, checked
  between shrink steps. pbt does not shorten its search as the deadline
  approaches, so the number of checks does not depend on the load of the
  machine. It caps the work after the search: when it has a failing case,
  it computes a cap, the deadline minus a reserve of a tenth of the time
  that is left (at least 1 second, at most 10 seconds). Shrinking and
  the causality analysis start no execution after the cap, and pbt
  saves and reports the case it has, with a `HealthShrink` note that names
  the deadline. pbt cannot stop a case that is running: when the search,
  the replay of saved cases or a single case is still running at the
  deadline, Go's timeout ends the test and the `Check` loses its report.
  Bound the search with `-pbt.budget` or `pbt.Budget(d)`, which pbt checks
  between cases, and leave room in `-timeout` for shrinking, which
  `-pbt.shrinktime` bounds for each failure (30 seconds by default).

See [Running properties in CI](https://go.ymotongpoo.com/pbt/guide/13-ci)
for a pull request check, a nightly search and the files to keep on failure.

## Generators

| rapid | pbt |
| --- | --- |
| `*rapid.Generator[V]` | `pbt.Gen[V]` (a value, not a pointer) |
| `g.Draw(t, "label")` | `g.Draw(t, "label")`; a label inside a `Custom` generator also appears in the report |
| `g.Example(seed)` | `g.Example(seed)` |
| `g.Filter(f)` | `pbt.Filter(g, f)` |
| `g.AsAny()` | `pbt.AsAny(g)` widens a generator to `Gen[any]`; `pbt.Any()` is different: it generates values of common types |
| `rapid.Int()`, `IntRange`, `IntMin`, `IntMax` | the same names |
| `rapid.Int8Range` and the other sized variants | `pbt.IntegerRange[int8](lo, hi)`, `pbt.Integer[int8]()`; `Int32`, `Int64`, `Uint`, `Uint32`, `Uint64`, `Byte` keep their names |
| `rapid.Float64Range(lo, hi)` | `pbt.Float64Range(lo, hi)`; the full range is reachable, including the extremes |
| `rapid.Float64()` | `pbt.Float64()`, which is finite; `pbt.AnyFloat64()` adds NaN and the infinities |
| `rapid.Bool()`, `Rune()`, `String()`, `StringN`, `StringOf`, `StringOfN` | the same names |
| `rapid.StringMatching(regexp)` | `pbt.StringMatching(regexp)`; both build the string from the whole pattern, and pbt checks that the whole string matches it |
| `rapid.SliceOfBytesMatching(regexp)` | `pbt.Map(pbt.StringMatching(regexp), func(s string) []byte { return []byte(s) })` |
| `rapid.SliceOf`, `SliceOfN`, `SliceOfDistinct`, `SliceOfNDistinct` | the same names; `SliceOfDistinct` takes the key function last |
| `rapid.MapOf`, `MapOfN` | the same names |
| `rapid.MapOfValues` | `pbt.Map(pbt.SliceOfDistinct(val, key), ...)` |
| `rapid.ArrayOf` | `pbt.Make[[N]E]()` or a `Custom` loop |
| `rapid.Permutation(xs)` | `pbt.Permutation(xs)` |
| `rapid.SampledFrom(xs)`, `rapid.Just(v)` | the same names |
| `rapid.OneOf(gs...)` | `pbt.OneOf(gs...)`; `pbt.Frequency` adds weights |
| `rapid.Custom(func(t) V)` | `pbt.Custom("name", func(t) V)`; the name appears in reports |
| `rapid.Map(g, f)` | `pbt.Map(g, f)`; `pbt.Bind(g, f)` when f returns a generator |
| `rapid.Deferred(func() *Generator)` | `pbt.Lazy(func() pbt.Gen[V])`; `pbt.Recursive` and `pbt.Bounded` bound recursive types |
| `rapid.Ptr(elem, allowNil)` | `pbt.Ptr(elem, allowNil)` |
| `rapid.Make[V]()`, `rapid.MakeCustom[V](cfg)` | `pbt.Make[V](opts...)` with `pbt` struct tags, `pbt.WithType`, `pbt.WithField`; `cmd/pbtgen` writes the same as source |

pbt adds what rapid leaves to the engine: `Sized` and `Resize` expose the
size parameter, `Frequency` weights alternatives, `ShrinkTo`,
`IntRangeToward`, `LetShrink` and `NoShrink` steer shrinking, and
`SampleShrink` shows a shrink path. `Collect`, `Classify`, `Aggregate`,
`Measure` and `Cover` report and check the distribution, `Conjunction`,
`Deadline` and `OnFail` compose properties, and `Func` generates functions.
`Time`, `TimeRange`, `Duration`, `Zone`, `IPv4`, `IPv6`, `AddrIn` and
`HardwareAddr` generate standard library types, `RuneIn` draws from
Unicode tables, and the package `go.ymotongpoo.com/pbt/format` generates
strings in standard formats, such as `format.RFC3339()` and
`format.Email()`. Health checks warn about wasted or oversized input and
about saved cases that no longer test their input, and `MaxFailures`
reports several distinct failures from one run.

## Stateful tests

| rapid | pbt |
| --- | --- |
| `t.Repeat(map[string]func(*rapid.T))` with `""` as the invariant | `pbt.Commands(init, gen)` draws a `Program`; `prog.RunSequential(t)` runs it |
| `rapid.StateMachineActions(sm)` | a `pbt.CommandGen`, the generator of `pbt.Command` values for the current model state |
| actions that `t.SkipNow()` when not applicable | the `Pre` function of `pbt.Command` |
| checks inside the action | `Post`, which receives the real result and an `Env` |
| the Go struct that holds both model and system | the same: variables of the test that the commands close over, with an `init` function that resets the model |
| results the model needs before execution | `pbt.Var`, resolved with `pbt.Resolve` |
| no equivalent | `pbt.ParallelCommands` and `RunParallel` (an interleaving check, as in PropEr), package `fsm` for named states |
| no equivalent | `pbt.Causality(n)` rewinds a failing program to prefixes of its commands and reports the command after which the failure became likely |

In rapid the actions run as they are generated; in pbt the whole sequence
is generated first against the model, then executed. That is what lets
shrinking remove a command and regenerate the following commands from the
new model state, checking their preconditions during generation, and
what makes parallel execution possible. It is also why the model may only
change in `init` and in the `Next` of a command: pbt replays a sequence by
calling them again. A false `Pre` retries a command during generation; if
no allowed command is found within the retry limit, the sequence ends or
the case is discarded when its minimum length has not been reached. During
`RunSequential`, a false `Pre` fails the case rather than skipping an action.

## Searching

`pbt.CheckExists` looks for a case on which the property holds, and
`t.Maximize` or `t.Minimize` turn a run into a targeted search; rapid has
no equivalent.
