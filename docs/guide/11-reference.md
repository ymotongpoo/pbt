# Where to go next
<!-- summary: The examples that port the PropEr Testing book, the practical examples, the examples of the book on discovering properties, the migration guide for rapid users, the reference material and the flags for search, diagnostics and machine-readable output at a glance. -->

## The examples

The `examples` module of the repository ports every chapter of the book [PropEr Testing](https://propertesting.com/) by Fred Hebert to Go. The book is the best long-form introduction to the way of thinking behind pbt, and the ports show how each of its Erlang examples reads in Go.

| Book chapter | Package | Shows |
| --- | --- | --- |
| 1 to 4 | `ch01cash`, `ch04stateless` | first properties, modeling, the exercises on lists |
| 5 | `ch05generators` | custom generators, `Collect` and `Aggregate`, recursive and `Sized` generators |
| 6 | `ch06birthday` | a CSV round trip, templates, example tests next to properties |
| 7 | `ch07checkout` | layered `Bind`, negative tests, discovering a specification bug |
| 8 | `ch08shrinking` | `ShrinkTo`, `LetShrink`, `SampleShrink` |
| 9 | `ch09cache` | a sequential and a parallel stateful test of a cache |
| 10 | `ch10bookstore` | a stateful test against a database, with SQLite and PostgreSQL |
| 11 | `ch11breaker` | a state machine with the `fsm` package |

Each package has a README that answers the exercises of its chapter. Run them with `go test ./...` inside `examples`.

## Practical examples

The `examples/practical` directory tests small but realistic systems the way a project would: through their public API, against a model, with a planted bug whose report the tests check. The examples build on chapters 5 to 7.

| Package | System | Shows |
| --- | --- | --- |
| `httpapi` | a REST API with optimistic concurrency, served by `httptest` | server-assigned ids as `Var`s, status codes as postconditions, a parallel run against a server that allocates ids outside its lock |
| `jobqueue` | a worker queue with leases, a visibility timeout and dead letters | a fake clock advanced by a command, stale leases kept in the model, an ack that does not check its lease, `Causality` on a handoff between two workers |
| `ratelimit` | a sliding-window limiter per client | the rule "at most N requests in any window" as the model, a sweep that forgets clients too early, a budgeted run whose `ReportJSON` and `Observations` files a test reads the way a CI job would |
| `sessions` | a session store with expiry, refresh and logout | the `fsm` package with state data and a clock, time as a transition split by where it leads |
| `ledger` | transfers between accounts | a model next to an audit that checks only the invariants, an overdraft race caught in parallel, `Signature` and `MaxFailures` reporting two causes of the audit apart |

Run `go test -v -run Caught ./practical/...` inside `examples` to read the reports of the planted bugs. The README of the directory describes the patterns the examples share.

## The examples of the discovery guide

The directory [examples/discovery](https://github.com/ymotongpoo/pbt/tree/main/examples/discovery) holds a Go port of the examples of the Japanese book 『プロパティはどう思いつくのか　プロパティベーステスト発見ガイド』 (work in progress) by Yoshi Yamaguchi, whose own listings use fast-check. Where the guide explains what each function of pbt does, the book is about finding the properties to write: it derives them from a specification, chapter by chapter, from example tests and algebraic laws to state machines, concurrency and the statistics of a run. Each property is checked against planted bugs.

A test whose name ends in `Mutant` runs a property against a planted bug and is supposed to fail, so it skips itself unless `PBT_MUTANTS` is set. Run `go test -race ./discovery/...` inside `examples` for the ordinary tests, and `./discovery/run_mutants.sh` to check that every planted bug is caught. The README of the directory lists the chapters.

## Coming from rapid

[MIGRATION.md](https://github.com/ymotongpoo/pbt/blob/main/MIGRATION.md) maps rapid's API onto pbt, table by table, and lists what pbt adds. Most rapid tests translate line by line; the stateful tests change shape, because pbt generates the whole sequence against the model before running it. [BENCHMARK.md](https://github.com/ymotongpoo/pbt/blob/main/BENCHMARK.md) compares the two libraries on the same properties.

## Reference material

- The [package documentation](https://pkg.go.dev/go.ymotongpoo.com/pbt) on pkg.go.dev describes every function and option, with runnable examples.
- The documentation of [package format](https://pkg.go.dev/go.ymotongpoo.com/pbt/format) describes every format, the parts of its standard that it covers, and its shrink targets.
- [DESIGN.md](https://github.com/ymotongpoo/pbt/blob/main/DESIGN.md) records the design decisions and the comparison with PropEr, QuickCheck, Hypothesis, rapid and Hegel, with a Japanese version in DESIGN.ja.md.
- [CHANGELOG.md](https://github.com/ymotongpoo/pbt/blob/main/CHANGELOG.md) lists the changes of each release. The API may still change before v1.0.
- Issues and questions go to the [GitHub repository](https://github.com/ymotongpoo/pbt).

## Flags at a glance

Each command tests the package in the current directory, except the last one, which tests every package under the current directory. See [Options and flags](04-properties.md#options-and-flags) for why `./...` fails with these flags when a test binary of the module does not link pbt. The [environment variables](04-properties.md#environment-variables) are the way to set every package of a module: ten of the flags have one.

```text
go test -pbt.checks=1000          # more cases
go test -pbt.seed=0x1c3           # repeat a run
go test -pbt.startsize=10 -pbt.maxsize=100
go test -pbt.shrinktime=2m
go test -pbt.checks=1000000 -pbt.budget=30s # time-limited search
go test -pbt.searchsteps=5000     # longer targeted searches
go test -pbt.failures=3           # collect up to three distinct failures
go test -pbt.causality=32         # continuations per sequential prefix
go test -pbt.warnhealth=duplicate # warn about repeated choices
go test -pbt.checkhealth=default  # fail on wasted or oversized input
go test -pbt.ignorehealth=slow    # hide the timing warning
go test -pbt.nosave               # keep testdata/pbt untouched
go test -run '^TestQueue$' -pbt.replay=testdata/pbt/TestQueue/3f2a…
go test -pbt.v                    # rerun command at the start, summaries and shrink steps
go test -pbt.json=runs.jsonl      # one JSON line per run
go test -pbt.observe=observations # OpenPBTStats files for Tyche
go test -cover -coverpkg=./... -pbt.coverage # guide with live block coverage
PBT_CHECKS=1000 go test ./...     # one setting for every package, by environment variable
```
