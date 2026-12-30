# Design of pbt, a property-based testing library for Go (draft)

This is the design as of 2026-10-31. The library is named `pbt` and its import
path is `go.ymotongpoo.com/pbt`. The section "Repository and module setup" at
the end lists what that requires. A Japanese version of this document is in
[DESIGN.ja.md](DESIGN.ja.md); when the two disagree, this file wins.

## Goals

**Property-based testing** (PBT) generates random inputs and checks that a
property holds for each of them. When one fails, it minimizes the input
before it reports it. Go has [rapid](https://github.com/flyingmutant/rapid)
and [gopter](https://github.com/leanovate/gopter), but both cover far less
than Erlang's [PropEr](https://proper-testing.github.io/) or Haskell's
[QuickCheck](https://hackage.haskell.org/package/QuickCheck). This library
sets out to:

- Bring the PropEr feature set to Go: statistics, stateful testing with
  symbolic variables, parallel command testing, targeted PBT, existential
  properties, function generation, and generators derived from types.
- Keep what rapid does well: type-safe generators built on generics,
  shrinking that needs no user code, and failures that are saved and replayed.
- Feel like a natural extension of the standard `testing` package.
- Express every example and exercise of *PropEr Testing* by Fred Hebert, the
  author of *Learn You Some Erlang for Great Good!*. The edition is the one
  published at [propertesting.com](https://propertesting.com/). This document
  calls it "the book".

gopter predates generics and works through `interface{}`, so rapid is the
point of comparison.

## Feature comparison

The rapid column reflects the
[pkg.go.dev index of v1.3.0](https://pkg.go.dev/pgregory.net/rapid). The
Hegel column reflects the Go frontend of the
[hegel](https://github.com/hegeldev/hegel) monorepo at commit 980d45f, a
library on the Hypothesis engine that calls a native library. The ephyra
column reflects [ephyra](https://github.com/datadog-labs/ephyra) v0.0.1 at
commit 3983b2e, a Rust library from Datadog. The pbt column describes v0.5.0.

| Feature | PropEr | QuickCheck | rapid v1.3.0 | Hegel (Go) | ephyra | pbt |
| --- | --- | --- | --- | --- | --- | --- |
| Type-safe generators | n/a (dynamic typing) | yes | yes | yes | yes | yes |
| Shrinking without user code | partial (custom types need a shrinker) | partial (`shrink` must be implemented) | yes | yes | partial (built-in and derived generators; `map` drops the shrinker, so other shapes need `with_shrink`) | yes |
| Shrinking across Bind (`?LET`) | partial (shrinks the inner value, regenerates the outer) | no (`>>=` loses shrinking) | yes | yes | partial (`dependent`; `and_then` loses shrinking) | yes |
| Shrinking control (`?SHRINK`, `?LETSHRINK`) | yes | yes | no | no | yes (hand-written shrinkers, checked by `check_shrinker`) | yes |
| Size parameter (`sized`, `resize`) | yes | yes | no | no | yes (`sized`, `max_size`) | yes |
| Weighted choice (`frequency`, `weighted_union`) | yes | yes | no (`OneOf` is uniform) | no (`OneOf` is uniform) | yes (`frequency`, `weighted`) | yes |
| Distribution checks (`cover`, `checkCoverage`) | no | yes | no | no | partial (`cover` warns below a fixed 5%) | yes |
| Statistics (`collect`, `classify`, `aggregate`, `measure`) | yes | yes | no | partial (events) | partial (`classify`, `label`, `feature`, `observe`) | yes |
| Property combinators (`conjunction`, `?IMPLIES`, `?WHENFAIL`, `?TIMEOUT`) | yes | yes | no | partial (`Assume`, `Note`) | partial (`assume!`, `TestResult`) | yes |
| Stateful testing | yes | no (separate libraries) | yes | yes (rule methods found by reflection) | partial (sequences of operations as generated values) | yes |
| Symbolic variables | yes | n/a | no | partial (value pools) | no | yes |
| Parallel command testing (interleaving check) | yes | no | no | no (concurrent rules with invariants) | no | yes |
| Targeted PBT | yes | no | no | yes (labeled targets) | yes (`target`, search loops) | yes (several objectives) |
| Existential properties (`?EXISTS`) | yes | no | no | no | no | yes |
| Function generation | yes | yes | no | no | no | yes |
| Generators derived from types | yes (from type declarations) | partial (generic deriving) | yes (`Make[T]`) | yes (`Default`) | yes (`derive(Arbitrary)`, `any::<T>()`) | yes (reflection and code generation) |
| Generators of standard text formats | no | no | partial (`StringMatching`) | yes (e-mail, URL, domain, IP, dates, regular expressions) | no | yes (the package `format`) |
| Health checks of the run | no | no | no | yes | yes | yes (warnings; `CheckHealth` makes them failures) |
| Several distinct failures in one run | no | no | no | yes | yes (`failures(n)`) | yes (`MaxFailures`; `Signature` names the causes) |
| Expecting a failure (`fails/1`, `expectFailure`) | yes (`fails/1`) | yes (`expectFailure`) | no | partial (`Run` returns the failure as an `error`) | partial (`check` returns a `Report` with the counterexample) | yes (`CheckFails`, after v0.8.5; returns the kind, messages and signature of each counterexample) |
| Checking functions against specs (`check_spec`) | yes | no | no | no | no | partial (limited to "does not panic" and similar) |
| Saving failures and replaying them | partial (in-process only) | no (only a seed to pass again) | yes | yes (a database) | yes (a regressions file, `EPHYRA_REPLAY`) | yes |
| Hooking into a coverage-guided fuzzer | no | no | yes (`MakeFuzz`) | no | n/a (its own coverage-guided search, below) | no (out of scope) |
| Coverage-guided search within a run | no | no | no | no | yes (LLVM counters, per line) | partial (`CoverageGuided`, block coverage under `go test -cover`) |
| Explaining which step caused a stateful failure | no | no | no | no | yes (`loops::causality` over a `Trace`) | yes (`Causality`, steps from the command spans) |
| Fault localization from coverage | no | no | no | no | yes (suspect functions ranked) | no |
| Naming the identity of a failure | no | no | no | no | yes (`signature`) | yes (`Signature`) |
| Time budget of a run | no | no | no | no | yes (`budget`) | yes (`Budget`) |
| Machine-readable report and per-case observations | no | no | no | no | yes (JSON report, OpenPBTStats) | yes (`ReportJSON`, `Observations` in OpenPBTStats) |
| Pure Go, no native library | n/a | n/a | yes | no (loads libhegel) | n/a (Rust; coverage needs `-C instrument-coverage`) | yes |

## Reusing testing.F

Users see Go's fuzzing as `testing.F`, but the implementation lives in
`internal/fuzz`. The table lists what the Go 1.27.1 sources show and what
follows from it.

| Aspect | Fact | Consequence |
| --- | --- | --- |
| Visibility | `internal/fuzz` cannot be imported from user modules | Copying the code is the only way to reuse it |
| Minimization | `isMinimizable` returns true only for `string` and `[]byte`; integers and floats are never minimized. The algorithm trims the tail and then deletes single bytes | Useless for structured values |
| Mutation | Covers every primitive type | A reference for the neighborhood function of targeted PBT |
| Coverage | The edge counters that guide `go test -fuzz` exist only in a binary built for fuzzing. A binary built by `go test -cover` exposes the share of executed blocks through `testing.Coverage()`, read from live counters | The fuzzer's feedback stays out of reach; the block coverage of `go test -cover` can steer a search, which `CoverageGuided` does |
| Process model | A coordinator and worker processes that talk over shared memory and RPC | Too heavy for a PBT run that finishes within a second |
| `F.Fuzz` arguments | Only primitive types, `string` and `[]byte` | Structured values would have to be built from `[]byte` by hand |

Decision (2026-10-31): pbt neither reuses `testing.F` nor plugs into it. The
shrinker is our own, and pbt saves failures under `testdata/pbt/`, following
the idea of `testdata/fuzz`. A choice sequence is a byte sequence, so one
function that returns `func(*testing.T, []byte)` could connect to `F.Fuzz`
later. That is outside the scope of this library.

## The core decision: how to shrink

**Shrinking** replaces a failing input with simpler inputs until it finds a
minimal one that still fails. The shrinking method bounds both the API and
the feature set, so it comes first. There are three candidates.

| Method | Examples | Mechanism | Shrinks across Bind | User effort | Value-level hints |
| --- | --- | --- | --- | --- | --- |
| Type-directed | QuickCheck, PropEr, gopter | Each generator carries a function from a value to its shrink candidates | no (QuickCheck's `>>=` loses shrinking; PropEr's `?LET` shrinks the inner value and regenerates the outer one, so progress on the outer value is lost) | A shrinker for every custom type | yes |
| Integrated | [Hedgehog](https://hedgehog.qa/), [falsify](https://hackage.haskell.org/package/falsify) | A generator returns a lazy tree of a value and its shrink candidates; Bind composes the trees | yes | none | partial (by rewriting the tree) |
| Choice sequence | [Hypothesis](https://hypothesis.readthedocs.io/), rapid | A generator is a deterministic function of a sequence of choices; the shrinker rewrites the sequence and regenerates the value | yes | none | no in Hypothesis; pbt adds `ShrinkTo` and `LetShrink`, described below |

pbt uses the **choice sequence** method, for three reasons. Shrinking works
across Bind, Filter, and any generator code a user writes. A command sequence
in a stateful test becomes a sequence of command choices and argument choices.
Deleting commands and shrinking arguments therefore use the same machinery. A
choice sequence is a byte sequence, so saving a failure and replaying it from
a seed share one representation. rapid shows that the method is practical in
Go.

The method comes from Hypothesis, but only the shrinking mechanism does. My
disagreement with Hypothesis, described in the next section, is about keeping
distribution control away from users, not about the mechanism. Integrated
shrinking would be possible with lazy trees built on Go 1.23's `iter.Seq`. It
would cost memory to hold the trees and a second representation for saved
failures, so pbt does not use it.

Some PropEr features have no direct expression in a choice sequence. pbt
recovers them as follows.

- `?LETSHRINK`, which shrinks a tree to one of its subtrees. The sequence
  records, with a label, which generator consumed which span of choices. The
  shrinker replaces a span with a descendant span that carries the same
  label. Hypothesis calls this `pass_to_descendant`. For explicit control,
  pbt also offers `LetShrink`: it generates all parts and records one extra
  choice, "combine the parts or return one of them". Generation always
  combines; shrinking flips the choice to a part. This covers the book's
  `A ++ B ++ C` and tree examples in Chapter 8.
- The size parameter. Hypothesis and rapid hide it; pbt exposes it as PropEr
  does. The runner grows the size from a start size to a maximum, and during
  shrinking the size stays fixed while the choices shrink.
- `?SHRINK`, which shrinks toward values of other generators. Chapter 8 uses
  it to re-center years on 1970 and time-zone minutes on 0, 15, 30 and 45.
  pbt offers `ShrinkTo(g, alts...)`, which has the structure of a
  `Frequency` whose first alternatives have weight 0 and whose last
  alternative is `g`. Generation only picks `g`; shrinking lowers the index
  and lands on an alternative. `ShrinkToward(center)` covers the common case
  of pulling a number toward one value.
- pbt does not offer general value-level shrinking, which would need an
  encoding from arbitrary values back into choices. The two tools above
  express every use in the book.

The shrinker keeps the identity of the failure it started from. A case
records where it first failed: the site of the assertion, or the type and
site of the panic; a stateful run records which check of which command
failed. The shrinker adopts a candidate only when it fails with the same
identity. Without that rule, a panic found at a large input can shrink into
an unrelated assertion that a smaller input trips, and the report hides the
bug the search found. Hypothesis calls the same idea the interesting origin
of a failure.

`NoShrink` protects the choices of a draw. After replay, the shrinker checks
that the protected draws form an unchanged subsequence of those in the
previous case. This allows a collection to drop protected elements without
letting deleted or shifted choices regenerate a retained element differently.

A later choice can index into what earlier choices built. A stateful
command that picks an earlier result with `SampledFrom(model)` is the common
case: deleting an earlier command makes the same index pick another result,
and the failure disappears unless the index moves by one in the same
candidate. Deleting a command that adds an element and a later one that
removes it again has the same problem when either is deleted alone. When
every other pass is stuck, two joint passes run: one deletes an element of
a collection (a span with a sibling of the same label) and moves one other
number choice within 32 choices of it by one, later choices first, and
one deletes two sibling spans of the same label that are not adjacent. Both
take only groups of at most 32 siblings. They run only when the other passes are stuck because they try
many candidates, most of which fail.

The runner records the property's outcome before running cleanup callbacks
and records each callback's outcome separately. Failures take precedence over
discards, including across the sub-properties of a `Conjunction`; cleanup
panics cannot replace a panic already recorded from the property.

## Design principle: users control the distribution

Hypothesis has no way to weight the alternatives of `one_of`. In July 2022 I
asked on hypothesis-users whether PropEr's `frequency/1` had an equivalent.
The maintainer, Zac Hatfield-Dodds,
[replied](https://groups.google.com/d/msgid/hypothesis-users/c67575ea-16c7-41f0-9e88-e16c1d589f8cn%40googlegroups.com)
with three reasons for not providing one. Probability options make the API
larger and harder to learn. They focus users on particular kinds of data
instead of the whole domain. And bugs hide where users did not think to look,
so Hypothesis, with HypoFuzz and CrossHair, outperforms almost any user at
finding them.

pbt does not take that position. In a long-running stateful test, you often
need to fix the ratio of reads to writes, or how often the test enters an
error path. Otherwise the test never reaches the state you want. PropEr and
QuickCheck expose `frequency` and `sized` and, at the same time, give you
`collect` and `classify` to observe the distribution. That pairing says the
user owns the distribution. If pbt hands you the distribution, it also hands
you the tools to check it. It therefore includes an equivalent of
QuickCheck's `cover` and `checkCoverage`. You declare that a class must make
up at least 20% of the passing cases. For requirements below 100%, the
decision is statistical: the requirement is met when the lower bound of
the 99.7% Wilson interval reaches the declared share, unmet when the upper
bound is below it, and undecided otherwise. A 100% requirement is met if
every passing case hits the label and unmet if any case misses it; no
statistical interval is used. Without `CheckCoverage`, `Check` logs a
shortfall. With it, `Check` keeps running
cases, up to twenty times the configured number, until every requirement is
decided, and fails on a shortfall or on evidence that is still short. A pass
then means that the data support the share, not that the run was short.

To the argument that the engine beats people at exploration, pbt answers with
targeted PBT. You write a utility function and the engine searches for inputs
that maximize it, so you also decide where the search goes.

Weights in a choice sequence follow one rule. A weight affects only the
probability at generation time; shrinking moves toward the first alternative
no matter what the weights are. The order of the alternatives in `Frequency`
is the shrinking priority. Primitive generators still lean toward boundary
values by default, and a combination of `Frequency` and `Just` overrides that.

## Diagnostics, several failures and standard formats

v0.4.0 takes four ideas from Hegel and Hypothesis and fits them to the
principles above. Each one keeps the engine in pure Go.

Health checks follow the pairing of `Cover` and `CheckCoverage`: a passing
run warns, and an option turns the warning into a failure. `HealthFilter`
reports wasted cases, by the `Filter`, `Assume` or `Skip` that threw them
away; `HealthLarge` reports cases that draw too many choices, by the draws
that consumed them; `HealthSlow` reports slow generation and never fails a
run unless it is named, because CI machines vary. On a failure, `Check`
replays the case once before shrinking: a failure that does not recur gets
a `HealthFlaky` note, and is still shrunk and saved, since a race in a
parallel test is flaky by nature. A shrink stopped by its budget gets a
`HealthShrink` note.

The deadline of the test stops a shrink too. `go test -timeout` ends the
test binary with a panic, and a `Check` that is shrinking at that moment
loses its report, its saved case and its JSON line. `Check` and
`CheckExists` read the deadline through a type assertion on the TB of the
caller, since a `Deadline` method on `TB` would break custom TBs, and
before `ReportJSON` or `Observations` wrap that TB. When the run has its
first failing case or its witness, it computes one cap: the deadline minus
a reserve of `clamp(left / 10, 1s, 10s)`, where `left` is the time to the
deadline. Saving and reporting a case of a million choices takes 0.3
seconds, a third of the floor; the share of a tenth gives a long run room
for a candidate that takes seconds; the ceiling is the fixed reserve of
rapid. Every shrink ends at `min(now + ShrinkTime, cap)`, every identity
under `MaxFailures` shares the cap, and the causality analysis tests it
before each prefix. The stability replay always runs, because
`HealthFlaky` and the reported case depend on it. The `HealthShrink` note
names the deadline as the reason, and the JSON report gets no new field.
The cap is not a guarantee: pbt tests it before each candidate and cannot
stop a running case. The search never ends early because of the deadline,
as rapid's does: the number of checks would depend on the load of the
machine, and `Budget` already serves a time-boxed run. Saving the unshrunk
case before the shrink and replacing it later stays out as well: a file
name is the hash of the case, so replacing breaks the mapping, a second
file replays twice, and the write is not atomic. A `Deadline` that panics
counts as no deadline, because that of `*testing.T` panics inside a
`testing/synctest` bubble.

`MaxFailures(n)` keeps a run going after a failure and collects failures
whose identity, the site of the assertion or the type and site of the
panic, differs. The default of 1 keeps the earlier behavior. `CheckFails`
also returns one failure by default, so a test of a planted bug that
expects one counterexample needs no option.

The shrinker learned to switch an alternative. Lowering the first choice
of a span, such as the index of a `OneOf` or a length drawn before its
elements, changes how many choices the span consumes; the shrinker
replays the candidate and reconnects the choices that followed the old
span when the new one closes. The span is identified by the number of
spans begun before it, which is stable because the choices before it are
unchanged.

Standard formats live in the package `format`, built on the public API of
`pbt` alone. The typed generators of standard library types stay in
`pbt`, because `Make` and `cmd/pbtgen` need them, and a subpackage cannot
be imported by the package it builds on. The naming rule follows Go's own
layout constants such as `time.RFC3339`: a function named after a standard
generates the alternatives of its production, which a parser must accept,
and a plain name generates the common or canonical form, which a program
should write. Every generator builds its values from the grammar instead
of filtering them, so a shrink candidate is always valid.

Hegel's reflection over `Rule` and `Invariant` methods, its value pools,
its workload runner, its choice of engine phases and its entropy backend
for Antithesis are left out: explicit `Command` values already express
what the rules do, `Var` covers the pools, `TB` lets `Check` run outside
`go test`, and the existing options select the phases that matter.

## Ideas from ephyra

[ephyra](https://github.com/datadog-labs/ephyra), a Rust library that
Datadog published in October 2026 (v0.0.1, read at commit 3983b2e), is
built for tests that coding agents write and verify. Its position on
shrinking is the opposite of pbt's: users write the shrinker and the
mutator of every generator, and the library checks that both stay in the
generator's support. pbt keeps choice sequences, so a shrink candidate is a
value the generator produced and needs no such check. The features below do
not depend on that choice, and v0.5.0 takes them.

Causality analysis follows Antithesis and ephyra's `loops::causality`. A
failing stateful program is cut after k commands, the rest is drawn again
from fresh randomness many times, and the share of continuations that fail
with the same identity is measured for several k. The largest rise is
bisected down to one step. ephyra needs a `Trace` implementation that says
how to resume a value after a prefix. In a choice sequence the prefix is a
prefix of the choices, and the end of each command is already recorded, so
`Causality(n)` needs nothing from the user. It runs on the case as found,
before shrinking, because a minimal program leaves no distance between the
command that planted a bug and the command that detected it. Parallel
programs are skipped, because their generation order is not their
execution order.

`T.Signature` lets a property name the identity of a failure, as
`ephyra::signature` does. The identity, the site of the assertion or of the
panic, decides which candidates the shrinker accepts and how `MaxFailures`
groups failures. A round-trip check that fails in several ways has one site
and several causes; a name keeps the causes apart.

Two health checks come from ephyra's regressions file and its
`low_distinct_inputs` warning. `HealthStale` compares the draws recorded in
a saved case with the draws of its replay. A difference means that the
generator changed and that the replay tests another input. It warns by
default, because a saved case exists to replay one input. It also reports
a replay that is discarded, as "Reports for agents" explains.
`HealthDuplicate` counts the distinct choice sequences among the generated
cases and warns below one half. The size stays out of the key: it grows
with each case and would make most cases of a default run distinct. The
check is off until `WarnHealth` or `CheckHealth` names it, because a
property over a small domain repeats its inputs on purpose.

`Budget`, `ReportJSON` and `Observations` serve long and unattended runs. A
budget stops generating cases after a duration, and the summary says so. A
JSON line per run gives a program, or a coding agent, the outcome without
parsing the text of a report; its schema is versioned as
`go.ymotongpoo.com/pbt/report/v1`. Observations use the OpenPBTStats format
of Tyche and Hypothesis, which already has a viewer. Their features follow
what the viewer draws. A `Classify` label is `"true"` or `"false"` in every
case that classifies it, and each `Collect` call in a case is a string
feature of its own (`collect`, `collect#2`, ...). Tyche draws a string
feature as the share of each value, and two or more of them as a mosaic
chart that leaves out the cases without a feature. A count would hide the
cases without the label, because Tyche draws an integer feature only for
the cases that have it. The empty string of Hypothesis's `event` shows as
Present against Not present only while a property has one string feature;
the mosaic chart labels it N/A. pbt records a false `Classify` only while
it observes, so the statistics allocate as before. pbt writes files only.
A log shipper can send them to a backend, and the library adds no network
code.

The coverage-guided search is minimal. A test binary built by
`go test -cover` exposes the live coverage of the instrumented packages
through `testing.Coverage()`, a fraction of the executed blocks.
`CoverageGuided()` reads it after each passing case, keeps a case that
raised it as a seed, and alternates fresh cases with mutations of the
seeds. The signal is coarse: block coverage without hit counts or edges,
counters shared by the whole process, and a cost per reading that grows
with the number of counters. It still passes chains of comparisons that
random generation misses. With seed 1, the guided search passes six nested
byte comparisons over the values 0 to 15 after 52,114 cases, where 100,000
random cases do not. It does not replace `go test -fuzz`.

ephyra's other features are left out.

- Hand-written shrinkers and mutators, `check_shrinker` and `ephyra check`
  verify what choice sequences guarantee by construction.
- A search loop of the user's own over `Run`, and seed pools filled from a
  project's fixtures, need a way back from a value to its choices. That is
  the gap that keeps PropEr's `?USERNF` open.
- Fault localization ranks functions by the coverage of passing and
  failing runs. It needs counters per function, which `testing.Coverage()`
  does not give; reading them would mean decoding the files of
  `runtime/coverage`, whose format is internal to Go.
- The page that visualizes runs and the sink that sends metrics to Datadog
  depend on a server and on a vendor. The JSON files cover the same ground
  without either.

The guide gains a chapter for coding agents that test a project with pbt,
which plays the part of ephyra's STARTUP.md: deciding what correct means,
choosing oracles, reading failures and deciding what to change when
nothing fails.

## Reports for agents

The console failure report keeps its format for people reading test logs.
Agents can read failure details from `ReportJSON`. The new fields are
additive, so the schema stays at `go.ymotongpoo.com/pbt/report/v1` and
readers can continue to ignore fields they do not know.

A stateful failure records its kind, command and location with the
executed history and any logged model state. An agent can identify the
failing step and follow the results of the commands in each branch
without inferring their structure from log lines.

`saved_cases` records replay outcomes and whether the draws have changed.
Saved cases are regression tests, like Go's fuzz corpus. Keep the files
for later runs, including after a fix. Reporting leaves the corpus
untouched and replay uses the saved choices as written. Reshrinking saved
cases is outside this design.

A saved case can stop testing its input while every test passes: a later
`Assume`, `Skip` or `Filter` discards its replay. `HealthStale` reports
such a replay in the log and in `health`. It is the same check as the
comparison of the draws and not a separate one. Both conditions mean that
the file no longer tests the input that it was saved for. Both leave the
same decision: test that input another way, or delete the file. One name
also lets `CheckHealth(HealthStale)` and `IgnoreHealth(HealthStale)` cover
both conditions. The note names the line of the `Assume` or `Skip` that
discarded the case, as `HealthFilter` does for the search.
`saved_cases[].status` already says `discarded`, so `stale` stays the
result of the comparison of the draws alone. `CheckHealth()` without
arguments keeps its two checks, because a new `Assume` can rule out a saved
input on purpose.

A passing Go assertion such as `if got != want { t.Fatalf(...) }` leaves
no trace for a health check. `Cover` with `CheckCoverage` can already
measure how often the assertion is reached. The guide asks the agent to
run the property against a mutant to check whether its oracle can fail.

`CheckFails` is the runner of that check. Until v0.8.5 the guide and the
examples counted the calls of `TB.Errorf` on a recorder, which also
accepted a coverage shortfall, a give-up and a failed health check, and
could not tell a planted bug from an unrelated panic. `CheckFails`
requires a counterexample and returns it as a `Failure` with its report,
messages, signature and `FailureKind`, so the test can check the cause.
The errors of the run still reach `TB`. The search uses `Seed(1)` and
ignores the search flags of the suite, such as `-pbt.seed` and
`-pbt.checks`, and their environment variables, so that these settings
for the whole suite do not change the cases that it generates. A shorter
shrink time can still change the counterexample that it returns. The
run never reads or writes `testdata/pbt`, because a planted bug is not a
regression case. Every report of such a run carries `"expect": "failure"`
in `report/v1`, and its `kind` stays `check`; a reader that looks for
regressions leaves these reports out.

A change that keeps every test passing can still test less: it can delete
a saved case or narrow a generator. The guide shows how to review such a
change with `git`, `jq` and the reports of the base and the change, not with
a tool in the module. `report/v1` names a property only by its test and
does not record the configured settings. Two runs of 100 cases cannot
separate a real drop in a share from chance, and no comparison of reports
reacts to a weaker assertion. A command and new fields wait until projects
have used the recipe and found what it cannot decide.

An agent that turns a failure into a regression test needs the input as Go
source. The text report and `draws[].value` render a value with `%#v`,
which drops the type of a sized integer, cuts the text at the report limit
and shows the value at the end of the case. Each top-level draw in
`failures` and `witness` therefore has `go`, an untruncated, typed Go
expression, and `go_reason`, the reason when `go` is null. Two questions
decided its shape:

- When pbt records the value. A property may change a drawn slice or map
  in place, as `slices.Sort(xs)` does. `Draw` writes the expression before
  it returns, so the field holds the input that the property received.
  Restricting the field to immutable types would drop slices and maps, and
  the value at the end of the case gives a wrong literal for such a
  property. The writer runs only when `ReportJSON` is on, and it stops at
  65,536 bytes, so each draw costs at most that much formatting in the
  search and the shrinking. `-pbt.observe` alone pays a boolean check.
- Which execution the field describes. It describes the invocation that
  wrote the report. A replay of a saved case cannot recover an input that
  the first run did not record, and `stale: false` does not prove that a
  changed generator gives the same value, so the guide asks for
  `-pbt.json` when a case first fails.

The field covers `bool`, `string`, the integer and float types, and unnamed
slices, arrays and maps of them. Named types need a package qualifier that
depends on the test file's imports, and non-finite floats and `-0.0` need
package `math`; these get null with a reason instead. The saved files keep
their comment format, since a new format would make every saved case stale
under `HealthStale`.

## API sketch

Like rapid, a property draws values from generators inside its body. Go has
no variadic type parameters, so a QuickCheck-style `ForAll` that lists
generators needs one function per arity. `ForAll`, `ForAll2` and `ForAll3`
exist as sugar. The equivalents of PropEr's macros are functions that treat a
`Property` as a value. The listing below is the API as implemented; the
package documentation is the reference.

```go
package pbt

// A generator: a deterministic function that consumes choices and returns a value.
type Gen[V any] struct{ /* unexported */ }
func (g Gen[V]) Draw(t *T, label string) V
func (g Gen[V]) Example(seed ...uint64) V                 // proper_gen:pick

func Int() Gen[int]
func IntRange(lo, hi int) Gen[int]
func IntRangeToward(lo, hi, center int) Gen[int]          // ?SHRINK re-centering for numbers
func Integer[I integer]() Gen[I]                          // and IntegerRange, IntegerRangeToward
func Float64() Gen[float64]                               // and Float64Range, Float32, Float32Range
func AnyFloat64() Gen[float64]                            // Float64 plus NaN and the infinities
func Bool() Gen[bool]
func Rune() Gen[rune]
func String() Gen[string]                                 // and StringN, StringOf, StringOfN
func Bytes() Gen[[]byte]                                  // and BytesN
func SliceOf[E any](elem Gen[E]) Gen[[]E]                 // and SliceOfN, SliceOfDistinct, SliceOfNDistinct
func MapOf[K comparable, V any](k Gen[K], v Gen[V]) Gen[map[K]V] // and MapOfN
func Ptr[E any](elem Gen[E], allowNil bool) Gen[*E]
func Permutation[E any](values []E) Gen[[]E]
func SampledFrom[E any](values []E) Gen[E]                // elements
func Any() Gen[any]                                       // term(), bounded
func Just[V any](v V) Gen[V]                              // exactly
func Custom[V any](name string, f func(*T) V) Gen[V]
func Map[A, B any](g Gen[A], f func(A) B) Gen[B]
func Bind[A, B any](g Gen[A], f func(A) Gen[B]) Gen[B]   // ?LET
func Filter[V any](g Gen[V], pred func(V) bool) Gen[V]   // ?SUCHTHAT
func OneOf[V any](gs ...Gen[V]) Gen[V]                   // union
type Weighted[V any] struct{ Weight int; Gen Gen[V] }
func Frequency[V any](ws ...Weighted[V]) Gen[V]          // weighted_union; weight 0 is reachable only by shrinking
func W[V any](weight int, g Gen[V]) Weighted[V]           // a Weighted with the type inferred
func Sized[V any](f func(size int) Gen[V]) Gen[V]        // ?SIZED
func Resize[V any](size int, g Gen[V]) Gen[V]            // resize; fixes size, preserves explicit length bounds
func Lazy[V any](f func() Gen[V]) Gen[V]                 // ?LAZY
func ShrinkTo[V any](g Gen[V], alts ...Gen[V]) Gen[V]    // ?SHRINK
func LetShrink[V any](parts []Gen[V], combine func([]V) V) Gen[V] // ?LETSHRINK
func NoShrink[V any](g Gen[V]) Gen[V]                    // noshrink
func SampleShrink[V any](g Gen[V], seed ...uint64) iter.Seq[V]    // proper_gen:sampleshrink
func Func[A comparable, B any](ret Gen[B]) Gen[*Fn[A, B]] // function/2; call through Fn.Call
func Func2[A, B comparable, C any](ret Gen[C]) Gen[*Fn2[A, B, C]]
func AsAny[V any](g Gen[V]) Gen[any]                     // widen for OneOf over different types
func Make[V any](opts ...MakeOption) Gen[V]              // derived from the type by reflection; pbt struct tags, WithType, WithField
func Recursive[V any](leaf Gen[V], extend func(self Gen[V]) Gen[V]) Gen[V] // bounded recursion
func Bounded[V any](leaf, node Gen[V]) Gen[V]            // one recursion budget per value, shared across types
func NoPanic(f any, opts ...MakeOption) Property           // check_spec, limited to the signature
func BoundedGrowth[V any](g Gen[V]) Gen[V]               // the growth allowance of Make, 8*max(size, 1) units per value
func UnboundedGrowth[V any](g Gen[V]) Gen[V]             // exempts a part from the surrounding allowance
func Time() Gen[time.Time]                               // and TimeRange; leans toward calendar edges and zone transitions
func Duration() Gen[time.Duration]                       // and DurationRange
func FixedZone() Gen[*time.Location]                     // and Zone(names...) for IANA zones
func IPv4() Gen[netip.Addr]                              // and IPv6, Addr, AddrIn(prefixes...), with RFC 6890 blocks
func Prefix() Gen[netip.Prefix]                          // and AddrPort, HardwareAddr
func RuneIn(tables ...*unicode.RangeTable) Gen[rune]     // every range equally likely
func StringMatching(pattern string) Gen[string]          // the whole string matches the regexp
// cmd/pbtgen: go run go.ymotongpoo.com/pbt/cmd/pbtgen -type T1,T2 [-prefix Gen] writes GenT1, GenT2 as source
// from the files go build compiles on the current platform; a name the package already declares is an error

// Properties.
type Property func(*T)
type TB interface { Helper(); Name() string; Logf(string, ...any); Errorf(string, ...any) } // satisfied by *testing.T
func Check(tb TB, prop Property, opts ...Option)
func CheckExists(tb TB, prop Property, opts ...Option)   // ?EXISTS
func CheckFails(tb TB, prop Property, opts ...Option) []Failure // fails/1: the shrunk counterexamples of a property that must fail
type Failure struct { Report string; Messages []string; Signature string; HasSignature bool; Kind FailureKind }
type FailureKind int                                     // FailureAssertion, FailurePanic, FailurePrecondition, FailurePostcondition, FailureCommandPanic, FailureNoInterleaving, FailureDeadline
func ForAll[A any](g Gen[A], body func(*T, A)) Property  // and ForAll2, ForAll3
func Conjunction(subs ...Named) Property                 // conjunction
func Deadline(d time.Duration, prop Property) Property   // ?TIMEOUT, checked after the property returns; Timeout is the deprecated alias
func Recover(f func()) (panicked any)
func Causality(continuations int) Option                 // the command after which a stateful failure became likely; -pbt.causality
func Budget(d time.Duration) Option                      // time budget of the search; -pbt.budget
func ReportJSON(path string) Option                      // one JSON line per run, schema go.ymotongpoo.com/pbt/report/v1; -pbt.json
func Observations(dir string) Option                     // OpenPBTStats records for Tyche, one file per test; -pbt.observe
func CoverageGuided() Option                             // experimental; seeds from testing.Coverage under go test -cover; -pbt.coverage
func Checks(n int) Option                                // numtests
func Seed(seed uint64) Option
func Sizes(start, max int) Option                        // start_size, max_size
func ShrinkTime(d time.Duration) Option
func SearchSteps(n int) Option                           // search_steps
func Setup(f func(t *T) (teardown func())) Option        // ?SETUP
func CheckCoverage() Option                              // checkCoverage
func NoSave() Option
func TestdataDir(dir string) Option
func ReplayFile(path string) Option                      // replay one saved case before searching; the -pbt.replay flag does the same
func NoReplay() Option                                   // skip the cases saved under testdata/pbt
func Verbose() Option                                    // log the rerun command before the first case, the summary of a passing run and every accepted shrink step. -pbt.v
func ReportLimit(chars int) Option                       // characters of one reported value; 2000 by default
func ReportDepth(levels int) Option                      // levels of nested labeled draws a report lists; 3 by default
func MaxFailures(n int) Option                           // distinct failures to collect; -pbt.failures
type HealthCheck uint8                                   // HealthFilter, HealthLarge, HealthSlow, HealthFlaky, HealthShrink, HealthStale, HealthDuplicate
func CheckHealth(checks ...HealthCheck) Option           // warnings become failures; -pbt.checkhealth
func WarnHealth(checks ...HealthCheck) Option            // turns HealthDuplicate on as a warning; -pbt.warnhealth
func IgnoreHealth(checks ...HealthCheck) Option          // hides them; -pbt.ignorehealth
func (t *T) Assume(cond bool)                            // ?IMPLIES
func (t *T) Classify(cond bool, label string)            // classify
func (t *T) Collect(v any)                               // collect
func (t *T) Aggregate(values ...any)                     // aggregate
func (t *T) Measure(name string, v float64)              // measure
func (t *T) Cover(cond bool, pct float64, label string)  // cover
func (t *T) OnFail(f func())                             // ?WHENFAIL
func (t *T) Signature(name string)                       // names the identity of the case's failure
func (t *T) Maximize(name string, utility float64)       // ?MAXIMIZE, one objective per name; Minimize reverses the sign
func (t *T) Size() int
// plus Errorf, Error, Fatalf, Fatal, Fail, FailNow, Failed, Logf, Log, Skip, Skipf, SkipNow, Cleanup

// Stateful testing.
type Var struct{ /* unexported */ }                      // {var, N}; resolved through Env
type Env struct{ /* unexported */ }
func (e Env) Get(v Var) any
func Resolve[T any](env Env, v Var) T
type Command struct {                                    // precondition, the call, next_state, postcondition
	Name string; Args []any                              // the functions close over the model and the system
	Pre  func() bool
	Run  func(env Env) any
	Next func(result Var)                                // symbolic during generation and execution
	Post func(env Env, result any) error
}
type CommandGen = Gen[Command]                           // the type of a command generator
func Commands(init func(), gen func() CommandGen, opts ...StatefulOption) Gen[Program]
func NoCommands() CommandGen                             // ends the sequence
func Length(min, max int) StatefulOption                 // bounds the sequence, or the prefix of a parallel program
func Branches(n, maxLen int) StatefulOption              // shape of a parallel program
func ModelState(f func() any) StatefulOption             // shows the model in the report
func (p Program) RunSequential(t *T)
func ParallelCommands(init func(), gen func() CommandGen, opts ...StatefulOption) Gen[ParallelProgram]
func (p ParallelProgram) RunParallel(t *T)
```

The package `format` returns strings. Its generators are listed in the
package documentation; a few show the naming rule.

```go
package format // go.ymotongpoo.com/pbt/format

func Time(layout string) pbt.Gen[string]                  // what time.Time.Format writes, for Go's layout constants
func RFC3339() pbt.Gen[string]                            // the whole date-time production, leap seconds included
func Email() pbt.Gen[string]                              // the form validators accept
func RFC5321Mailbox() pbt.Gen[string]                     // and RFC5322AddrSpec: the productions a mail parser must accept
func URL() pbt.Gen[string]                                // and RFC3986URI, RFC3986Reference
func JSON() pbt.Gen[string]                               // and IJSON, UUID, SemVer, RFC4180CSV, RFC5646LanguageTag, ...
```

The layer that corresponds to the book's `proper_fsm` in Chapter 11 lives in
the subpackage `fsm`. It tracks the name of the current state, while the
state data lives in the test's variables like the model, and attaches
weights to the transitions listed for each state (`weight/3`). It runs on top
of the `Command` machinery. The program and the statistics label each
command with its source and target state, as `zip(state_names,
command_names)` does.

```go
package fsm // go.ymotongpoo.com/pbt/fsm

type Transition struct {
	Weight int                                            // weight/3; 0 is reachable only by shrinking
	To     string
	Cmd    pbt.CommandGen                                 // precondition/4, next_state_data/5, postcondition/5 on the data
}
func Commands(initial string, init func(), transitions func(state string) []Transition, opts ...pbt.StatefulOption) pbt.Gen[pbt.Program]
func ParallelCommands(initial string, init func(), transitions func(state string) []Transition, opts ...pbt.StatefulOption) pbt.Gen[pbt.ParallelProgram]
```

Run-time options come from the flags `-pbt.checks`, `-pbt.seed`,
`-pbt.startsize`, `-pbt.maxsize`, `-pbt.shrinktime`, `-pbt.searchsteps`,
`-pbt.nosave`, `-pbt.replay`, `-pbt.v`, `-pbt.failures`,
`-pbt.checkhealth`, `-pbt.warnhealth`, `-pbt.ignorehealth`,
`-pbt.causality`, `-pbt.budget`, `-pbt.json`, `-pbt.observe` and
`-pbt.coverage`; options passed to `Check` take precedence. Ten of the
flags also have an environment variable, `PBT_<NAME>` for `-pbt.<name>`:
`PBT_CHECKS`, `PBT_SEED`, `PBT_BUDGET`, `PBT_STARTSIZE`, `PBT_MAXSIZE`,
`PBT_SEARCHSTEPS`, `PBT_SHRINKTIME`, `PBT_FAILURES`, `PBT_NOSAVE` and
`PBT_V`. A variable sets every package of a module, as in
`PBT_CHECKS=1000 go test ./...`, where a `-pbt.*` flag fails in each test
binary that does not link pbt. The precedence is: built-in default, then
environment variable, then flag on the command line, then option. To tell
a flag that someone set from a flag at its default, pbt wraps the values
of the ten flags and records each successful `Set`. It does not call
`flag.Visit`: that function walks the map that `flag.Set` writes for every
flag of the program, so a `Check` would race with a test that sets a flag
of its own. A wrapped value keeps what programs read from a flag value:
`Get`, `IsBoolFlag` for the two boolean flags, and the `Type` that
github.com/spf13/pflag asks for. Package flag names the argument of a flag
in the help text after its type only for its own values, so the usage of
each of the eight wrapped flags that take a value names the argument:
`number`, `size`, `seed` or `duration`. The
book's `rebar3 proper -n`, `-p` and `--start_size` map to `-pbt.checks`,
`go test -run` and `-pbt.startsize`.

Stateful tests use **symbolic variables** (`Var`) because, while the command
sequence is generated, no command has run yet and no result exists. PropEr
lets the model state refer to results as `{var, N}` during generation and
resolves them to real values during execution. Go does the same with a `Var` and an environment `Env` that looks values up
at run time. Commands return results of different types and one generator
yields commands of many kinds, so `Var` carries no type parameter; the
generic `Resolve[T]` performs the typed lookup. `Next` receives the Var
both during generation and during execution, so the model never depends on
real results and shrinking can regenerate the sequence; `Post` receives the
real result and the Env.
The command generator reads the model, so the weights of a
`Frequency` can depend on it. That matches the use of `frequency` inside
PropEr's `command/1`.

Chapter 10 of *PropEr Testing* explains why preconditions must reject
invalid commands during shrinking. In pbt, deleting a command invokes the
generator again for the following commands using the new model state.
`Pre` filters generated candidates, including during shrinking; if the
retry limit is reached, generation ends the sequence or discards the case
when its minimum length has not been reached. `RunSequential` checks `Pre`
again before each call, where a false result fails the case.
`ParallelCommands` also uses `Pre` to drop commands from branch ends until
every interleaving is valid. The bookstore example uses both model-aware
choices and precondition filtering: choosing a known ISBN alone does not
guarantee that a copy is available to borrow.

On failure, the runner prints the executed commands, their results, and
the model state before the failing step. Chapter 9 writes the same by hand
inside `?WHENFAIL`.

The stateful API has no type parameters since v0.3.0. The model and the
system under test live in variables of the test function, the commands are
closures over them, and `init` puts the model in its initial state; pbt
rewinds the model by calling `init` and replaying the `Next` of every
command, which is cheap because programs are short, and which the parallel
check does once per candidate interleaving. The first design passed the
model as a value through `NextState` and threaded its type and the
system's through every command, so every test spelled `Cmd[Model,
*System]`, `Weighted[Command[Model, *System]]` and `fsm.Transition[Name,
Data, *System]`, and needed type aliases to stay readable. Generators keep
their type parameter: a `Draw` that returns a typed value is what keeps
properties free of type assertions, and inference hides the parameter in
nearly every call. Inference does not reach the signature of a function
that returns a command generator, as it does not reach a method that
returns an `iter.Seq[V]`; `CommandGen`, an alias of `Gen[Command]`, is
the name to write there, and it is the same type as the generators that
`Map` and `Frequency` return.

Parallel command testing follows PropEr's `parallel_commands`. The generator
produces a sequential prefix followed by at most three parallel branches, and
the runner executes the branches in goroutines. It then enumerates the
interleavings of the recorded histories to find one that the sequential model
accepts. The check keeps only the order within each branch and ignores the
real-time order between branches, which is what PropEr does as well; it is
therefore weaker than a linearizability check. With at most twelve commands,
brute force is enough.

Targeted PBT in PropEr is simulated annealing over neighborhood functions on
values. In a choice sequence, the neighborhood is a small mutation of the best
sequence so far; the mutator in `internal/fuzz` is the reference for it. The
same search implements existential properties, and pbt shrinks the witness
it finds before it reports it.

## Priorities

| Phase | Contents | Done when |
| --- | --- | --- |
| 0 | Core engine: the choice sequence with labeled spans, ChaCha8 randomness from `math/rand/v2`, the runner (count, size growth, seed), the shrinker (span deletion, zeroing, binary search on single values, redistribution between neighbors, replacement by a descendant span), panic recovery, the minimal counterexample reported as labeled draws, saving to `testdata/pbt/` and automatic replay | rapid's public tests, ported, shrink to counterexamples at least as small |
| 1 | The full generator set (matching PropEr's `proper_types`), function generation, property combinators, statistics output and distribution checks, shrinking control (`ShrinkTo`, `ShrinkToward`, `LetShrink`, `NoShrink`, `SampleShrink`) | Every example and exercise of Chapters 1 to 8 of the book is ported |
| 2 | Sequential stateful testing, symbolic variables, `Setup`, command regeneration and precondition filtering while shrinking, history output, the `fsm` package | The sequential cache of Chapter 9, the bookstore of Chapter 10 and the circuit breaker of Chapter 11 are ported |
| 3 | Parallel command testing (interleaving check), combined with the race detector and `testing/synctest` | The race planted in the cache of Chapter 9 is detected |
| 4 | Targeted PBT, existential properties | The targeted PBT examples in the PropEr documentation are ported (the online edition of the book has no chapter on them) |
| 5 | Generators derived from types (`Make[T]` through reflection, constraints in struct tags, code generation with `go/types` under `go generate`), checking functions against specs | Generators for structs with recursive types are derived automatically |
| 6 | Visualization of shrinking, documentation, performance comparison with rapid | A migration guide with a correspondence table exists |
| 7 | Diagnostics and standard formats: names and lines of unlabeled draws in reports, health checks, several failures per run, several objectives, a shrink pass that switches alternatives, generators of standard library types, `StringMatching`, the package `format`, and a bound on the work of `Make` | Chapter 10 of the guide shows a parser of the standard library departing from its RFC |
| 8 | Ideas from ephyra: causality analysis of stateful failures, failure identities named by the property, stale saved cases and duplicate inputs as health checks, a time budget, JSON reports and OpenPBTStats observations, a coverage-guided search under `go test -cover`, and a guide chapter for coding agents | A bug planted early in a command sequence and detected late is traced to the command that planted it |

Phase 0 uses rapid as the yardstick because the two share a method, so the
difference shows directly in shrinking quality. As of 2026-10-31, Phases 0
to 4 are implemented and tested, including parallel command testing and
targeted search, every chapter of the book is ported under `examples/`,
and Phase 5 exists: the reflection-based `Make[T]` with struct tags and
overrides, the code generator `cmd/pbtgen` built on `go/types`, which writes
the same generators as source and can fill unexported fields, `Recursive`
for bounded recursion, and `NoPanic` as the signature-only form of
`check_spec`. The shrink quality checks of rapid are mirrored in
`parity_test.go`, MIGRATION.md maps rapid's API onto pbt, and the `bench/`
module compares the two with the results in BENCHMARK.md. The Chapter 10
port runs on PostgreSQL as well when `PBT_BOOKSTORE_DSN` is set; that run
found two differences from SQLite, the backslash as the default `LIKE`
escape and the enforced column width, both recorded in the chapter's
README. Visualization stays at the verbose shrink log. As of 2026-11-24,
Phase 7 is implemented for v0.4.0: it adopts the diagnostics and the
generators of standard formats that Hegel offers, and keeps the engine in
pure Go. As of 2026-11-25, Phase 8 is implemented for v0.5.0; the section
"Ideas from ephyra" describes it.

## What Go offers

Go has features that PropEr and QuickCheck lack in this form.

- Generics make generators type-safe. Methods cannot have type parameters, so
  `Map` and `Bind` are top-level functions.
- `iter.Seq` from Go 1.23 suits lazy enumeration of shrink candidates and
  statistics. It would also represent the trees if the design ever moved to
  integrated shrinking.
- ChaCha8 in `math/rand/v2` is seeded, deterministic, and easy to split into
  streams.
- The race detector combines with parallel command testing.
- `testing/synctest`, stable since Go 1.25, runs properties that involve
  timeouts deterministically under virtual time. rapid added `SyncTest` in
  v1.3.0.
- `go/types` with `go generate` can derive generators from type declarations
  as code, type-safely, where PropEr's `proper_typeserver` works at run time.

Supported versions are the latest stable release and the two before it
(decided 2026-10-31). In October 2026 that means Go 1.25, 1.26 and 1.27, and
the `go` directive in `go.mod` is 1.25. The floor rises with every new
release.

## Coverage of the book's problems

The online edition of the book has eleven chapters. Apart from the Elixir
material, its examples and exercises fit the table below. The Go port of
each chapter's examples and exercises lives under `examples/` and serves as
the acceptance test of its phase. Some exercises ask for an explanation
rather than code: Chapter 4 Q1 and Q2, Chapter 5 Q1 to Q3, Chapter 8 Q1 and
Q2, and Chapter 10 Q1, Q2, Q4 and Q5. Their Go answers go in the README of
each chapter.

| Chapter | Examples and exercises | Features needed | How pbt covers them |
| --- | --- | --- | --- |
| 1 | Properties of the cash register `cash/3` (the change adds up; larger denominations come first); a counterexample that crashes | `ForAll`, panic recovery, counterexample output | Phase 0 |
| 2 | `rebar3 proper -n`, `-p`, trying generators in `rebar3 as test shell` | Case count, property selection, sampling a generator | `-pbt.checks`, `go test -run`, `Gen.Example` |
| 3 | A model for `biggest/1`, invariants of `sort`, generalizing `last`, symmetry of encode and decode | Basic generators | Phase 1 |
| 4 | The default generator table, `prop_biggest` (fails on the empty list, then `non_empty`), shrinking `[-1,6,3,1]` to `[0,1]`, `prop_sort`, `prop_last`, exercises Q3 to Q7 (`lists:seq`, `keysort`, fixing the `sets:union` model, `dict:merge`, `word_count`) | Equivalents of PropEr's default generators, `NonEmpty`, `Any` | Phase 1. `term()` maps to an `Any()` over primitive and composite types; the sort examples use typed values such as `[]int` |
| 5 | `collect` and `aggregate` with buckets, `resize`, `?SIZED`, generators as functions, `?LET`, `?SUCHTHAT`, `frequency` (`text_like`), recursion with `?LAZY` (`wordy_string`), deterministic sized recursion, symbolic calls (`dict_symb`), exercises Q4 to Q6 (terminating trees, pairs of timestamps, generating a file handle) | Statistics, size, `Bind`, `Filter`, `Frequency`, `Lazy`, readable counterexamples | Phase 1. Labeled draws in the report replace symbolic calls: the report shows the inputs used to build a value, not only the final value |
| 6 | The CSV round trip, the `"\r\na"` counterexample, the one-column ambiguity (use `Size+1` columns), nested `?LET` sharing a size between header and records, `date()`, example tests next to properties, coverage | Basic features, replay | Phase 1. Example tests are plain `testing` tests in the same file; coverage comes from `go test -cover` |
| 7 | Layered `?LET` (price list, then items and the expected total), `elements(PriceList)`, `?SIZED` recursion, `collect` buckets, negative tests (a result or a specific error), generating duplicates (`vector(length+1, elements)`), the discovery that 92% of the runs had invalid input | `Bind`, statistics, `Cover` | Phase 1. Errors are Go `error` values; `Recover` turns a panic into a value |
| 8 | Re-centering with `?SHRINK` (years to 1970, time-zone minutes to 0, 15, 30, 45), `?LETSHRINK` (tree to subtree, `A ++ B ++ C`, the meal of Q3, independent shrinking in the checkout of Q4), `sampleshrink` | Shrinking control and observation | Phase 1. `ShrinkTo`, `ShrinkToward`, `LetShrink`, `SampleShrink` |
| 9 | The statem callbacks, the cache model, history and state in `?WHENFAIL`, `aggregate(command_names)`, an injected bug, `parallel_commands`, exposing a race with `erlang:yield()`, `+T9` | `Command`, history output, command-name statistics, parallel execution with an interleaving check | Phases 2 and 3. `runtime.Gosched()` together with `-race` |
| 10 | The bookstore on PostgreSQL, ISBN generators, `friendly_unicode`, intent labels through a shim (`new`, `exists`, `avail`), `partial/1`, preconditions that return false so that shrinking works, `--start_size`, where to start and stop the system (Q3), the caveat of using real results in `next_state` (Q4) | Command regeneration and precondition filtering while shrinking, `Setup`, `Var`, `-pbt.startsize` | Phase 2. The shim labels become part of the command name and show up in the statistics |
| 11 | `proper_fsm`: state names, `weight/3`, `precondition/4`, `postcondition/5`, `next_state_data/5`, statistics by `state_names`, `?TRAPEXIT`, the circuit breaker (ok, tripped, blocked) and the model fixes | The `fsm` package | Phase 2 |

Some Erlang-specific constructs take a different form in Go.

- Atoms become string constants or typed constants.
- `term()` becomes an `Any()` with a bounded set of types. Comparison and
  ordering are defined per type in Go, so the examples that use `list(term())`
  use typed values.
- Symbolic calls serve two purposes in the book: readable counterexamples and
  shrinking of the arguments. Labeled draws in the report cover the first;
  the choice sequence itself covers the second.
- `?TRAPEXIT` becomes panic recovery. pbt does not detect leaked goroutines.
- Scheduler perturbation with `+T9` becomes inserted `runtime.Gosched()` calls
  plus `-race`.
- `rebar3 proper` is `go test`. pbt has no scaffolding like
  `rebar3 new proper base`.

The bookstore of Chapter 10 runs on the pure-Go SQLite implementation
[modernc.org/sqlite](https://pkg.go.dev/modernc.org/sqlite), so that
`go test` alone is enough, and on PostgreSQL through the pgx driver when
`PBT_BOOKSTORE_DSN` names a database. Of the bugs the book finds, the `LIKE`
wildcards (`%` and `_`) and the cap on `available` reproduce on SQLite. The
handling of NUL bytes is driver-specific and does not. The README of the
chapter states what reproduces. The circuit breaker of Chapter 11 is a small
implementation in `examples/` that mirrors the API of Klarna's
`circuit_breaker`. It has the three states ok, tripped and blocked, thresholds
for errors and timeouts, and manual block, deblock and reset. Existing Go
libraries assume time-based recovery and have no manual block, so they do not
fit the book's model.

## Repository and module setup

The root module has no external dependencies; the book ports form a separate
module.

```text
go.ymotongpoo.com/pbt        root module, no external dependencies
├── go.mod
├── LICENSE.md               Apache License 2.0
├── fsm/                     the equivalent of proper_fsm (Chapter 11)
├── format/                  strings in the formats that standards define
└── examples/                separate module go.ymotongpoo.com/pbt/examples with the book ports
    └── go.mod
```

The root `go.mod` reads as follows. `go mod init` writes the version of the
local toolchain (1.27.1), so the repository pins the directive at 1.25 by hand.

```text
module go.ymotongpoo.com/pbt

go 1.25
```

For the import path `go.ymotongpoo.com/pbt`, the URL
`https://go.ymotongpoo.com/pbt?go-get=1` must return HTML that contains a
`go-import` meta tag. `go get` and the module proxy (proxy.golang.org) fetch
that URL and clone the repository the tag names. To fetch the subpackage
`go.ymotongpoo.com/pbt/fsm`, the go command requests `/pbt/fsm?go-get=1` and
then `/pbt?go-get=1` to confirm the prefix `go.ymotongpoo.com/pbt`. Every path
under `/pbt` therefore returns the same HTML.

The site is a second Cloudflare Pages project next to www.ymotongpoo.com,
with `go.ymotongpoo.com` as its custom domain. The custom-domain setup creates
the DNS CNAME. The files live in the repository
[github.com/ymotongpoo/go.ymotongpoo.com](https://github.com/ymotongpoo/go.ymotongpoo.com),
which serves every module published under the domain: a list of modules
generates the module pages with their `go-import` tags, the index, the
`llms.txt` of the domain and the `_redirects` and `_headers` rules, and the
documentation that each module renders is copied into `public/guide/<module>/`.
The pbt guide is rendered by `site/` here and copied there; AGENTS.md lists
the steps. The site started as an orphan branch of this repository and moved
out once the guide and the agent files made it larger than a vanity-path
page.

`_redirects` rewrites every path under `/pbt` to the same HTML. Cloudflare
Pages supports status 200 rewrites (proxying) in `_redirects`, and a rule may
contain one splat (`*`).

```text
/pbt    /pbt/index.html 200
/pbt/*  /pbt/index.html 200
```

`pbt/index.html` is shown below. The repository is `github.com/ymotongpoo/pbt`.
The `go-source` tag lets pkg.go.dev link to the source and does not affect
fetching. The page redirects human visitors to pkg.go.dev.

```html
<!DOCTYPE html>
<html lang="ja">
<head>
<meta charset="utf-8">
<meta name="go-import" content="go.ymotongpoo.com/pbt git https://github.com/ymotongpoo/pbt">
<meta name="go-source" content="go.ymotongpoo.com/pbt https://github.com/ymotongpoo/pbt https://github.com/ymotongpoo/pbt/tree/main{/dir} https://github.com/ymotongpoo/pbt/blob/main{/dir}/{file}#L{line}">
<meta http-equiv="refresh" content="0; url=https://pkg.go.dev/go.ymotongpoo.com/pbt">
<title>go.ymotongpoo.com/pbt</title>
</head>
<body><a href="https://pkg.go.dev/go.ymotongpoo.com/pbt">pkg.go.dev/go.ymotongpoo.com/pbt</a></body>
</html>
```

The same meta tag resolves `examples/` as the separate module
`go.ymotongpoo.com/pbt/examples`. The go command looks for `examples/go.mod`
in the repository, and its tags take the form `examples/v0.1.0`.

Verify the setup after publishing, once a tag such as `v0.1.0` exists.
proxy.golang.org fetches a version on first request and caches it, so a
re-pushed tag needs a new version number.

```sh
curl -sL 'https://go.ymotongpoo.com/pbt?go-get=1' | grep go-import
cd "$(mktemp -d)" && go mod init example.com/check && go get go.ymotongpoo.com/pbt@latest
```

pkg.go.dev renders documentation only for modules whose license it
recognizes; Apache License 2.0 qualifies. A major version 2 or later changes
the module path to `go.ymotongpoo.com/pbt/v2`.

## Decisions

The first eight decisions date from 2026-10-31, the next five from
2026-11-24, the next five from 2026-11-25, the next four from 2026-12-04,
the next three from 2026-12-05, the next one from 2026-12-27 and the last
one from 2026-12-30.

| Item | Decision |
| --- | --- |
| Position on Hypothesis | The disagreement is with keeping distribution control from users, not with the engine. Shrinking uses choice sequences; distribution control and distribution checks are design principles |
| `testing.F` | Neither reused nor connected |
| Where failures are saved | `testdata/pbt/<test name>/<hash>`, replayed by every `go test` run |
| Supported versions | The latest stable release and the two before it; Go 1.25 and later at present |
| Name and import path | Package `pbt`, module path `go.ymotongpoo.com/pbt` |
| License | Apache License 2.0 |
| Compatibility layer for rapid | None |
| Acceptance target | Every example and exercise in the book can be ported |
| Placement of standard formats | Generators of standard library types in `pbt`, which `Make` needs; text formats in the subpackage `format` |
| Names of standard formats | A name after a standard covers its production, a plain name gives the common form, and `format.Time` takes Go's layout constants |
| Health checks | Warnings by default; `CheckHealth` and `-pbt.checkhealth` make them failures, `HealthSlow` only when named |
| Several failures | `MaxFailures`, 1 by default |
| Registry data | No tables that follow a registry, such as ISO 3166, ISO 4217, ISO 639 or the lengths of IBANs, in v0.4.0 |
| Shrinkers written by users | Not adopted from ephyra. Choice sequences keep every candidate in the generator's support, so there is nothing for a check of a hand-written shrinker to find |
| Causality analysis | `Causality(n)`, off by default; on the failing case before shrinking, for sequential programs only |
| Coverage | `CoverageGuided` reads `testing.Coverage` under `go test -cover`. No fault localization and no decoding of the files of `runtime/coverage` |
| Output for programs | JSON lines and OpenPBTStats files; no network sink |
| Defaults of the new health checks | `HealthStale` warns by default; `HealthDuplicate` is off until `WarnHealth` or `CheckHealth` names it |
| Report compatibility | Preserve the console failure format and add fields within `report/v1` |
| Stateful failures in JSON | Record the failure and command history as structured fields |
| Saved cases | Report replay outcomes and keep the corpus intact, with no reshrinking |
| Properties that pass without testing the contract | Measure reachability with `Cover`. Test each oracle against a mutant with `CheckFails`, which requires a counterexample, returns its kind, messages and signature, ignores the search flags and saved cases, and marks its reports with `"expect": "failure"` |
| Reviewing a change that still passes | A recipe in the guide with `git`, `jq` and two reports; no command or new report fields until the recipe has been used |
| Go expressions of draws | `go` and `go_reason` on top-level draws in JSON reports, written when `Draw` returns; predeclared scalars and unnamed containers of them; saved files unchanged; no scaffold exporter |
| Discarded replay of a saved case | `HealthStale` reports it; no separate check. `CheckHealth()` without arguments leaves it a warning, and `saved_cases[].stale` stays the comparison of the draws |
| The test deadline | Shrinking and the causality analysis stop at one cap for each run, the deadline of the TB minus `clamp(left / 10, 1s, 10s)`, and the case found so far is saved and reported with a `HealthShrink` note. The search does not end early, the unshrunk case is not saved before the shrink, and `report/v1` gets no field |
| Environment variables | Ten variables, `PBT_<NAME>` for the flags `-pbt.checks`, `-pbt.seed`, `-pbt.budget`, `-pbt.startsize`, `-pbt.maxsize`, `-pbt.searchsteps`, `-pbt.shrinktime`, `-pbt.failures`, `-pbt.nosave` and `-pbt.v`: the flags that fit a setting for a whole module. `-pbt.replay`, `-pbt.json`, `-pbt.observe`, `-pbt.coverage`, `-pbt.causality` and the health flags have none. pbt reads the variables when `Check` builds its configuration and never at initialization, because `go test` records for its cache only the variables that a test reads after the tests start. Built-in default, then variable, then flag on the command line, then option; a flag on the command line wins also with its default value. The value of each of the ten flags records that someone set the flag; pbt does not call `flag.Visit`, which races with a concurrent `flag.Set`. A value that does not parse fails the `Check`, also when a flag or an option overrides the setting; a value that parses and breaks a rule of its setting fails as the flag does. `CheckFails` ignores the variables of the search flags that it ignores |

Two items from the review before v0.1.0 stay open.

- A user-defined neighborhood for the targeted search, PropEr's `?USERNF`.
  The search mutates the choice sequence, and a neighborhood function works
  on values. Applying one needs a way back from the new value into choices,
  a record of which choices produced which value, which the engine does not
  keep. Until that design exists, `Maximize` and `Minimize` steer the search
  through the utility alone.
- A typed symbolic variable, `Ref[T]`, for stateful tests. `Var` carries no
  type because one generator yields commands of many kinds and the model
  stores their results side by side; `Resolve[T]` performs the typed lookup
  at execution time. A typed variable would move that check to compile time
  at the cost of a type parameter on every command that stores a result,
  and the book's examples do not need it.

The next document is the Phase 0 specification. It covers:

- the representation of the choice sequence,
- the span model,
- the order of the shrink passes and their stopping conditions,
- the file format under `testdata/pbt/`.
