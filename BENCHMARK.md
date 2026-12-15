# pbt and rapid on the same properties

Measured on 2026-12-14 with Go 1.26.12 on Linux/amd64 (Intel Core Ultra 5
125H). The comparison uses pbt v0.8.3 (`c26f9fe`) and pbt v0.1.0
(`85c3bcf`). Both trees use [rapid v1.3.0](https://github.com/flyingmutant/rapid/tree/v1.3.0).

## Throughput

One iteration is a `Check` of 100 passing cases that draw one value.
Each cell is the median of six runs, one per seed from 1 through 6.
Both libraries ran on the same logical CPU. The rapid column uses the
default settings and the runs made alongside pbt v0.8.3.

| Generator | pbt v0.1.0 | pbt v0.8.3 | rapid v1.3.0 |
| --- | ---: | ---: | ---: |
| `SliceOf(Int())` | 394 µs | 463 µs | 92.7 µs |
| `SliceOf(Int())`, pbt `Sizes(1, 6)` | 168 µs | 199 µs | |
| `SliceOf(String())` | 14.39 ms | 15.85 ms | 375 µs |
| `SliceOf(String())`, pbt `Sizes(1, 6)` | 608 µs | 672 µs | |
| `MapOf(String(), Int())` | 15.67 ms | 17.65 ms | 476 µs |
| `Make[point]()` (two ints and a string slice) | 15.96 ms | 2.81 ms | 466 µs |

With `Sizes(1, 6)`, the v0.8.3 benchmarks took about **2.15×** as long as
rapid's defaults for integer slices and **1.79×** for string slices.

### How much data was generated?

pbt's default size grows from 1 to 42 over the check, and collection
lengths grow with it. rapid keeps collections shorter by default.
`TestVolume` counts each workload separately and reports the mean per
100 cases over the same six seeds as the timing runs. The last two columns
count the contents of `point.Tags`. Each point also has two integer fields.

| Library | Ints in slices | Strings in slices | Runes in string slices | Tags in points | Runes in tags |
| --- | ---: | ---: | ---: | ---: | ---: |
| pbt v0.1.0, default sizes | 3,372.0 | 3,361.7 | 129,326.3 | 3,398.8 | 131,657.2 |
| pbt v0.1.0, `Sizes(1, 6)` | 526.5 | 572.3 | 3,423.0 | | |
| pbt v0.8.3, default sizes | 3,479.8 | 3,361.7 | 129,326.3 | 708.2 | 22,802.0 |
| pbt v0.8.3, `Sizes(1, 6)` | 565.2 | 572.3 | 3,423.0 | | |
| rapid | 530.8 | 494.7 | 2,492.7 | 486.3 | 2,437.2 |

Dividing the median check time by the mean element count gives the
following estimates. They include the fixed cost of running a check.

| Workload | pbt v0.8.3, default sizes | pbt v0.8.3, `Sizes(1, 6)` | rapid |
| --- | ---: | ---: | ---: |
| Integer slice, ns per int | 133 | 352 | 175 |
| String slice, ns per rune | 123 | 196 | 150 |

### What changed since v0.1.0?

`Make[point]()` took about **18%** of the old time and generated 83% fewer
runes in its tags. The growth budget introduced in v0.4.0 caps the work
of a derived value at `8*max(size, 1)` units across nested collections.
The benchmark now measures smaller values. See the [v0.4.0 changelog](CHANGELOG.md#040---2026-11-24).

The other pbt rows took **10–18%** longer in this run. Running the same
rapid version alongside both pbt releases gave a **0–3%** difference in
rapid's timings. The two pbt releases generated the same volume in both
string-slice workloads. In a separate three-seed comparison of the
growth-budget change (`93c6810`) with its parent
(`f59ecff`), the string-slice benchmarks took 11–13% longer, while the
integer-slice and map timings moved in both directions. The budget
change added checks to the collection loop even for generators that
draw without a budget. In a three-seed v0.8.3 experiment, adding an
early return to `drawGrowthElement` when the budget was nil changed
the ordinary collection medians by at most 5% in either direction.
The cause of the full release-to-release slowdown remains open.

## Shrinking

Each row shows one failing property run with seed 1 under pbt v0.8.3 and
rapid. The times cover the whole check, including finding the first
failure, and are rounded to the nearest millisecond. Failure-file writes
were disabled. The final values and times can vary between runs.

| Property | pbt minimum | pbt | rapid minimum | rapid |
| --- | --- | ---: | --- | ---: |
| int greater than a million | `1000001` | 0 ms | `1000001` | 1 ms |
| two elements above a million | `[1000001, 1000001]` | 1 ms | `[1000001, 1000001]` | 8 ms |
| length 1 mod 3 with a large last element | `[0, 0, 0, 100]` | 1 ms | `[0, 0, 0, 100]` | 2 ms |
| five distinct positive elements | `[1, 2, 3, 4, 5]` | 1 ms | `[1, 2, 3, 4, 5]` | 9 ms |
| first string longer than the second | `"0"`, `""` | 0 ms | `"A"`, `""` | 1 ms |
| struct with a tag and X above Y | `{X:0, Y:-1, Tags:[""]}` | 1 ms | `{X:0, Y:-1, Tags:[""]}` | 3 ms |
| map with three entries | keys `""`, `"0"`, `"1"` | 1 ms | keys `""`, `"A"`, `"a"` | 13 ms |

The smallest values reflect each library's rune ordering. pbt's table
starts with digits and rapid's starts with `A` for these properties.

## Reproduce the measurements

From the repository root, copy the current benchmark harness into clean
archives of both releases. The `replace` in `bench/go.mod` points each
benchmark to the library in its own archive.

```sh
bench_dir=$(mktemp -d)
for version in v0.1.0 v0.8.3; do
  mkdir "$bench_dir/$version"
  git archive "$version" | tar -x -C "$bench_dir/$version"
  cp bench/bench_test.go "$bench_dir/$version/bench/"
done

for seed in 1 2 3 4 5 6; do
  for version in v0.1.0 v0.8.3; do
    (cd "$bench_dir/$version/bench" &&
      go test -run '^$' -bench . -benchtime=1s -count=1 \
        -pbt.seed="$seed" -rapid.seed="$seed" -rapid.checks=100)
  done
done

for version in v0.1.0 v0.8.3; do
  (cd "$bench_dir/$version/bench" &&
    go test -run '^TestVolume$' -v -count=1 -rapid.checks=100)
done

(cd "$bench_dir/v0.8.3/bench" &&
  go test -run '^TestCompareShrinking$' -v -count=1 \
    -pbt.seed=1 -rapid.seed=1 -rapid.checks=100 -rapid.nofailfile)
```

On Linux you can prefix each timing command with `taskset -c 0` to pin it
to logical CPU 0, as in the throughput comparison. To compare the two
growth-budget revisions, use the same archive and timing steps with
`f59ecff` and `93c6810`, seeds 1 through 3, `-bench '^BenchmarkPBT'` and
`-benchtime=500ms`. Those runs used logical CPU 8.
