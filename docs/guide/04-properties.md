# Properties and runs
<!-- summary: Options, flags and environment variables, discards, setup and cleanup, property combinators, several failures with MaxFailures and Signature, expected failures with CheckFails, seeds and stale replay, search time budgets, JSON run reports, and OpenPBTStats observations and how to view them in Tyche. -->

This chapter covers the shape of a run: how many cases, which sizes, how discards are handled, what runs before and after a case, how properties combine, and how a failure is reproduced.

## Options and flags

Most settings have a flag for the whole `go test` run and an option for one `Check` call. Ten of them also have an [environment variable](#environment-variables), which sets every package of a module. Options win over flags, and flags win over variables. The health checks are the exception: their flags and their options add up.

| Flag | Option | Default | Meaning |
| --- | --- | --- | --- |
| `-pbt.checks` | `Checks(n)` | 100 | passing cases required |
| `-pbt.seed` | `Seed(s)` | random | seed of the run, printed in every report |
| `-pbt.startsize`, `-pbt.maxsize` | `Sizes(start, max)` | 1, 42 | size of the first case and the size the cases grow to |
| `-pbt.budget` | `Budget(d)` | 0 (unlimited) | elapsed time allowed for search, excluding replay and shrinking |
| `-pbt.shrinktime` | `ShrinkTime(d)` | 30s | time budget for shrinking one failure; the deadline of `go test -timeout` can end a shrink earlier |
| `-pbt.failures` | `MaxFailures(n)` | 1 | distinct failures to collect, shrink and report |
| `-pbt.causality` | `Causality(n)` | 0 (off) | continuations per prefix to locate a possible cause in a sequential program (chapter 5) |
| `-pbt.coverage` | `CoverageGuided()` | false | use live block coverage to guide search (chapter 8) |
| `-pbt.json` | `ReportJSON(path)` | empty (off) | append one JSON report per run |
| `-pbt.observe` | `Observations(dir)` | empty (off) | append OpenPBTStats records, one file per test |
| `-pbt.searchsteps` | `SearchSteps(n)` | 1000 | cases of a targeted search |
| `-pbt.nosave` | `NoSave()` | false | do not save failing cases |
| `-pbt.replay` | `ReplayFile(path)` | none | a saved case to replay before searching |
| `-pbt.v` | `Verbose()` | false | log the rerun command before the first case, the summary of a passing run and every accepted shrink step |
| | `TestdataDir(dir)` | `testdata/pbt` | where failing cases are saved |
| | `NoReplay()` | false | skip the saved cases |
| | `Setup(f)` | none | run `f` before every case |
| | `CheckCoverage()` | false | fail on an unmet or undecided `Cover` requirement |
| `-pbt.warnhealth` | `WarnHealth(checks...)` | none | enable optional health warnings, currently `HealthDuplicate` |
| `-pbt.checkhealth` | `CheckHealth(checks...)` | none | health checks that fail a passing run (chapter 2) |
| `-pbt.ignorehealth` | `IgnoreHealth(checks...)` | none | health checks to hide |
| | `ReportLimit(chars)`, `ReportDepth(levels)` | 2000, 3 | size of a reported value and depth of nested draws |

<!-- snippet: properties_test.go#options -->

`MakeCheck` wraps a property as a `func(*testing.T)`, which is convenient for a table of properties or for a subtest.

`go test` passes a `-pbt.*` flag to every test binary that it starts. A test binary that does not link pbt, directly or through a dependency, rejects the flag with `flag provided but not defined`. `go test ./... -pbt.checks=1000` therefore fails when one test binary of the module does not link pbt, even when the packages that use pbt pass. To set a whole module, use an environment variable: `PBT_CHECKS=1000 go test ./...` gives every test binary the setting that `-pbt.checks=1000` gives one package, and a test binary without pbt does not read the variable. With a flag, run the package in the current directory, or name the packages whose test binaries link pbt. Put the packages before the first `-pbt.*` flag, because `go test` treats a path after such a flag as an argument of the test binary. [Chapter 12](12-agents.md#review-a-change-that-still-passes) lists these packages with `go list` and runs them one by one, because it writes one report per package with `-pbt.json`, which has no variable.

### Environment variables

pbt reads ten environment variables. The name of a variable is the name of its flag in upper case: `-pbt.<name>` corresponds to `PBT_<NAME>`.

| Variable | Flag | Value |
| --- | --- | --- |
| `PBT_CHECKS` | `-pbt.checks` | integer |
| `PBT_SEED` | `-pbt.seed` | unsigned integer; `0` picks a random seed, as the flag does |
| `PBT_BUDGET` | `-pbt.budget` | duration |
| `PBT_STARTSIZE` | `-pbt.startsize` | integer |
| `PBT_MAXSIZE` | `-pbt.maxsize` | integer |
| `PBT_SEARCHSTEPS` | `-pbt.searchsteps` | integer |
| `PBT_SHRINKTIME` | `-pbt.shrinktime` | duration |
| `PBT_FAILURES` | `-pbt.failures` | integer |
| `PBT_NOSAVE` | `-pbt.nosave` | boolean |
| `PBT_V` | `-pbt.v` | boolean |

```text
PBT_CHECKS=1000 go test ./...                # one number of checks for every package
PBT_SEED=0x1c3 PBT_NOSAVE=true go test ./... # one seed for a whole module
```

A variable has the syntax of its flag, so `PBT_SEED=0x1c3`, `PBT_BUDGET=1m30s` and `PBT_NOSAVE=true` are valid. A variable that is unset or empty has no effect. pbt ignores every other variable whose name starts with `PBT_`. The other flags have no variable: `-pbt.replay`, `-pbt.json`, `-pbt.observe`, `-pbt.coverage`, `-pbt.causality` and the three health flags.

A setting takes the first value that exists in this order: the option in the test code, the flag on the command line, the variable, the default. A flag on the command line wins over the variable also when it has the default value: With `PBT_CHECKS=1000 go test -pbt.checks=100`, the setting is 100. `go test -args -help` prints the flags of the test binary with their built-in defaults. This help text does not show the variables.

A value that pbt cannot parse fails every `Check`, `CheckFails` and `CheckExists` with the name and the value of the variable. This also happens when a flag or an option overrides the setting, so that a job with a broken variable does not pass in silence.

```text
[pbt] PBT_CHECKS="ten": invalid integer
```

A value that pbt can parse and that breaks a rule of its setting, such as `PBT_CHECKS=0`, fails as the same value of the flag does. The message names the option, as in `[pbt] Checks(0): need at least one check`. A flag or an option that overrides the setting replaces the value, and this error does not occur: pbt checks the rules on the settings that remain after the flags and the options apply.

pbt reads the variables when a `Check` starts, and not when the test binary starts. `go test` stores a result in its cache together with the values of the environment variables that the tests read. It therefore does not reuse a result of `PBT_CHECKS=5` for a run with `PBT_CHECKS=6`, and it can reuse that result when the variable is `5` again. A job that needs a new random seed in every run still passes `-count=1`.

## Time budgets

`Budget(d)` or `-pbt.budget=d` limits the elapsed search time. The default, zero, leaves search unlimited by time. The clock starts after saved-case replay. pbt checks it before each new case, including discarded cases, targeted search steps and extended `CheckCoverage` runs.

The case limit still applies, so `Budget` does not promise a minimum runtime. Raise `Checks` to run for roughly the requested duration. For a property that calls `Maximize` or `Minimize`, raise `SearchSteps` instead.

```sh
go test -count=1 -run '^TestQueue$' -pbt.checks=1000000 -pbt.budget=30s
```

A running case finishes before the budget takes effect. Use `go test -timeout` for a property that can hang. Replay and shrinking fall outside this budget; `ShrinkTime` separately bounds shrinking each failure or witness.

The search never ends early because of the deadline that `go test -timeout` sets: the number of checks would then depend on the load of the machine. Only the work after the search gives way. Shrinking and the analysis of `Causality` stop at a cap shortly before the deadline, so that pbt can save and report the case it has found; [chapter 3](03-shrinking.md#what-shrinking-will-not-do) gives the rule. To bound the search itself, use `Budget`.

A `Check` can pass with fewer than `Checks` cases when time runs out. Collected failures still fail, shrink and appear in the report. Enabled health checks and `CheckCoverage` can also fail the run; an undecided coverage requirement remains a failure. `CheckExists` fails if it finds no witness.

A passing run that exhausts its budget always prints a summary, even without `Verbose`. `TestSearchBudget` uses `testing/synctest` to run three one-second cases without a real wait:

```text
[pbt] OK, passed 3 checks in the 3s budget (seed 0x1)
```

## Discarding cases

`t.Assume(cond)` discards the current case when the condition is false, as PropEr's `?IMPLIES` does. A discarded case counts neither as a pass nor as a failure, and `Check` draws another. `Skip`, `Skipf` and `SkipNow` do the same. A failure already recorded in the case takes precedence over a later discard.

<!-- snippet: properties_test.go#assume -->

Discards are a budget. When they exceed ten times the number of checks, the run fails with the reason of the last discard, because a property that discards most of its cases is testing less than it claims. Prefer a generator that produces valid input, `IntMin(1)` over `Assume(b > 0)`, whenever one exists.

## Setup and cleanup

The `Setup` option runs a function before every case. It may return a teardown function, which runs after the case. `t.Cleanup` registers a function from inside the property for the same purpose, and the cleanups run in reverse order after the case, failed or not.

Every cleanup runs even if another cleanup panics or discards. A cleanup failure fails the case even if the property discarded it; a cleanup discard cannot erase a failure or panic from the property. If both the property and a cleanup panic, the report keeps the property's panic.

<!-- snippet: properties_test.go#setup -->

## Combining properties

`Conjunction` runs several named properties on the same case and names the ones that fail. A later sub-property that discards the case does not erase an earlier sub-property's failure. `Deadline` fails a case that takes longer than a duration.

<!-- snippet: properties_test.go#combinators -->

A failure of a conjunction names its members:

```text
[pbt] error: non-empty: empty
[pbt] error: conjunction: [non-empty] failed
```

Go cannot interrupt a running function, so `Deadline` checks the elapsed time after the property returns. A property that never returns is caught by `go test -timeout`. `Timeout` is the former name of `Deadline` and still works.

## Explaining a failure

`t.OnFail(f)` registers a function that runs only for the case that is reported, after shrinking. Anything it logs appears in the report, which makes it the place to print the state of the system under test or the intermediate values of a computation, as PropEr's `?WHENFAIL` does.

<!-- snippet: properties_test.go#onfail -->

## Panics

A panic inside a property fails the case. The report shows the panic value and the frames of your code, and the shrinker looks for the smallest case that panics at the same place. Two helpers cover the properties that are about panics themselves.

<!-- snippet: properties_test.go#panics -->

`Recover` runs a function and returns what it panicked with, or nil, so a property can assert that invalid input panics. `NoPanic` takes a function and generates its arguments with `Make`, which chapter 9 describes; the `WithType` and `WithField` options narrow the arguments.

## Several failures in one run

A run normally stops at the first failure, shrinks it and reports it. A function with two bugs then shows them one at a time: you fix the first and run again to meet the second. `MaxFailures(n)` or `-pbt.failures=n` keeps the run going after a failure. It collects up to `n` failures that fail in different ways, shrinks each one, saves each one and reports each one.

<!-- snippet: failures_test.go#failures -->

```text
[pbt] failure 1 of 2: property failed after 6 passed checks and 9 shrink steps (size 4)
[pbt] s (StringOf(SampledFrom(10 values))) = "0"
[pbt] error: parsePort("0") accepted 0
[pbt] reproduce: go test -run '^TestPort$' -pbt.seed=0x1 -pbt.failures=2
[pbt] failure 2 of 2: property failed after 6 passed checks and 108 shrink steps (size 8)
[pbt] s (StringOf(SampledFrom(10 values))) = "7000"
[pbt] error: parsePort("7000") rejected a valid port
[pbt] reproduce: go test -run '^TestPort$' -pbt.seed=0x1 -pbt.failures=2
```

By default, two failures are different when they fail at different lines, or panic with different types or at different places. That is the same identity that keeps a shrink on one bug (chapter 3). A failure that the shrinker meets on the way, failing in a new way, becomes one of the `n` as well. Each failure gets the full `ShrinkTime` budget, and all of them share the one cap before the test deadline: a failure whose shrink starts after the cap is saved and reported as found. The second minimum, 7000, is a local one. The true boundary is 6554, but the path to it needs a larger digit in a later place, and the shrinker does not try that. Saved failures replay together, and a run that replays a failing saved case does not search for more. `CheckExists` ignores the option.

When several causes share one assertion, call `t.Signature` with a stable name for each cause. `MaxFailures` then collects the names separately, even though every failure reaches the same line. The [named port example in chapter 3](03-shrinking.md#the-failure-stays-the-same) separates an invalid port that the parser accepts from a valid port that it rejects.

## Expecting a failure

`CheckFails` checks that a property can find a bug. Run the property against code that is wrong on purpose, such as the parser of the previous section. `CheckFails` shrinks each counterexample and returns it. It does not report the counterexample as an error of the test. [Chapter 12](12-agents.md#check-that-the-property-can-fail) uses it to test each oracle with a planted bug.

<!-- snippet: check_fails_test.go#check-fails -->

`CheckFails` returns a `[]Failure` with one entry per counterexample, in the order of discovery. `go test -v` shows the `Report` that the listing logs:

```text
[pbt] property failed after 3 passed checks and 9 shrink steps (size 4)
[pbt] s (StringOf(SampledFrom(10 values))) = "0"
[pbt] error: parsePort("0") accepted 0
[pbt] reproduce: go test -run '^TestPortPropertyCatchesBug$'
```

| Field of `Failure` | Contents |
| --- | --- |
| `Report` | the console report of the case, with the command that runs the test again |
| `Messages` | the errors that the case recorded, including those from `OnFail` |
| `Signature`, `HasSignature` | the name that `t.Signature` set, and whether the case set one |
| `Kind` | the cause of the first failure in the final case |

Any failing case meets the expectation, including a panic that has nothing to do with the planted bug. Check `Kind` first, and then the signature or the messages.

| `Kind` | Cause |
| --- | --- |
| `FailureAssertion` | the case called a failing method of `T`, such as `Errorf` or `Fatalf` |
| `FailurePanic` | the property panicked outside the `Run` of a command; this covers `Pre`, `Post`, `Next` and the panics that `NoPanic` catches |
| `FailurePrecondition` | the `Pre` of a command returned false when the program ran |
| `FailurePostcondition` | the `Post` of a command returned an error |
| `FailureCommandPanic` | the `Run` of a command panicked, in a sequential or a parallel program |
| `FailureNoInterleaving` | no interleaving of the branches of a parallel program explains the results |
| `FailureDeadline` | the property took longer than its `Deadline` |

A property panic has no entry in `Messages`. Its text is in `Report`.

`MaxFailures(n)` makes `CheckFails` return up to `n` failures. The next test uses the [named port property of chapter 3](03-shrinking.md#the-failure-stays-the-same) and requires both causes:

<!-- snippet: check_fails_test.go#check-fails-causes -->

The limit is an upper bound. A property with one cause returns one failure and no error, so the test requires the exact count. The test sorts the names, because the order of discovery is not part of its contract. `t.Signature("")` sets a valid name, and `HasSignature` separates it from a case that set no name.

### When no case fails

If the run ends without a counterexample, `CheckFails` calls `tb.Errorf` and returns nil. `Errorf` fails the test but does not stop it. Check the length before you index the result, as both listings do with `Fatalf`.

A run that passes all its checks, or passes until its `Budget` ends, reports that it expected a failing case:

```text
[pbt] expected a failing case, but 100 checks passed
[pbt] expected a failing case, but the 3s budget ended after 3 passed checks
```

A run that gives up, misses a coverage requirement or fails a health check reports only its own diagnostic:

```text
[pbt] gave up after 101 discarded test cases (0 passed); last reason: assumption failed; sources: Assume at check_fails_test.go:146 (101 discards)
[pbt] insufficient coverage:
[pbt]   large: 0.0% of 100 cases, required 50.0%
[pbt] health: HealthFilter: 629 of 729 cases were discarded; most by Assume at health_test.go:18 (629) (IgnoreHealth(HealthFilter) hides it)
```

None of these runs found a counterexample, so `CheckFails` rejects them. To assert on such a diagnostic itself, pass a recorder that implements `pbt.TB` to `Check`. [Chapter 12](12-agents.md#investigate-a-failure) lists such a recorder.

A non-empty result does not mean that the test passes. An error of the run still reaches `tb`. For example, pbt cannot write the JSON report, or the search finds one failure and then gives up before it finds a second.

### Search settings and files

The search uses `Seed(1)` and the defaults of the table in [Options and flags](#options-and-flags) unless the test passes an option. `CheckFails` ignores the flags `-pbt.seed`, `-pbt.checks`, `-pbt.startsize`, `-pbt.maxsize`, `-pbt.searchsteps`, `-pbt.budget`, `-pbt.failures` and `-pbt.coverage`. It also ignores the environment variables of the first seven, such as `PBT_SEED` and `PBT_CHECKS`. These flags and variables for the whole `go test` run therefore do not change the cases that the search runs. The shrink time is not one of them: a shorter `-pbt.shrinktime` or `PBT_SHRINKTIME` can change the counterexample that `CheckFails` returns. The options `Seed`, `Checks`, `Sizes`, `SearchSteps`, `Budget`, `MaxFailures` and `CoverageGuided` still apply. The other settings follow their options, flags and variables as in `Check`: shrink time, causality, health checks, verbosity, JSON reports and observations. A value that pbt cannot parse in any of the ten variables fails a `CheckFails` call too.

`CheckFails` never saves a counterexample and never reads one, so a planted bug leaves no file under `testdata/pbt`. `TestdataDir`, `NoSave`, `NoReplay`, `ReplayFile`, `-pbt.nosave`, `PBT_NOSAVE` and `-pbt.replay` have no effect. The search still replays a failing case in memory to check that it recurs and to shrink it. The `reproduce:` line of a report runs the test without `-pbt.*` flags.

With `Verbose` or `-pbt.v`, a call that returns at least one failure logs one summary. These are the summaries of the two listings:

```text
[pbt] failed as expected after 3 passed checks (seed 0x1)
[pbt] failed as expected with 2 failures after 6 passed checks (seed 0x1)
```

## Seeds, saved cases and replay

When a search finds a failure, the `reproduce:` line gives a command that runs the test again with the same seed. The command also carries `-pbt.checks`, `-pbt.startsize`, `-pbt.maxsize` and `-pbt.searchsteps` when a flag or an environment variable set them to a value other than the default and the test used that value, because they decide which cases the search reaches. When the variable of one of the four is set, the command carries the flag for the default value too, as in `-pbt.checks=100`, again only when the test used that value. The flag wins over the variable on the rerun. Options in the test code apply again by themselves. Run the command in a shell without the `PBT_*` variables. The seed and these four flags give the same search with the variables too, but `PBT_BUDGET` and `PBT_FAILURES` would still apply. A coverage-guided search depends on the coverage of the whole process, so replay its saved case instead.

With `-pbt.v` or `Verbose()`, each call to `Check`, `CheckFails` or `CheckExists` logs the command to repeat the search on a `[pbt] start: reproduce with` line before the first case, even if that case is a replay. To replay a file you specified with `-pbt.replay=FILE`, add that flag to the command. For `CheckFails` the command has no `-pbt.*` flags. Use `go test -v` or `go test -json` to see the line even if the test times out. Otherwise Go buffers the log and loses it on a timeout panic.

Run the command with the same version of both the property code and pbt. Updating pbt can change the generated cases for a seed. In v0.3.2 the integer generation fix changes some seeded runs. In v0.4.0, `Make` generates different values for some recursive types, and the shrinker can reach other, smaller cases. A saved case replays its choices through the generators of the installed version. After an upgrade, a saved case of a property that uses `Make` on a recursive type can produce a different value.

The failing case is also saved under `testdata/pbt/<TestName>/<hash>` as a text file with the size, the drawn values as comments, and the choices. Every later `Check` of the same test replays the saved cases before generating new ones and fails if one still fails, so the regression case follows the code into version control. Keep the file as a regression case after fixing the bug. Removing it drops that replay; do not delete it just to make a run pass. Three options adjust this behavior: `NoSave` keeps a run from writing, `NoReplay` skips the saved cases, and `ReplayFile` or `-pbt.replay=FILE` replays one saved file in any test, which is how you hand a case from one test to another or reproduce a failure from a CI log. `go test` runs each test binary in its package directory, so a relative replay path, such as the `testdata/pbt/...` path in a report, starts from that directory.

`HealthStale` warns by default when saved draw comments differ from the current replay's draws. A changed generator can turn the same choices into another input. Compare the warning's saved and current text, then test the original value explicitly if it still matters. A passing stale replay does not establish that the original regression is fixed.

The comparison uses rendered text, not deep equality. Truncation can hide changes, and pbt skips draws with unstable representations such as pointers or custom formatters. Replay does not rewrite the saved comments.

`HealthStale` also warns when `Assume`, `Skip` or a generator discards the replay of a saved case. pbt does not count a discarded replay as a test, and the run still passes. In most cases the replay stops before the assertions. An earlier version of the next property failed, and pbt saved the case `n = 500`. A later change added the `Assume`.

<!-- snippet: replay_test.go#discarded-replay -->

```text
[pbt] health: HealthStale: saved case "testdata/pbt/TestHalf/94d22fc0bd876b0965b361daad874c75" is stale: the replay was discarded by Assume at replay_test.go:21 (assumption failed), so it does not count as a test (CheckHealth(HealthStale) makes this fail; IgnoreHealth(HealthStale) hides it)
```

The warning names the file and what discarded the case: the line of the `Assume` or the `Skip`, or the reason that a generator gives, such as a `Filter` that gave up. Delete the file if the property no longer applies to that input. If the input still matters, test it in an ordinary test, because the replay stays discarded.

`CheckHealth(HealthStale)` or `-pbt.checkhealth=stale` makes both warnings fail a passing run. `IgnoreHealth(HealthStale)` hides them.

## Machine-readable output

`ReportJSON(path)` or `-pbt.json=path` appends one JSON line after each `Check`, `CheckFails` or `CheckExists`. The default empty path disables output. Create the parent directory first. The schema name is `go.ymotongpoo.com/pbt/report/v1`; readers should ignore unknown fields.

| Fields | Contents |
| --- | --- |
| `test`, `seed`, `kind`, `status`, `errors` | test name, hexadecimal seed, `check` or `exists`, outcome and error messages |
| `expect` | `failure` in every report of `CheckFails`; absent in the reports of `Check` and `CheckExists` |
| `checks_passed`, `rejected`, `discards` | search counts, excluding replay and shrinking; `rejected` counts failing candidates |
| `budget_exhausted`, `durations_seconds` | whether time ended the search, plus total, search and shrink durations |
| `failures`, `witness` | case objects with `identity`, `headline`, `draws`, `saved_path`, `reproduce`, `messages`, `logs`, `panic` and `stateful` |
| `saved_cases` | replay records with `path`, `source`, `status`, `identity`, `stale` and `error` |
| `health`, `statistics`, `objectives` | diagnostics, labels, coverage requirements, measurements and best utilities |

`status` is `passed`, `failed`, `gave_up`, `no_witness` or `error`. Draw values are rendered strings and follow `ReportLimit` and `ReportDepth`. Non-finite numbers use the strings `NaN`, `+Inf` and `-Inf`. Strings are not HTML-escaped, so `<nil>` and `&T{...}` appear as the text report prints them.

Every report of a [`CheckFails`](#expecting-a-failure) call has `"expect": "failure"`, whatever its `status`, and its `kind` stays `check`. Reports of `Check` and `CheckExists` have no such key, and neither do the reports of pbt v0.8.5 and earlier. `status` still records the outcome of the property run. It is `failed` when the property caught the planted bug and `passed` when no case failed. Read the two arrays of a marked report instead. The expectation was met when `failures` is not empty. pbt failed the enclosing test when `errors` is not empty. Both can be true in one report, for example when the search finds one failure and then gives up before it finds a second. A program that looks for regressions excludes the marked reports first, as [the comparison in chapter 12](12-agents.md#review-a-change-that-still-passes) does.

Each draw has `label`, `generator`, `value`, `depth`, `go` and `go_reason`. `value` is the rendered text of the value at the end of the case and follows `ReportLimit` and `ReportDepth`. `go` is a Go expression of the value as `Draw` returned it, before the property could change a slice or map in place, and it is never cut. A top-level scalar carries a conversion when an untyped constant would declare another type, as in `int8(-3)`; `int`, `bool`, `string` and `float64` values stay bare. `go` covers `bool`, `string`, the integer and float types, and unnamed slices, arrays and maps of them, such as `[]int`, `[3]uint8` and `map[string][]float64`. Go cannot tell `rune` from `int32` or `byte` from `uint8`, so those appear as `int32(48)` and `[]uint8{104, 105}`.

`go` is null when pbt cannot write the value, and `go_reason` says why. It is empty when `go` is set.

| `go_reason` | Cause |
| --- | --- |
| `nested_draw` | a labeled draw inside a generator (`depth` above 0) |
| `unfinished_draw` | the case failed or was discarded inside the generator |
| `unsupported_type` | a named type such as `type Celsius int8`, a struct, a pointer, an interface or a complex number, also as an element |
| `non_finite_float` | `NaN`, `+Inf` or `-Inf`, which would need package `math` |
| `negative_zero` | `-0.0`, which has no literal |
| `too_long` | an expression longer than 65,536 bytes |

pbt writes `go` only in runs that write a JSON report, and the saved files under `testdata/pbt` keep their format. The field describes the invocation that wrote the report. A later replay reports the value that the current generators make from the saved choices, which can differ from the original even when `stale` is `false`. Pass `-pbt.json` when a case first fails to keep its original input.

`witness` appears only when `CheckExists` succeeds. Each case's `messages` and `logs` hold the report's error and log lines in order, including output from `OnFail`. The callbacks run once per reported case, before pbt builds its JSON. The `panic` field is null or holds the rendered `value` and stack `frames` from the text report.

`stateful` is null or describes the first stateful failure. Its `mode` is `sequential` or `parallel`. Its `failure` is `precondition`, `postcondition`, `panic` or `no_interleaving`. It gives the `branch` and `step` (numbered from 1, or 0 when inapplicable), the `command` in call form, the `error`, and the logged `model_state` or null. The `history` holds sequential calls or the parallel prefix. The `branches` hold one history per branch that ran. Each history entry has `step`, `var`, `call`, `result` and `panic`. A panic leaves `result` empty and puts the rendered value in `panic`. Otherwise `panic` is null. In `stateful`, `ReportLimit` applies to results, panic values, errors and model states.

`saved_cases` lists an explicit replay first (`source: "replay"`), then files in the testdata directory in filename order (`source: "testdata"`). A path appears once, even when an explicit replay also occurs in that directory. `NoReplay` omits the directory. `CheckExists` emits an empty array. A case's `status` is `fails`, `passes`, `discarded` (by the property or generator), `invalid` (could not read or decode the file) or `not_replayed` (listed after reaching the failure limit). Only `fails` supplies a failure `identity`, and only `invalid` supplies an `error`. The strings are empty for other statuses. `stale` means the replay differs from the saved draw comments, even if `HealthStale` is disabled. It holds the result of that comparison alone, so a `discarded` case can have `stale: false`. For each passing automatic replay, `Verbose` or `-pbt.v` logs `[pbt] saved counterexample <path> passes; go test replays it until the file is deleted`.

<!-- snippet: run_output_test.go#machine-output -->

`TestMachineReadableOutput` checks both files. This is its JSON report with durations, statistics and empty collections omitted; all shown fields retain their captured values:

```json
{"schema":"go.ymotongpoo.com/pbt/report/v1","test":"TestRecordedRun","seed":"0x1","kind":"check","status":"passed","checks_passed":3,"rejected":0,"discards":0,"budget_exhausted":false}
```

`Observations(dir)` or `-pbt.observe=dir` appends OpenPBTStats records that Tyche reads. The default empty directory disables observations. pbt creates the directory and writes one file per sanitized test name, such as `observations/TestRecordedRun.jsonl`. Subtest names create subdirectories. Sanitized names can collide; `property` and `run_start` distinguish records in a shared file.

Each `test_case` record includes the input, outcome, generation phase, features and timings. Timings separate input generation from test execution. Replay and shrink attempts also produce records. A `minimal` record with `metadata.final=true` is a snapshot, not another execution. An `info` record ends the run. The `coverage` field is currently null, even with `CoverageGuided`.

The features of a record hold the statistics of its case, in the form that Tyche draws:

| Call | Feature | Value |
| --- | --- | --- |
| `Classify(cond, label)` | `label:<label>` | `"true"` if `cond` held in a call with the label, `"false"` if it held in none; absent if the case did not classify the label |
| `Collect(v)` | `collect`, then `collect#2`, `collect#3`, … | the `%v` text of each value, in call order |
| `Aggregate(values...)` | `aggregate:<value>` | the number of times that the case recorded the value |
| `Measure(name, x)` | `measure:<name>` | the last sample of the case |
| `Cover(cond, pct, label)` | `cover:<label>` | `1` if the case hit the label, `0` otherwise |
| `Maximize`, `Minimize` | `target:<name>` | the utility; `Minimize` writes its negation |

Non-finite numbers are the strings `NaN`, `+Inf` and `-Inf`, as in the JSON report. Tyche draws a feature with string values as the share of each value. When a property has two or more such features, Tyche draws one mosaic chart that crosses two of them instead, and the chart leaves out the cases that lack a feature. `Classify` therefore writes `"true"` or `"false"` in every case that classifies the label, so both charts show the share of the cases with the label. `Collect` gives a chart with the share of each value, like the statistics that PropEr prints for `collect`. The console statistics and the JSON report still count the `Collect` calls and the `Classify` calls that held together, by text.

With seed 1, the three cases of the listing above all draw `n = 0`, and each record carries these features. A case with an odd `n` carries `"false"` instead:

```json
{"label:even":"true"}
```

```sh
go test -count=1 -pbt.json=runs.jsonl -pbt.observe=observations
```

The relative paths of this command start from the package directory too. A run of several packages therefore writes a `runs.jsonl` and an `observations` directory in the directory of each package that runs a property. A JSON report names the test but not its package. To keep the reports of several packages apart, give each package its own file under an absolute path, as [the loop in chapter 12](12-agents.md#review-a-change-that-still-passes) does.

A log shipper can tail these files and forward records or derived counts to a log or metrics backend. pbt writes files locally and does not send them over the network. Observations use buffering and flush at the end of a run; abrupt termination can lose buffered records. A write error fails the test, because the requested output was not delivered.

## Viewing observations in Tyche

[Tyche](https://github.com/tyche-pbt/tyche-extension) is a VS Code extension that draws these records: the outcomes of the cases, duplicate inputs, charts of the features and the timings. It finds the files through its setting `tyche.observationGlobs`. The defaults cover only the directories of Hypothesis and QuickCheck, `**/.hypothesis/observed/*.jsonl` and `**/.quickcheck/observations/*.jsonl`. Add a glob for the directory that you pass to `-pbt.observe` to the workspace's `.vscode/settings.json`. The setting replaces the defaults, and the `**` after the directory also matches the subdirectories of subtests:

```json
{
  "tyche.observationGlobs": ["**/observations/**/*.jsonl"]
}
```

Tyche starts by itself only for languages such as Python and Haskell, not for Go. After a run, open the command palette and run **Tyche: Refresh Live View**. The command starts Tyche and loads every file that matches the globs. Tyche then watches the files and redraws the view from the files that a later run changes. Run the command again when a run creates a new file.

pbt appends to the files across runs. Tyche shows only the latest run of each property, the records with the greatest `run_start`, so the older runs in the files do not change the view.
