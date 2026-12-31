# Testing a project with an agent
<!-- summary: A workflow for coding agents: derive properties from the project's contract, choose an oracle, consider eight laws at boundaries, build generators, inspect distributions, catch planted bugs with CheckFails, run longer searches, replay and triage failures, report bugs with evidence, and review changes that still pass. -->

Start with a small set of properties whose failures would matter to the project. Keep each property, its source of expected behaviour, and its results together. A useful result is a reproducible disagreement with the project's contract, supported by a test that preserves the evidence.

## Establish the contract

Read the documentation, public types, existing tests and fixtures for the code under test. Look for standards that the project promises to follow. These sources define valid inputs, allowed errors and expected results. Record disagreements between them before choosing an oracle.

Basic rules can also supply properties: valid requests should not panic, stored data should not disappear, and operations should finish. State the limits of each rule. For example, a documented panic on invalid input does not violate a promise about valid input.

Choose a few places where a bug would cause the most harm. For each, write down the input domain, the expected result, and the source that requires it. Quote the relevant sentence when one exists. If the contract remains ambiguous, identify the missing decision instead of inventing a requirement.

## Choose an oracle

An oracle decides whether the observed result is correct. Start with an inexpensive one, then add an independent check where it would catch a different kind of error.

| Oracle, roughly by effort | Property and pbt tools |
| --- | --- |
| No panic | Use [NoPanic](04-properties.md#panics) to generate function arguments from types, or call the function inside `Check`; a panic fails the case. |
| Round trip | Generate a value with `ForAll` or `Draw`, encode it, decode it, and compare with `Fatalf`. Account for documented normalization. See [generators](01-generators.md) and [formats](10-formats.md). |
| [Allowed set](#check-an-allowed-set) | Have the model return all outcomes that the contract permits for the input. Cite the clause that permits each one. Use `slices.ContainsFunc` to accept any match. [RunParallel](06-parallel.md#what-the-check-means) accepts a run if some interleaving of the branches satisfies all postconditions. |
| Reference model | Keep a small model of expected state and compare operations through [Commands and postconditions](05-stateful.md). Reset the system for each case. |
| Invariants after every step | Check conservation, ordering or ownership in each command's `Post`. Remember that `Post` sees the model before `Next`. |
| Metamorphic check | Draw one input, transform it, and compare the related results in one property. For example, a documented order-independent operation should survive a permutation. |
| Differential check | Send the same drawn input to two independent implementations and compare results with `Fatalf`. First establish that their contracts agree on that input domain. |

For a possible hang, set `go test -timeout`. The [Deadline combinator](04-properties.md#combining-properties) checks elapsed time only after the call returns. A difference between two implementations is evidence to investigate, not proof that either particular implementation is wrong.

### Check an allowed set

When the contract allows several outcomes, never require just the one that the current implementation produces. Suppose `notify(a, b)` must notify two distinct recipients exactly once each, in either order. It returns the recipient IDs in delivery order.

The clause “in either order” permits both `[a, b]` and `[b, a]`. This sequential test follows the [TanStack Oracles example](https://github.com/TanStack/oracles/blob/442421d/packages/oracles/docs/model-styles.md#6-an-allowed-set-of-outcomes). It compares the whole delivery log with each candidate to catch missing or extra notifications.

<!-- snippet: agents_test.go#allowed-set -->

## Consider laws at boundaries

Start with a boundary that the code crosses, such as a call to a storage service. Which results must agree across that boundary? Which effects can the caller observe if the call fails?

The questions below draw on [TanStack Oracles](https://github.com/TanStack/oracles/blob/442421d/packages/oracles/docs/guide.md#reusable-boundary-laws). Use them to find properties that the contract supports. If a law does not apply, record why. For example, a queue may promise to return the oldest item without limiting the number of reads.

| Law | Question about the contract | How to test it in Go |
| --- | --- | --- |
| Representation symmetry | Do equivalent spellings give the same result or the same documented error? | Use `Map` to build both forms from one value. Compare the results. See [numbers with and without spaces](https://github.com/ymotongpoo/pbt/blob/v0.8.5/examples/discovery/ch04/book_test.go#L14-L53). |
| Name invariance | Does the contract give a key any meaning beyond its identity? | If the caller can rename it, use `SampledFrom` to pick an unused key. Replace every occurrence and compare the results after accounting for the rename. |
| Local and remote agreement | Does the receiver recover the meaning of the value that the sender supplied? | Generate the sender's type with `Make` or `pbtgen`. Use the actual encoder and the receiver's decoder. Allow for [documented normalization](https://github.com/ymotongpoo/pbt/blob/v0.8.5/examples/discovery/ch06/ch06_test.go#L157-L180). |
| [Partial-construction cleanup](#clean-up-after-a-failed-open) | Which error must the caller see if setup fails? Who releases each resource? | Draw the failing step with `IntRange`. Make releases fail too. Check the original error and count releases per resource. |
| Transitions at a blocking point | What must a call return if the caller cancels it while it waits? | Hold the call with a channel. Draw an event such as cancellation or expiry. Apply it, release the call and check the result. Use `testing/synctest` for timeouts. `ParallelCommands` alone can miss [the order between branches](https://github.com/ymotongpoo/pbt/blob/v0.8.5/examples/discovery/ch16/ch16_test.go#L533-L577). |
| [Real-provider conformance](#compare-a-fake-with-a-real-file-system) | Does the fake agree with the dependency on the operations that the test uses? | Draw one program with `Commands`. Run it on each system from the same initial state. Compare what the caller sees. |
| Minimal ambiguity | Can the classifier distinguish the smallest valid inputs for each branch? | Use `OneOf` with one generator per branch. Omit redundant hints. [Call `Cover` for every branch on every case and enable `CheckCoverage`](https://github.com/ymotongpoo/pbt/blob/v0.8.5/examples/discovery/ch18/ch18_test.go#L150-L164). |
| [Value and work](#count-fetches-as-well-as-checking-values) | Does the contract limit the work needed to return the result? | Check the value and count operations in a fake. `Deadline` measures elapsed time. |

For example, a lookup may accept either an ID or a name. If `"0"` is a valid name, try `{"name":"0"}` and `{"id":"0"}`. A separate `kind` field could hide a bug that treats every numeric string as an ID.

The three properties below take the code under test as an argument. The complete tests in `docs/guide/snippets/laws_test.go` also run each property against a planted bug. The report excerpts use `Seed(1)`.

### Clean up after a failed open

`openFiles` opens four files in order. If an open fails, it must close each of the earlier files exactly once. The caller must receive the open error even if a close fails. The fake makes every close fail so that the test exercises both obligations together.

<!-- snippet: laws_test.go#partial-cleanup -->

In `TestPartialCleanupReport`, the cleanup loop stops at the first close error. When the third open fails, the loop leaves the second file open.

```text
[pbt] fail at (IntRange(0, 3)) = 2
[pbt] error: opened [1 1 0 0], closed [1 0 0 0], want [1 1 0 0]
```

### Compare a fake with a real file system

The test needs only two operations on files named `a` and `b`. A write replaces the contents. A read distinguishes an empty file from a missing file. The commands in `fileHarness` use its current store and record each read in `h.reads`.

Draw the program once. Switch stores and reset the observations before the second run. Each case starts with a fresh directory and a fresh fake, including during shrinking.

<!-- snippet: laws_test.go#provider -->

In `TestFileAgreementReport`, the fake appends to an existing file. Writing an empty string leaves the old contents in the fake.

```text
[pbt] ops (Commands) = Program{
[pbt]     var1 = write("b", "x")
[pbt]     var2 = write("b", "")
[pbt]     var3 = read("b")
[pbt]   }
[pbt] error: disk [""], fake ["x"]
```

### Count fetches as well as checking values

`lookupBatch` must return one value per key in input order, including repeats. It also promises at most one fetch per distinct key in a batch. Draw keys from a small range to get repeats.

<!-- snippet: laws_test.go#value-work -->

In `TestBatchLookupReport`, the implementation fetches the value again each time a key repeats. The value check passes.

```text
[pbt] keys (SliceOfN(IntRange(0, 3), 0, 12)) = []int{0, 0}
[pbt] error: fetch(0) ran 2 times, want at most 1 for result [17 17]
```

## Build inputs that exercise the contract

Prefer [generators that construct valid inputs](01-generators.md) over a broad generator followed by `Filter` or `Assume`. Use `Bind` for dependent fields and `Frequency` for the mix of alternatives. Include boundaries from existing tests and fixtures alongside generated values. Keep invalid-input properties separate so that their expected errors remain explicit.

Use the [format package](10-formats.md) for standard text inputs. Check whether the project accepts the full standard grammar or only its common form. Use [Make or pbtgen](09-types.md) for Go types, with field overrides for constraints that types cannot express.

Generate [command sequences](05-stateful.md) for stateful code. Independent calls rarely reach states such as expired leases or a closed queue with pending work. Change the model only in `init` and `Next`; let the generator and checks read it. Reset external state, clocks and resources for every execution, including shrinking and diagnostic replays.

If a property needs a particular state in every case, [start each program with fixed commands](05-stateful.md#reaching-a-state-with-fixed-commands). Set the minimum `Length` to cover those commands, then generate the remaining operations. Keep a separate property that explores how the system reaches that state.

Measure the distribution with [Classify, Cover and CheckCoverage](02-distribution.md). Label important operations and boundary cases. Require a minimum share when missing that class would invalidate the experiment. Inspect health warnings before increasing the number of checks. Enable `WarnHealth(HealthDuplicate)` when repeated choices would waste a large search.

## Check that the property can fail

Before trusting a pass, plant a bug and confirm that the property fails for the expected reason. Pass the implementation as a parameter, as [`queueProperty(newQueue)`](05-stateful.md#reading-a-failure) does. Keep the bug in test code. The leaky queue is a mutant that wraps the real queue and changes only how it closes a ticket. Try at least one mutant per oracle. A passing property is weak evidence until you show that its oracle can catch a bug.

Keep the check in the suite with [`CheckFails`](04-properties.md#expecting-a-failure). It fails the test when no case fails. Otherwise it returns the shrunk counterexamples and reports no error for them. It saves nothing under `testdata/pbt`, and it ignores `-pbt.seed` and the other search flags, and their environment variables. These settings for the whole suite therefore do not change the cases that `CheckFails` generates. A shorter shrink time can still change the counterexample that it returns.

Any failing case meets the expectation of `CheckFails`, including a panic in the mutant or in the test code. Check the `Kind` of the failure and its messages, so that the test passes only for the cause that you planted. For the leaky queue, that cause is the postcondition of `open`:

<!-- snippet: agents_test.go#check-mutant -->

Test both sides of an oracle that allows several outcomes. For the [notification property](#check-an-allowed-set), a mutant that reverses the delivery order must pass, because the contract allows either order. A mutant that notifies `a` twice and skips `b` must fail. A property that required `[a, b]` would reject the first mutant. A property that only counted the notifications would accept the second. `Check` runs the mutants that must pass, and `CheckFails` runs the duplicate:

<!-- snippet: agents_test.go#allowed-set-mutants -->

If an assertion runs only when a condition holds, record that condition with `Cover` before the branch, on every case. Set a positive minimum share and enable `CheckCoverage` so that a run fails if the assertion never runs. See [Checking coverage](02-distribution.md#checking-coverage). A coverage shortfall is an error of the run and not a counterexample, so [`CheckFails` rejects it](04-properties.md#when-no-case-fails). Keep a test that asserts on a shortfall apart from the tests of planted bugs.

Keep the oracle independent. Computing the expected value with the same algorithm can repeat the implementation's mistakes. Use one of the independent checks in [Choose an oracle](#choose-an-oracle).

## Run in stages

First compile and run the affected package with the default 100 checks. Inspect the statistics and any warnings. Then increase the case count and try several recorded seeds. The following commands assume a property named `TestQueue` in the current package:

```sh
go test -count=1 -run '^TestQueue$' -pbt.v
go test -count=1 -run '^TestQueue$' -pbt.checks=10000 -pbt.seed=1
go test -count=1 -run '^TestQueue$' -pbt.checks=10000 -pbt.seed=2
go test -count=1 -run '^TestQueue$' -pbt.checks=1000000 -pbt.budget=30s -pbt.seed=3
```

[Budget](04-properties.md#time-budgets) caps search time, while the case limit can end it earlier. For targeted properties, increase `-pbt.searchsteps`. Neither setting interrupts a blocked call.

Use `-pbt.failures=3` to collect several causes in one run. Assign stable [Signature names](03-shrinking.md#the-failure-stays-the-same) when causes share an assertion site. Read `failures[].messages`, `failures[].stateful` and `saved_cases` from `-pbt.json=runs.jsonl`. These fields give you the assertions' messages, command history and replay outcomes without parsing the console. Use `-pbt.observe=observations` for [OpenPBTStats records that Tyche reads](04-properties.md#machine-readable-output).

Try [CoverageGuided](08-targeted.md#searching-with-code-coverage) when nested comparisons make random progress difficult:

```sh
go test -count=1 -run '^TestQueue$' -cover -coverpkg=./... -pbt.coverage -pbt.checks=10000
```

Select the packages under test with `-coverpkg`. Run the property alone and avoid parallel tests because coverage counters belong to the whole process. Coverage guidance does not supply an oracle; the property still needs assertions.

## Investigate a failure

Read `failures[].messages` and `failures[].stateful` in the JSON report to find what failed and which commands ran. Keep the saved case under `testdata/pbt` and run `failures[].reproduce`. Use `-pbt.replay=FILE` to replay a particular saved case. Record the Go, pbt and project versions because generator changes can change the meaning of saved choices.

After a fix, find the file in `saved_cases` and confirm that its `status` is `passes`. Check `stale` as well. If it is true, the replay's draws differ from the saved comments. Recover the original input and test it explicitly before counting the replay as evidence of the fix.

Add the minimal input to an ordinary regression test when that makes the defect easier to inspect. Move the property's assertions into a helper that takes `pbt.TB`. `*pbt.T` and `*testing.T` both satisfy that interface, so the property and a test that holds the input as a literal call the same oracle:

<!-- snippet: agents_test.go#shared-oracle -->

Copy the literal from `failures[].draws[].go` in the JSON report of the run that first found the failure. Confirm that the regression test fails against the unchanged code. The suite keeps that check against a reverse with an off-by-one loop. `CheckFails` runs the property. The regression test calls the helper directly, without a property run, so the suite passes it a recorder that implements `pbt.TB`. Both must report the same message:

<!-- snippet: agents_test.go#shared-oracle-mutant -->

The suite also runs that property with `ReportJSON`. The report of a `CheckFails` call has `"expect": "failure"`, and its `failures` hold the same draws as a report of `Check`:

<!-- snippet: agents_test.go#draw-go-expression -->

The report holds this draw:

```json
{"label":"xs","generator":"SliceOf(Int())","value":"[]int{1}","depth":0,"go":"[]int{1}","go_reason":""}
```

`go` is a typed expression of the value that the property received, such as `int8(-3)` where the text report prints `-3`. pbt writes it when `Draw` returns, so it keeps the drawn order even if the property sorts the slice in place, and the report limit does not cut it. When `go` is null, `go_reason` says why: a nested draw, a named type, a non-finite float or another cause listed under [Machine-readable output](04-properties.md#machine-readable-output). Write such a value by hand, starting from `value`. A report from a later replay holds the replayed value, which differs from the original input after a generator change.

`pbt.TB` includes only `Helper`, `Name`, `Logf` and `Errorf`, so a recorder stays small. A helper that takes it reports a failure with `t.Errorf` and then returns. The return leaves only the helper; the property or test continues after the call. Make the call the last statement, or return a `bool` that the caller checks. When the helper needs `Fatalf` or `Cleanup`, declare a small interface instead. A recorder for that helper must implement the extra methods too.

<!-- snippet: agents_test.go#fatal-helper -->

The pattern needs an oracle that depends only on the drawn input. It does not fit a property whose later draws depend on the state of the system under test, such as a property that draws one of the IDs the system returned, or a stateful test. Keep such a failure as its saved case and replay it, and write a regression test of the failing scenario by hand.

Keep the literal test even when `saved_cases[].stale` is `false`. `HealthStale` compares the rendered draw comments of the saved file with the draws of the replay. pbt truncates each comment at 2,000 bytes, and the check skips draws whose rendering is unstable: pointers, functions, channels, custom formatters, NaN map keys and containers nested 100 levels deep. After a generator changes, the replay can test another input while `stale` stays `false`, because the difference is past the truncation or in a skipped draw. A literal does not depend on the generators, so it keeps testing the original input.

For a sequential stateful failure, [Causality](05-stateful.md#finding-the-step-that-caused-a-failure) can suggest an earlier command that made the failure likely. Its sampled rates guide investigation; they do not establish the cause by themselves.

| Verdict | Signs | Next action |
| --- | --- | --- |
| Real bug | A valid input produces a result that contradicts the recorded contract. | Preserve the reproducer and report the mismatch. Fix the implementation only within the requested scope. |
| Test bug | The generator violates a precondition, the model leaks state, or the comparison assumes an undocumented rule. | Correct that specific mistake, record the reason, and rerun the affected properties. |
| Intended behaviour | Documentation or an existing test explicitly permits this result. | Adjust the expectation to the contract and keep a test of the documented behaviour. |
| Environment | The result depends on a clock, platform, service, missing tool or resource limit. | Record the dependency, control it where possible, and rerun before assigning the defect to the library. |

Check related existing findings and issues to avoid reporting the same cause twice. Preserve the original observation when a controlled rerun behaves differently. State what remains uncertain.

## Extend a passing test

A passing run covers the generated cases and the assertions that ran. Use its evidence to choose the next change:

- Inspect labels and command statistics for missing shapes or states. Change weights or add a generator branch, then measure again.
- Inspect code coverage with `go test -cover -coverprofile=coverage.out`, then `go tool cover -func=coverage.out`. Trace uncovered paths back to missing inputs or operations.
- Add a new oracle on the same code. A round trip can pass while both directions share a bug; an independent model may reveal it.
- Count what `Assume`, `Filter` and explicit exclusions remove. Check whether an exclusion hides the cases that matter.
- Raise `-pbt.maxsize` for longer inputs or programs, while watching generation cost. Try another seed and record the result.
- Move to another part of the project when further changes no longer improve the tested inputs or assertions.

## Preserve the evidence

Never weaken or delete a property to make a failure disappear. Correct a mistaken oracle only with evidence from the contract. Never delete a saved case to make a run pass. Do not change the code under test until a failing test demonstrates the defect.

A bug report includes the tested versions, minimal input, exact commands, expected result and actual result. Include the documentation sentence that requires the expected behaviour. If a type or standard supplies the rule, identify that source instead. Report how many cases ran, which properties failed, the triage verdict, and any untested scope. Keep the reproducer with the report so that another person can check the finding.

## Review a change that still passes

A change can pass every test and still test less. It can delete a saved case, or narrow a generator so that some inputs no longer occur. The reports of pbt and the files under `testdata/pbt` show some of these changes. Review them in a separate job, and keep the usual run with random seeds.

This review cannot show a weaker oracle. A deleted or weakened assertion leaves the report unchanged. Check the oracle with a mutant, as in [Check that the property can fail](#check-that-the-property-can-fail). The review also misses inputs that no label, class or `Cover` describes. Check a share that the property must reach with `Cover` and `CheckCoverage`.

Run the commands from the module root. `BASE` is the branch that the change merges into, and the commands start from the merge base of `BASE` and `HEAD`. First, list the saved cases that the change deletes or renames. This step needs no test run. The `:(glob)` prefix makes `**` match the `testdata/pbt` of the root package too.

```sh
base=$(git merge-base BASE HEAD)
git diff --diff-filter=DR --name-status "$base" HEAD -- ':(glob)**/testdata/pbt/**'
```

Next, run each package whose test binary links pbt, and write one report per package. A test binary that does not link pbt rejects the `-pbt.*` flags, so `go test ./...` with these flags fails in a module that has other tests. A run that needs no report per package can set the whole module with the [environment variables](04-properties.md#environment-variables) instead, as in `PBT_SEED=1 PBT_NOSAVE=true go test ./...`. `go test` runs each test binary in its package directory, so give `-pbt.json` an absolute path.

If `go list` fails, `pbt_packages` discards its partial output and returns its status, so a package that does not load stops the step. A pipeline into `awk` would return the status of `awk` and run no package, or only the packages that `go list` printed before it failed. The loops assign the list to a variable before they use it, because a loop over `$(...)` ignores the status of the command inside, even under `set -e` and `pipefail`. `pbt_packages` also fails when no test binary links pbt. A failing `go test` prints a line and does not stop `run_reports`, because the report records a failing property; a package that does not build leaves no report.

```sh
pbt_packages() {
  deps=$(go list -test -f '{{.ImportPath}} {{join .Deps " "}}' ./...) || return
  pkgs=$(printf '%s\n' "$deps" |
    awk '$1 ~ /\.test$/ && / go\.ymotongpoo\.com\/pbt( |$)/ { sub(/\.test$/, "", $1); print $1 }') || return
  [ -n "$pkgs" ] || { echo "no test binary links pbt" >&2; return 1; }
  printf '%s\n' "$pkgs"
}
run_reports() { # usage: run_reports DIR
  pkgs=$(pbt_packages) || return
  mkdir -p "$1" || return
  printf '%s\n' "$pkgs" | while read -r pkg; do
    go test -count=1 "$pkg" -pbt.nosave -pbt.seed=1 -pbt.json="$1/$(echo "$pkg" | tr / _).jsonl" ||
      echo "$pkg: go test failed" >&2
  done
}
reports=$(mktemp -d)
run_reports "$reports/head"
```

List the saved cases that no longer test their input. A `discarded` case was skipped by `Assume`, `Skip` or a generator. `HealthStale` warns about it, but `go test` without `-v` or `-json` does not print the log of a passing test, so read the status from the report. A `stale` case replays draws that differ from the saved comments. An `invalid` file could not be read or decoded.

```sh
jq -r '.test as $t | .saved_cases[]
  | select(.stale or (.status != "passes" and .status != "fails"))
  | "\($t): \(.path): \(.status)\(if .stale then ", stale" else "" end)\(if .error != "" then ": " + .error else "" end)"' \
  "$reports"/head/*.jsonl
```

Then list the files under `testdata/pbt` that no report lists. A renamed or deleted test leaves its directory behind, and no run replays the files in it. The paths in `saved_cases` are relative to the package directory, so compare them package by package. The list also contains the files of a test that did not run, or that uses `NoReplay` or `TestdataDir`.

```sh
pkgs=$(pbt_packages) && printf '%s\n' "$pkgs" | while read -r pkg; do
  dir=$(go list -f '{{.Dir}}' "$pkg")
  [ -d "$dir/testdata/pbt" ] || continue
  (cd "$dir" && find testdata/pbt -type f | sort) > "$reports/files"
  jq -r '.saved_cases[].path' "$reports/head/$(echo "$pkg" | tr / _).jsonl" | sort -u > "$reports/listed"
  comm -23 "$reports/files" "$reports/listed" | sed "s|^|$pkg: not replayed: |"
done
```

These three steps do not depend on the seed. The last step compares the reports of the merge base with the reports of the change. Save this program as `pbt-compare.jq` in the module root:

```jq
def expected: .expect == "failure";
def by_test: map(select(expected | not)) | group_by(.test) | map({key: .[0].test, value: .}) | from_entries;
def compare($t; $x; $y):
  (($x.saved_cases[] | select(.status == "passes") | .path) as $p
    | ($y.saved_cases | map(select(.path == $p)) | first) as $now
    | if $now == null then "\($t): saved case \($p) is no longer replayed"
      elif $now.status != "passes" then "\($t): saved case \($p) now \($now.status)"
      else empty end),
  (if $x.status != "passed" or $y.status != "passed" then
     if $x.status != $y.status then "\($t): status \($x.status) -> \($y.status)" else empty end
   else
     [if $x.seed != $y.seed then "seed \($x.seed) -> \($y.seed)" else empty end,
      if $x.statistics.cases != $y.statistics.cases
      then "cases \($x.statistics.cases) -> \($y.statistics.cases)" else empty end,
      if $x.budget_exhausted or $y.budget_exhausted then "budget exhausted" else empty end,
      if ($x.objectives + $y.objectives | length) > 0 then "targeted search" else empty end] as $why
     | if $why != [] then "\($t): statistics not compared (\($why | join(", ")))"
       else
         ($x.statistics.labels | to_entries[] | select($y.statistics.labels[.key] == null)
           | "\($t): label \(.key | @json) not seen (base: \(.value))"),
         ($x.statistics.classes | to_entries[] | select($y.statistics.classes[.key] == null)
           | "\($t): class \(.key | @json) not seen (base: \(.value))"),
         (select($x.discards == 0 and $y.discards > 0) | "\($t): \($y.discards) discards (base: 0)"),
         ($y.statistics.covers | to_entries[]
           | select(.value.verdict == "unmet" and $x.statistics.covers[.key].verdict != "unmet")
           | "\($t): Cover \(.key | @json) unmet with \(.value.hits) hits (base: \($x.statistics.covers[.key].verdict // "absent"))"),
         (($y.health | map(.kind)) - ($x.health | map(.kind)) - ["HealthSlow"] | unique[]
           | "\($t): new \(.) note")
       end
   end);
($base | by_test) as $b | ($head | by_test) as $h
| ($base | map(.test) | unique)[] as $t
| ($b[$t] // [] | length) as $n
| ($h[$t] // [] | length) as $m
| if ($head | any(.test == $t) | not) then "\($t): not run in head"
  elif $m != $n then "\($t): \($n) reports in base, \($m) in head; not compared"
  else range($n) as $i
    | compare(if $n > 1 then "\($t)#\($i + 1)" else $t end; $b[$t][$i]; $h[$t][$i])
  end
```

Then run the merge base in a detached worktree with the same seed and flags, and compare the reports package by package. `base_reports` removes the worktree even when the run fails, and the comparison does not start after a failure:

```sh
base_reports() {
  prefix=$(git rev-parse --show-prefix) || return
  git worktree add --detach "$reports/base-tree" "$base" || return
  base_status=0
  (cd "$reports/base-tree/$prefix" && run_reports "$reports/base") || base_status=$?
  git worktree remove --force "$reports/base-tree" || return
  return "$base_status"
}
base_reports && for f in "$reports"/base/*.jsonl; do
  head="$reports/head/$(basename "$f")"
  if [ -f "$head" ]; then
    jq -n -r --slurpfile base "$f" --slurpfile head "$head" -f pbt-compare.jq
  else
    echo "$(basename "$f" .jsonl): no report in head"
  fi
done
```

The program matches reports by test name. When several `Check` calls share a name, it matches them in order and numbers them, as in `TestQueue#2`; when the base and the change have a different number of them, it does not compare them. A saved case that is no longer replayed, or that no longer passes, is a fact for any seed. The other lines need two passing reports with the same seed and the same number of cases, not ended by `Budget` and not from a targeted search. Otherwise the program says which of these differ. A report that fails in both runs is not compared.

The program leaves out every report with `"expect": "failure"` before it groups the reports by test name. A `CheckFails` call has the status `failed` when it works, so its report must not look like a regression, and it must not shift the numbers of the other reports of its test. A report without the field counts as a report of `Check`. Reports from pbt v0.8.5 and earlier and planted bugs that run through a recorder are in this group, and the program compares them as before. A `CheckFails` call that no longer finds its bug fails its test, and `run_reports` prints the `go test failed` line of the package. When a change moves a planted bug from a recorder to `CheckFails`, the test has fewer unmarked reports in the head. The program then prints the two counts and compares none of the reports of that test. For a test that has only marked reports, the program checks one thing: a test that ran in the base and writes no report in the head is `not run in head`.

Treat the other lines as observations, not verdicts. Each one can appear when behaviour did not change. An edit that changes how many random values a case uses, such as a new draw or a `Filter`, pairs the cases of the two runs differently. An edit that keeps the distribution, such as reordering the alternatives of `OneOf`, still changes the values that the same choices produce. Check each observation against the diff. The program does not report changes in counts, because two runs of 100 cases cannot separate a real drop from chance; use `Cover` with `CheckCoverage` for a share that matters. It does not report a removed `Cover`, because a `Cover` that only some cases reach is missing from a run where no case reaches it; read the diff of the test instead. Leave out properties that use `CoverageGuided` and labels computed from a parallel execution, because they vary under the same seed.

In the following example, the change renames `TestOld`, deletes a saved case of `TestGone`, adds `t.Assume(n < 500)` to `TestHalf` above its saved input `n = 900`, and changes the generator of `TestSum` from `IntRange(-100, 100)` to `IntRange(0, 100)`. The four steps print the lines below. The file names and the counts depend on the module and the seed.

```text
D	sub/testdata/pbt/TestGone/4b0c8b18a092bd302b33376d232f9077
TestHalf: testdata/pbt/TestHalf/d9f939e9005cceef131e3ca853332d89: discarded
example.com/demo: not replayed: testdata/pbt/TestOld/5482aeba1b9f728171bfffca4c14fdd7
TestOld: not run in head
TestSum: label "negative" not seen (base: 84)
TestGone: saved case testdata/pbt/TestGone/4b0c8b18a092bd302b33376d232f9077 is no longer replayed
TestHalf: saved case testdata/pbt/TestHalf/d9f939e9005cceef131e3ca853332d89 now discarded
TestHalf: 7 discards (base: 0)
TestHalf: new HealthStale note
```

Here the label `negative` disappears because the generator no longer produces negative numbers. The diff confirms it. Ask whether the narrower input still tests the contract.
