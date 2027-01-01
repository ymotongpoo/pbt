# Changelog

The notable changes of pbt are recorded here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/). The project uses
[Semantic Versioning](https://semver.org/) with a major version of 0, so a
minor version may change the API.

## 0.9.0 - 2027-01-01

### Added

- `CheckFails` runs a property that must fail, for example against a
  planted bug, and returns the shrunk counterexamples as `Failure` values
  with the report, the messages, the signature and a `FailureKind`. It
  fails the test when no case fails, and a coverage shortfall, a give-up
  or a failed health check does not count as a failure. The search uses
  `Seed(1)`, ignores the search flags such as `-pbt.seed` and
  `-pbt.checks`, and never reads or writes `testdata/pbt`. Its JSON
  reports carry the new field `"expect": "failure"`, and a verbose run
  logs `failed as expected`. Chapter 4 of the guide documents the
  function and the field, and chapter 12 uses it to test oracles and
  leaves the marked reports out of its comparison of two runs (#25, #34,
  #35).
- Chapter 12 of the guide lists eight laws to consider when choosing
  properties at system boundaries. The examples show how to check cleanup
  after a failed open, compare a fake with a real file system, and count
  fetches even when a batch lookup returns the right values (#28).
- Chapter 12 of the guide shows how to test a contract that allows
  several outcomes. The example accepts either order of two notifications
  and catches a duplicate delivery (#29).
- Chapter 5 of the guide shows how to fill a ticket queue with fixed
  commands and generate the operations that follow. It explains how
  `Length` affects coverage and why the fixed commands remain after
  shrinking (#30).
- pbt reads ten environment variables, so that one setting covers
  `go test ./...` in a module where some test binaries do not link pbt
  and reject a `-pbt.*` flag: `PBT_CHECKS`, `PBT_SEED`, `PBT_BUDGET`,
  `PBT_STARTSIZE`, `PBT_MAXSIZE`, `PBT_SEARCHSTEPS`, `PBT_SHRINKTIME`,
  `PBT_FAILURES`, `PBT_NOSAVE` and `PBT_V`. Each has the name and the
  syntax of its flag, `PBT_<NAME>` for `-pbt.<name>`, and an unset or
  empty variable has no effect. An option wins over a flag, and a flag on
  the command line wins over the variable, also when the flag has its
  default value. A value that pbt cannot parse fails every `Check`,
  `CheckFails` and `CheckExists` with a line such as
  `[pbt] PBT_CHECKS="ten": invalid integer`, also when a flag or an option
  overrides the setting. A value that breaks a rule of its setting, such
  as `PBT_CHECKS=0`, fails as the same value of the flag does.
  `CheckFails` ignores the variables of the search flags that it ignores.
  pbt reads the variables when a `Check` starts, so `go test` caches a
  result together with their values. The `reproduce:` line carries
  `-pbt.checks`, `-pbt.startsize`, `-pbt.maxsize` and `-pbt.searchsteps`
  for a value that a variable gave and the test used, and for such a
  value that is the default when the variable is set, so that the command
  gives the same search in a shell that still has the variable. The other
  flags have no variable (#19).
- Chapter 13 of the guide shows how to run properties on pull requests
  and on a schedule, save reports and replay failures locally. It includes
  a Bash script and a GitHub Actions workflow (#21).

### Changed

- The help text of a test binary, which `go test -args -help` prints,
  names the argument of six flags after its meaning and no longer after
  its Go type: `-pbt.checks number` where it was `-pbt.checks int`. The
  names are `number` for `-pbt.checks`, `-pbt.failures` and
  `-pbt.searchsteps`, `size` for `-pbt.startsize` and `-pbt.maxsize`, and
  `seed` for `-pbt.seed`. `-pbt.budget` and `-pbt.shrinktime` keep the
  name `duration`, and their descriptions now include `as a duration`.
  The other descriptions and all defaults are the same. pbt now records
  in the values of these flags that someone set them, so that a flag wins
  over its environment variable, and package flag names a type only for
  its own flag values (#19).
- `Check` and `CheckFails` keep a counterexample when the deadline of
  `go test -timeout` nears. Until now the timeout panic could arrive while
  pbt shrank a failure, and the report, the saved case and the JSON line
  were lost. When the `TB` has a method `Deadline() (time.Time, bool)`, as
  `*testing.T` has, pbt computes a cap once it has the first failing case:
  the deadline minus a reserve of a tenth of the time that is left, at
  least 1 second and at most 10 seconds. Shrinking tries no candidate
  after the cap, also under `MaxFailures`, where every failure shares the
  cap. `Check` then saves and reports the best case so far. `CheckFails`
  returns it without saving it. The `HealthShrink` note reads
  `shrinking stopped after N steps: the test deadline is near; raise
  go test -timeout to leave time for shrinking`.
  The analysis of `Causality` stops at the cap too and reports `skipped:
  the test deadline is near`. `CheckExists` shrinks its witness against
  the same cap, so a witness can be less shrunk than before; the test
  still passes, and no note is added. The search does not end early, and a
  single case that runs longer than the reserve still meets the timeout
  panic. A `TB` without the method, a run with `-timeout=0` and a test
  inside a `testing/synctest` bubble behave as before (#18).
- With `-pbt.v` or `Verbose()`, `Check`, `CheckFails` and `CheckExists` log
  the command to reproduce the run in a new `[pbt] start:` line before the
  first case. Use `go test -v` or `go test -json` to keep the line if the
  test times out (#20).

## 0.8.5 - 2026-12-21

### Fixed

- Shrinking a stateful program could leave extra commands when the
  generator returned a command directly with `Just`. The shrinker now
  keeps the boundary of each command in a variable-length sequence, so
  it can delete related commands together even when one of them draws
  no choices (#27).

## 0.8.4 - 2026-12-19

### Fixed

- The seed form of the `reproduce:` command left out `-pbt.checks`,
  `-pbt.startsize`, `-pbt.maxsize` and `-pbt.searchsteps`. Without the
  saved case, for example on a fresh checkout or after `-pbt.nosave`, the
  printed command could miss a failure that the run found with these
  flags. The command now carries each of them whose value differs from
  the default and is the value the test used. The text report and
  `failures[].reproduce` of the JSON report now come from one builder, so
  the text report anchors and escapes each segment of the test name in
  `-run`, as the JSON report did. The quoted reports of the guide and the
  README show the new line (#15).
- The commands of chapter 12 that list the packages whose test binaries
  link pbt ran no package, or only part of them, and returned 0 when
  `go list` failed, for example when one test package did not load. By
  default the pipeline returned the status of `awk`, and even with
  `pipefail` the loops over `$(pbt_packages)` ignored the status of the
  list. `pbt_packages` now returns the status of a failing `go list` and
  fails when no test binary links pbt, and the loops assign the list to a
  variable before they use it. `run_reports` names a package whose
  `go test` fails and goes on. The new `base_reports` removes the
  worktree of the merge base even when its run fails, and the comparison
  does not start after a failure. The library is unchanged (#16).
- `MIGRATION.md` called rapid's fail files temporary files. rapid keeps
  them under `testdata/rapid/<Test>/` and replays them before the search,
  as pbt does with `testdata/pbt`. The page now maps the fail files,
  `-rapid.failfile`, `-rapid.nofailfile` and `-rapid.steps`. A new section
  lists three behaviours of rapid that a CI job can depend on and that pbt
  does not share: the `RAPID_*` environment variables, the reduction under
  `-short`, and the early end of the search before the test deadline, and
  says what to use in pbt instead. The library is unchanged (#17).

## 0.8.3 - 2026-12-07

### Fixed

- `TestGoMailAddressDivergences` and `TestSMTPUTF8NetMail` in the package
  `format` failed on Go 1.27, which made `net/mail.ParseAddress` accept
  IPv6 address literals such as `a@[IPv6:::]`. The tests now expect the
  behaviour of the running toolchain, and the documentation of
  `RFC5321Mailbox` and `RFC5322AddrSpec` names the release: Go 1.27
  accepts a literal whose tag is spelled `IPv6:` and whose embedded IPv4
  address has no leading zeros, and still rejects the other forms that
  RFC 5321 allows. The generators are unchanged. (#11)

## 0.8.2 - 2026-12-05

### Fixed

- `go test` gave some messages of pbt a source file of pbt as their
  position, as in `multiple.go:106: [pbt] failure 1 of 2: ...`, where the
  other messages carry the position of the call to `pbt.Check`. The
  prefix pointed into the library and not at the test. That happened to
  the reports, the summaries, the replay lines and the `gave up` error of
  a run with `MaxFailures` or `-pbt.failures` above 1, to a health note
  outside a failure report, to the lines of the automatic replay of
  `testdata/pbt` about a case that passes and about a file that cannot be
  read or decoded, to both lines of `CoverageGuided`, to the line `search
  stopped after ...` of `Budget`, to the errors of the JSON and
  observation writers, and to the shrink steps of `Verbose()`. The
  functions on the way to these messages did not call `Helper()`. Every
  function of pbt between `Check` or `CheckExists` and a call to `Logf`
  or `Errorf` now does, and the tests of the package check the positions.
  The shrink steps of `Verbose()` and `-pbt.v` are now logged when the
  shrink pass that accepted them ends, in the order of the steps, and no
  longer at the step itself (#9).

## 0.8.1 - 2026-12-05

### Fixed

- The guide no longer passes `-pbt.*` flags to `go test ./...`. Such a
  command fails when one test binary of the module does not link pbt,
  because that binary rejects the flags; the pbt module itself has such
  a package. The commands of chapters 4 and 11 now run the package in
  the current directory. Chapter 4 explains the restriction, says that
  the package list goes before the first `-pbt.*` flag, and says that a
  relative path of `-pbt.json`, `-pbt.observe` or `-pbt.replay` starts
  from the package directory. The library is unchanged (#8).

## 0.8.0 - 2026-12-05

### Changed

- `HealthStale` now also warns when `Assume`, `Skip` or a generator
  discards the replay of a saved case. pbt does not count a discarded
  replay as a test, so the file stops guarding against its regression.
  Until now the automatic replay of `testdata/pbt` logged nothing for
  such a case unless the discard came before a saved draw: the run
  passed, and only `saved_cases[].status` in a JSON report said
  `discarded`. The warning names the file and what discarded the case, as
  in `saved case "testdata/pbt/TestHalf/…" is stale: the replay was
  discarded by Assume at half_test.go:12 (assumption failed), so it does
  not count as a test`. When a draw also differs from its saved comment,
  one warning reports both. `CheckHealth(HealthStale)` and
  `-pbt.checkhealth=stale` make the warning fail a passing run, and
  `IgnoreHealth(HealthStale)` hides it. `CheckHealth()` without arguments
  still leaves it a warning. A JSON report lists the note in `health`;
  `saved_cases[].stale` still reports the comparison of the draws alone
  (#7).
- A case that the property discards and that a `Cleanup` discards again
  now keeps the reason of the first discard, the one that stopped the
  property. Until now the discard of the cleanup replaced it in the
  `gave up` message, in the log line of `-pbt.replay` and among the
  sources that `HealthFilter` names.

## 0.7.1 - 2026-12-05

### Fixed

- `-pbt.replay` and `ReplayFile` logged `the property passes on it` for a
  saved case that `Assume`, `Skip` or a generator discarded, while the
  JSON report of the same run gave it the status `discarded`. The line is
  now `[pbt] replayed FILE: the case was discarded (REASON)`, and only a
  case that passes logs `the property passes on it` (#6).

## 0.7.0 - 2026-12-05

### Added

- Each top-level draw in the `failures` and `witness` of a JSON report
  now has `go`, an untruncated Go expression of the value as `Draw`
  returned it, such as `int8(-3)` or `map[string]int{"a": 1}`, and
  `go_reason`, which says why `go` is null: `nested_draw`,
  `unfinished_draw`, `unsupported_type`, `non_finite_float`,
  `negative_zero` or `too_long`. It covers `bool`, `string`, the integer
  and float types and unnamed slices, arrays and maps of them. pbt writes
  it only when `ReportJSON` or `-pbt.json` is set, before the property can
  change the value; saved files keep their format. The schema stays at
  `go.ymotongpoo.com/pbt/report/v1` (#5).
- The guide's chapter for coding agents now shows how a property and a
  regression test share one oracle through a `pbt.TB` helper, and why a
  literal regression test helps even when a saved case is not stale (#4).
- The guide's chapter for coding agents now shows how to review a change
  that keeps the tests passing: saved cases deleted or renamed in git,
  saved cases that replay as discarded, stale or invalid, files under
  `testdata/pbt` that no run replays, and a comparison of the reports of
  the merge base and the change with a fixed seed (#3). Step 9 of the
  workflow in `llms.txt` points to it.

## 0.6.0 - 2026-12-04

### Added

- JSON failure and witness cases now include `messages`, `logs`, `panic`
  and `stateful`, so a program reads what failed without parsing the
  `errors` text. `logs` includes the output of `OnFail` callbacks. The
  `stateful` object identifies the failing check, step, branch and
  command, and includes command results, branch histories and the logged
  model state when available. The schema stays at
  `go.ymotongpoo.com/pbt/report/v1`.
- JSON reports now list saved cases and their replay outcomes in
  `saved_cases`, including cases whose draws differ from the saved
  comments. `Verbose()` and `-pbt.v` log one line for each automatically
  replayed saved case that now passes.
- The guide's chapter for coding agents now shows how to verify that a
  property catches a bug planted in test code.

### Changed

- The JSON report no longer escapes `<`, `>` and `&` as `\u003c`,
  `\u003e` and `\u0026`, so Go renderings such as `<nil>` and `&T{...}`
  read as the text report prints them. A JSON decoder returns the same
  strings as before.

## 0.5.4 - 2026-12-04

### Fixed

- Shrinking a stateful program stopped at a local minimum when a later
  command picked an earlier result with `SampledFrom(model)`: deleting an
  earlier command made the same index pick another result, and the failure
  disappeared (#1). When every other pass is stuck, the shrinker now
  deletes an element of a collection and moves one other number choice by
  one in the same candidate, and deletes two sibling elements that are not
  adjacent, such as a command that adds to the model and a later one that
  removes it. The store of #1 now shrinks to its 5-command program for
  every seed tried, 1000 of 1000 against 18 of 50 before. Counterexamples
  that were already minimal stay the same, but a report may count more
  shrink steps.

## 0.5.3 - 2026-11-25

### Fixed

- `Observations` wrote each `Classify` label and each `Collect` value as
  a feature `label:<text>` with an integer count. Tyche draws an integer
  feature only for the cases that have it, so every label showed one bar
  at 1, and the share of the cases without the label was lost. The
  feature `label:<label>` is now `"true"` if the condition held in a call
  with the label and `"false"` if it held in none, in every case that
  classifies the label. Tyche draws it as the share of each value, in its
  bar chart and in the mosaic chart that it uses when a property has two
  or more string features. `Collect` values are now the features
  `collect`, `collect#2`, `collect#3`, ... with the `%v` text of each
  value in call order. A program that read the counts must read these
  values instead. The console statistics and `ReportJSON` are unchanged,
  and with observations off, `Classify` and `Collect` allocate as before.

### Changed

- The guide explains how to open the observations in Tyche's VS Code
  extension. Its setting `tyche.observationGlobs` covers only the
  directories of Hypothesis and QuickCheck by default, and Tyche does not
  start for Go files until a command such as **Tyche: Refresh Live View**
  runs. The guide and the documentation of `Observations` list the
  features of a record.

## 0.5.2 - 2026-11-25

### Changed

- `llms.txt` opens with the steps of testing a project with pbt, each
  with the tools it needs and a link to its section of the guide's
  chapter "Testing a project with an agent", before the list of chapters.
  The README gives a prompt that hands a coding agent this workflow. The
  library is unchanged.

## 0.5.1 - 2026-11-25

### Fixed

- `TestGoURLDivergences` in the package `format` failed on Go 1.25.0 and
  1.25.1, which the module supports. It expected `net/url.Parse` to reject
  IPvFuture literals such as `http://[v1.x]/`, which Go rejects only from
  Go 1.25.2, where `url.Parse` started to accept only an IPv6 address in
  brackets. The test now expects the behaviour of the running toolchain,
  and the documentation of `RFC3986URI` names the release. The generators
  are unchanged.

## 0.5.0 - 2026-11-25

### Added

- `Causality(n)` and `-pbt.causality=N`, which explain a failing
  stateful test. The first failing program is rewound to prefixes of its
  commands before shrinking, each prefix is continued `n` times with
  fresh choices, and the report lists how often the same failure recurs
  after each prefix. The largest rise is bisected down to one step, which
  names the command after which the failure became likely, even when a
  later command detected it. Sequential `Commands` and `fsm` programs are
  analysed; parallel programs and properties without commands are
  skipped with a note. The analysis costs at most `16*n` runs.
- `T.Signature(name)`, which names the identity of a case's failure. The
  name replaces the site of the assertion or the panic for shrinking, for
  grouping under `MaxFailures`, for the names of saved files and for
  `HealthFlaky`, so that one assertion that covers several causes can
  report them apart.
- `HealthStale`: a saved case whose recorded draws differ from the draws
  of its replay is reported, because the generator changed and the replay
  tests another input. It warns by default.
- `HealthDuplicate`, which warns when fewer than half of at least 20
  generated cases are distinct, and `WarnHealth` and `-pbt.warnhealth`,
  which turn it on as a warning. It is off by default, because a property
  over a small domain is often intended.
- `Budget(d)` and `-pbt.budget`, which stop generating cases once `d` has
  passed since the search began. A run cut short passes with the cases it
  ran and says so in its summary; replay and shrinking are outside the
  budget.
- `ReportJSON(path)` and `-pbt.json`, which append one JSON line per
  `Check` or `CheckExists` under the schema
  `go.ymotongpoo.com/pbt/report/v1`: the status, the counts and
  durations, each failure with its identity, draws, saved file and
  reproduce command, the health notes, the statistics and the objectives.
- `Observations(dir)` and `-pbt.observe`, which write one record per
  evaluated case in the OpenPBTStats format that
  [Tyche](https://github.com/tyche-pbt/tyche-extension) and Hypothesis's
  observability use, one file per test.
- `CoverageGuided()` and `-pbt.coverage`, an experimental search for
  `go test -cover`: a passing case that raises `testing.Coverage()`
  becomes a seed, and later cases alternate between fresh cases and
  mutations of the seeds. Without instrumentation the option logs a hint
  and the search is unchanged.

### Changed

- A saved case that has gone stale logs a `HealthStale` warning when it
  is replayed. Nothing else changes for a run that uses none of the new
  options: the cases, their order and the reports are the same as in
  0.4.0 for the same seed.

## 0.4.0 - 2026-11-24

### Added

- The package `go.ymotongpoo.com/pbt/format`, which generates strings in
  the formats that standards define: timestamps and durations of RFC 3339,
  ISO 8601, RFC 9110 and RFC 5322, IP, MAC and host name text, e-mail
  addresses of RFC 5321, RFC 5322, RFC 6531 and the HTML standard, URIs of
  RFC 3986, HTTP tokens, fields, media types and cookies, UUIDs, JSON and
  I-JSON, JSON Pointers, CSV, the encodings of RFC 4648, Semantic
  Versioning, BCP 47 language tags, E.164 numbers, Luhn-checked card
  numbers and ISBNs. A function named after a standard, such as
  `RFC5321Mailbox`, covers its production for testing parsers; a plain
  name, such as `Email`, generates the common form. `Time(layout)` takes
  the layout constants of package time. Every value is built from the
  grammar, so shrinking keeps it valid.
- Generators of standard library types: `Time`, `TimeRange`, `Duration`,
  `DurationRange`, `FixedZone` and `Zone` for package time, which lean
  toward the edges of the calendar and the changes of a zone's offset;
  `IPv4`, `IPv6`, `Addr`, `AddrIn`, `Prefix` and `AddrPort` for
  `net/netip`, with the special-purpose blocks of RFC 6890; and
  `HardwareAddr`.
- `RuneIn`, which draws runes from the range tables of package unicode,
  and `StringMatching`, which builds strings that match a regular
  expression as a whole.
- Health checks: `HealthCheck` with `HealthFilter`, `HealthLarge`,
  `HealthSlow`, `HealthFlaky` and `HealthShrink`. A passing run warns
  about wasted, oversized or slowly generated input; a failing report
  notes a failure that did not recur on replay and a shrink that ran out
  of budget. `CheckHealth` and `-pbt.checkhealth` turn warnings into
  failures, and `IgnoreHealth` and `-pbt.ignorehealth` hide them.
- `MaxFailures` and `-pbt.failures`, which collect, shrink, save and
  report up to n failures that fail in different ways.
- `Maximize` and `Minimize` accept several names per case; the targeted
  search takes turns between the objectives.
- `BoundedGrowth` and `UnboundedGrowth`, which share the growth allowance
  of `Make` among the collections of a hand-written generator, or exempt
  a part from it.
- `Make` and `cmd/pbtgen` generate `time.Time`, `*time.Location`,
  `netip.Addr`, `netip.Prefix`, `netip.AddrPort`, `net.IP` and
  `net.HardwareAddr` with the new generators, and take `min` and `max`
  RFC 3339 tags on `time.Time` fields.

### Changed

- A report names an unlabeled draw at the top level of a property after
  the variable it is assigned to, as in `start (Time()) = ...`, or after
  its file and line, as in `Int() at prop_test.go:12 = 5`. `Verbose` adds
  the line to every draw. Tests that match the text of reports may need
  updating.
- A failing `Check` replays the failing case once before shrinking, so a
  property and its cleanups run one more time on a failure.
- The shrinker can switch an alternative of `OneOf` or `Frequency`, or
  shorten a length drawn first, and reconnect the choices that follow.
  Counterexamples for an existing seed can be smaller than in 0.3.4.
- `Make` bounds the total work of a value: one value spends at most
  `8*max(size, 1)` units of growth across all its collections, strings,
  map entries and pointers, and recursive references stay nil or empty
  once the allowance is spent. Values that used more than that, and some
  deeply recursive values, differ for an existing seed; other values stay
  as they were. `Make[time.Time]` and the other standard types above are
  no longer zero.
- `Maximize` and `Minimize` no longer panic when a case reports a second
  utility name.

To upgrade from 0.3: tests that assert on the text of a report with an
unlabeled draw, such as `Int() = 5`, now see the variable name or the file
and line; a property with side effects runs once more when it fails;
`WithType` generators for `time.Time` and the netip types can be dropped.

## 0.3.4 - 2026-11-14

### Fixed

- The shrinker tries the same candidates in the same order for the same
  seed. Two passes ranged over a map: the pass that sorts sibling spans
  took the groups of a parent in Go's random map order, and the pass that
  lowers duplicate choices sorted its groups with ties left in map order.
  When a counterexample had more than one sortable group, two runs with
  the same seed could shrink along different paths and stop at different
  counterexamples. Both passes now use a fixed order: groups in the order
  of their first span, and duplicate groups by value, kind and the rest of
  their metadata. Generation is unchanged, so the first failure for a seed
  is the same as before; the shrink path can differ from v0.3.3.

## 0.3.3 - 2026-11-01

### Fixed

- `Float64Range` and `Float32Range` stay within their bounds when the
  whole range lies beyond ±2^53, such as `Float64Range(1e308,
  math.MaxFloat64)`. The bounds were converted to `int64` before they were
  clipped, which is implementation-defined for values outside the `int64`
  range, so on amd64 the integral form could draw values such as 0. Other
  ranges generate the same values for an existing seed as before.

## 0.3.2 - 2026-11-01

### Fixed

- `Conjunction` preserves an earlier failure when a later sub-property
  discards the case.
- Cleanup callbacks cannot replace a panic from the property with a
  discard or another panic. All callbacks still run, and a cleanup failure
  takes precedence over a discard.
- Wide integer generation uses value bits independent of the width
  selector, restoring access to previously unreachable high-bit patterns.
  This changes some generated cases for an existing seed; saved choice
  sequences still replay as before.
- `NoShrink` validates protected draws after replay, so deleting choices
  cannot change a retained value. Collections can still drop protected
  elements.
- `Rune` includes the maximum Unicode scalar value, `U+10FFFF`.

## 0.3.1 - 2026-11-01

### Added

- `CommandGen`, an alias of `Gen[Command]`, for the signature of a function
  that returns a command generator: Go infers the type argument in a call
  to `Map` or `Frequency` but not in a declaration. `Commands`,
  `ParallelCommands`, `NoCommands` and `fsm.Transition` are written with
  it, which changes no type.

## 0.3.0 - 2026-10-31

### Changed

- The stateful API has no type parameters. `Command` is a struct of
  functions that close over the model and the system under test, which
  live in variables of the test; `Commands(init, gen)` and
  `ParallelCommands(init, gen)` take a function that puts the model in its
  initial state and a generator of the next command for the current state;
  `RunSequential(t)` and `RunParallel(t)` take no system. pbt replays a
  sequence by calling `init` and then the `Next` of every command, so the
  model is changed in place instead of being copied.
- Package `fsm` follows: `fsm.Commands(initial, init, transitions)` takes
  the name of the first state, an init function for the state data and a
  function from a state name to its transitions. `Transition` has no type
  parameters and state names are strings. Commands are named
  "from -> to: name" in the program and in the statistics.

### Added

- `W(weight, gen)`, which pairs a weight with a generator for `Frequency`
  and infers the type a `Weighted` literal would spell out.
- `Length(min, max)`, `Branches(n, maxLen)` and `ModelState(f)`, options of
  `Commands` and `ParallelCommands`, which replace `CommandsN` and
  `ParallelCommandsN` and let the report show the model.

### Removed

- `Cmd`, the `Command` interface, `CommandName`, `CommandsN`,
  `ParallelCommandsN`, `fsm.State` and `fsm.Machine`.

To upgrade a stateful test from 0.2: move the model and the system into
variables of the property, drop the type arguments and the `state` and
`sys` parameters of the command functions, make `Next` update the model in
place, write an `init` function that resets it, and pass neither the
initial state to `Commands` nor the system to `RunSequential`. Chapters 5
to 7 of the guide show the result.

## 0.2.0 - 2026-10-31

### Added

- `AnyFloat64`, which generates NaN and the two infinities alongside the
  finite values of `Float64`.
- `Deadline`, the new name of `Timeout`; `Timeout` stays as a deprecated alias.
- `ReportDepth`, which sets how many levels of nested labeled draws a report
  lists; the default stays at three.
- `ReplayFile` and the `-pbt.replay` flag, which replay one saved test case
  before searching, whatever test saved it, and `NoReplay`, which skips the
  cases saved under `testdata/pbt`.
- `-prefix` in `cmd/pbtgen`, which names the generated functions.
- This changelog.

### Changed

- Shrinking keeps the identity of the failure it started from: the site of
  the assertion, the type and site of the panic, or the check and command of
  a stateful run. A candidate that fails in another way is not adopted, so a
  panic no longer shrinks into an unrelated assertion that a smaller input
  trips. A `Conjunction` keeps the identity of the first sub-property that
  failed.
- `Cover` requirements are decided from the 99.7% Wilson interval of the
  observed share. Under `CheckCoverage`, `Check` keeps running cases, up to
  twenty times the configured number, until every requirement is decided, and
  fails when one is still undecided. A case counts once per label however
  often it calls `Cover`, the highest required share wins, and a share
  outside (0, 100] panics.
- A report lists a labeled draw after the value it contributes to and nests
  it by labeled draws only, so an unlabeled generator in between no longer
  pushes it past the depth limit. A draw that did not finish is marked.
- Size 0 gives empty collections, and `Sizes` accepts a start size of 0.
- `Maximize` and `Minimize` panic when a case reports a second utility name.
- `SampledFrom` copies its slice; `Just`, `Fn` and `Make` document what they
  share between cases and when they may be called.
- `Resolve` names the wanted type in its message and resolves a nil result
  to the zero value.
- `cmd/pbtgen` reads the files that `go build` compiles on the current
  platform, leaving out files excluded by build constraints, and rejects a
  generated name the package already declares.

## 0.1.0 - 2026-10-31

The first release: generators with shrinking over a choice sequence, size
and distribution control with statistics, stateful and parallel command
testing with symbolic variables, the `fsm` package, targeted search and
existential properties, `Make` and `cmd/pbtgen` for generators derived from
types, failures saved under `testdata/pbt` and replayed, and a port of every
chapter of *PropEr Testing* under `examples/`.
