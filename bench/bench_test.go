// SPDX-FileCopyrightText: 2026 Yoshi Yamaguchi <ymotongpoo@gmail.com>
// SPDX-License-Identifier: Apache-2.0

// Package bench compares pbt with rapid on the same properties: generation
// throughput as benchmarks, and shrinking quality and time as a test that
// prints a table. Run it with:
//
//	go test -run '^(TestVolume|TestCompareShrinking)$' -v -rapid.nofailfile
package bench

import (
	"flag"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"go.ymotongpoo.com/pbt"
	"pgregory.net/rapid"
)

// recorder satisfies pbt.TB and rapid.TB and keeps the reports.
type recorder struct {
	name   string
	logs   []string
	errors []string
}

func (r *recorder) Helper()         {}
func (r *recorder) Name() string    { return r.name }
func (r *recorder) Log(args ...any) { r.logs = append(r.logs, fmt.Sprint(args...)) }
func (r *recorder) Logf(format string, args ...any) {
	r.logs = append(r.logs, fmt.Sprintf(format, args...))
}
func (r *recorder) Error(args ...any) { r.errors = append(r.errors, fmt.Sprint(args...)) }
func (r *recorder) Errorf(format string, args ...any) {
	r.errors = append(r.errors, fmt.Sprintf(format, args...))
}
func (r *recorder) Fatal(args ...any)                 { r.Error(args...) }
func (r *recorder) Fatalf(format string, args ...any) { r.Errorf(format, args...) }
func (r *recorder) FailNow()                          {}
func (r *recorder) Fail()                             {}
func (r *recorder) Failed() bool                      { return len(r.errors) > 0 }
func (r *recorder) Skip(args ...any)                  {}
func (r *recorder) Skipf(format string, args ...any)  {}
func (r *recorder) SkipNow()                          {}

type point struct {
	X, Y int
	Tags []string
}

// Generation throughput: one Check of 100 passing cases per iteration.

func BenchmarkPBTIntSlice(b *testing.B) {
	for b.Loop() {
		pbt.Check(&recorder{name: "b"}, func(t *pbt.T) { pbt.SliceOf(pbt.Int()).Draw(t, "xs") }, pbt.NoSave(), pbt.Checks(100))
	}
}

func BenchmarkRapidIntSlice(b *testing.B) {
	for b.Loop() {
		rapid.Check(&recorder{name: "b"}, func(t *rapid.T) { rapid.SliceOf(rapid.Int()).Draw(t, "xs") })
	}
}

func BenchmarkPBTStrings(b *testing.B) {
	for b.Loop() {
		pbt.Check(&recorder{name: "b"}, func(t *pbt.T) { pbt.SliceOf(pbt.String()).Draw(t, "ss") }, pbt.NoSave(), pbt.Checks(100))
	}
}

func BenchmarkRapidStrings(b *testing.B) {
	for b.Loop() {
		rapid.Check(&recorder{name: "b"}, func(t *rapid.T) { rapid.SliceOf(rapid.String()).Draw(t, "ss") })
	}
}

func BenchmarkPBTMap(b *testing.B) {
	for b.Loop() {
		pbt.Check(&recorder{name: "b"}, func(t *pbt.T) { pbt.MapOf(pbt.String(), pbt.Int()).Draw(t, "m") }, pbt.NoSave(), pbt.Checks(100))
	}
}

func BenchmarkRapidMap(b *testing.B) {
	for b.Loop() {
		rapid.Check(&recorder{name: "b"}, func(t *rapid.T) { rapid.MapOf(rapid.String(), rapid.Int()).Draw(t, "m") })
	}
}

func BenchmarkPBTMakeStruct(b *testing.B) {
	g := pbt.Make[point]()
	for b.Loop() {
		pbt.Check(&recorder{name: "b"}, func(t *pbt.T) { g.Draw(t, "p") }, pbt.NoSave(), pbt.Checks(100))
	}
}

func BenchmarkRapidMakeStruct(b *testing.B) {
	g := rapid.Make[point]()
	for b.Loop() {
		rapid.Check(&recorder{name: "b"}, func(t *rapid.T) { g.Draw(t, "p") })
	}
}

// The same generators with pbt's size parameter capped at 6, which brings
// the amount of generated data close to rapid's default.

func BenchmarkPBTIntSliceSmall(b *testing.B) {
	for b.Loop() {
		pbt.Check(&recorder{name: "b"}, func(t *pbt.T) { pbt.SliceOf(pbt.Int()).Draw(t, "xs") }, pbt.NoSave(), pbt.Checks(100), pbt.Sizes(1, 6))
	}
}

func BenchmarkPBTStringsSmall(b *testing.B) {
	for b.Loop() {
		pbt.Check(&recorder{name: "b"}, func(t *pbt.T) { pbt.SliceOf(pbt.String()).Draw(t, "ss") }, pbt.NoSave(), pbt.Checks(100), pbt.Sizes(1, 6))
	}
}

const volumeSeeds = 6

type stringVolume struct {
	strings, runes int
}

func (v *stringVolume) add(values []string) {
	v.strings += len(values)
	for _, s := range values {
		v.runes += utf8.RuneCountInString(s)
	}
}

type generationVolume struct {
	ints        int
	slice, tags stringVolume
}

func (v generationVolume) log(t *testing.T, name string) {
	t.Helper()
	t.Logf("%s: %.1f ints, %.1f strings (%.1f runes), %.1f point tags (%.1f runes)",
		name, float64(v.ints)/volumeSeeds,
		float64(v.slice.strings)/volumeSeeds, float64(v.slice.runes)/volumeSeeds,
		float64(v.tags.strings)/volumeSeeds, float64(v.tags.runes)/volumeSeeds)
}

// TestVolume averages the amount of data per Check over seeds 1 through 6.
// Each workload gets its own Check, just as it does in the benchmarks.
func TestVolume(t *testing.T) {
	var defaults, small, r generationVolume
	pbtPoint, rapidPoint := pbt.Make[point](), rapid.Make[point]()

	// rapid exposes seed selection through a flag. Restore it for other tests.
	rapidSeed := flag.Lookup("rapid.seed").Value
	originalSeed := rapidSeed.String()
	t.Cleanup(func() {
		if err := rapidSeed.Set(originalSeed); err != nil {
			t.Error(err)
		}
	})
	for seed := 1; seed <= volumeSeeds; seed++ {
		opts := []pbt.Option{pbt.NoSave(), pbt.Checks(100), pbt.Seed(uint64(seed))}
		pbt.Check(&recorder{name: "v"}, func(t *pbt.T) {
			defaults.ints += len(pbt.SliceOf(pbt.Int()).Draw(t, "xs"))
		}, opts...)
		pbt.Check(&recorder{name: "v"}, func(t *pbt.T) {
			defaults.slice.add(pbt.SliceOf(pbt.String()).Draw(t, "ss"))
		}, opts...)
		pbt.Check(&recorder{name: "v"}, func(t *pbt.T) {
			defaults.tags.add(pbtPoint.Draw(t, "p").Tags)
		}, opts...)

		opts = append(opts, pbt.Sizes(1, 6))
		pbt.Check(&recorder{name: "v"}, func(t *pbt.T) {
			small.ints += len(pbt.SliceOf(pbt.Int()).Draw(t, "xs"))
		}, opts...)
		pbt.Check(&recorder{name: "v"}, func(t *pbt.T) {
			small.slice.add(pbt.SliceOf(pbt.String()).Draw(t, "ss"))
		}, opts...)

		if err := rapidSeed.Set(strconv.Itoa(seed)); err != nil {
			t.Fatal(err)
		}
		rapid.Check(&recorder{name: "v"}, func(t *rapid.T) {
			r.ints += len(rapid.SliceOf(rapid.Int()).Draw(t, "xs"))
		})
		rapid.Check(&recorder{name: "v"}, func(t *rapid.T) {
			r.slice.add(rapid.SliceOf(rapid.String()).Draw(t, "ss"))
		})
		rapid.Check(&recorder{name: "v"}, func(t *rapid.T) {
			r.tags.add(rapidPoint.Draw(t, "p").Tags)
		})
	}

	defaults.log(t, "pbt default sizes")
	t.Logf("pbt Sizes(1, 6): %.1f ints, %.1f strings (%.1f runes)",
		float64(small.ints)/volumeSeeds, float64(small.slice.strings)/volumeSeeds, float64(small.slice.runes)/volumeSeeds)
	r.log(t, "rapid")
}

// Shrinking: the same failing properties under both libraries. The table
// shows the reported minimal values and the wall time of the whole Check,
// which includes the search for the first failure.

type comparison struct {
	name  string
	pbt   pbt.Property
	rapid func(*rapid.T)
}

var comparisons = []comparison{
	{"int greater than a million",
		func(t *pbt.T) {
			if x := pbt.Int().Draw(t, "x"); x > 1000000 {
				t.Fatalf("x")
			}
		},
		func(t *rapid.T) {
			if x := rapid.Int().Draw(t, "x"); x > 1000000 {
				t.Fatalf("x")
			}
		}},
	{"two elements above a million",
		func(t *pbt.T) {
			xs := pbt.SliceOf(pbt.Int()).Draw(t, "xs")
			if countAbove(xs) > 1 {
				t.Fatalf("xs")
			}
		},
		func(t *rapid.T) {
			xs := rapid.SliceOf(rapid.Int()).Draw(t, "xs")
			if countAbove(xs) > 1 {
				t.Fatalf("xs")
			}
		}},
	{"length 1 mod 3 with a large last element",
		func(t *pbt.T) {
			xs := pbt.SliceOfN(pbt.Int(), 4, -1).Draw(t, "xs")
			if len(xs)%3 == 1 && xs[len(xs)-1] >= 100 {
				t.Fatalf("xs")
			}
		},
		func(t *rapid.T) {
			xs := rapid.SliceOfN(rapid.Int(), 4, -1).Draw(t, "xs")
			if len(xs)%3 == 1 && xs[len(xs)-1] >= 100 {
				t.Fatalf("xs")
			}
		}},
	{"five distinct positive elements",
		func(t *pbt.T) {
			xs := pbt.SliceOfN(pbt.IntMin(1), 5, -1).Draw(t, "xs")
			if distinct(xs) {
				t.Fatalf("xs")
			}
		},
		func(t *rapid.T) {
			xs := rapid.SliceOfN(rapid.IntMin(1), 5, -1).Draw(t, "xs")
			if distinct(xs) {
				t.Fatalf("xs")
			}
		}},
	{"first string longer than the second",
		func(t *pbt.T) {
			s1, s2 := pbt.String().Draw(t, "s1"), pbt.String().Draw(t, "s2")
			if len(s1) > len(s2) {
				t.Fatalf("s")
			}
		},
		func(t *rapid.T) {
			s1, s2 := rapid.String().Draw(t, "s1"), rapid.String().Draw(t, "s2")
			if len(s1) > len(s2) {
				t.Fatalf("s")
			}
		}},
	{"struct with a tag and X above Y",
		func(t *pbt.T) {
			p := pbt.Make[point]().Draw(t, "p")
			if len(p.Tags) > 0 && p.X > p.Y {
				t.Fatalf("p")
			}
		},
		func(t *rapid.T) {
			p := rapid.Make[point]().Draw(t, "p")
			if len(p.Tags) > 0 && p.X > p.Y {
				t.Fatalf("p")
			}
		}},
	{"map with three entries",
		func(t *pbt.T) {
			if m := pbt.MapOf(pbt.String(), pbt.Int()).Draw(t, "m"); len(m) >= 3 {
				t.Fatalf("m")
			}
		},
		func(t *rapid.T) {
			if m := rapid.MapOf(rapid.String(), rapid.Int()).Draw(t, "m"); len(m) >= 3 {
				t.Fatalf("m")
			}
		}},
}

func countAbove(xs []int) int {
	n := 0
	for _, x := range xs {
		if x > 1000000 {
			n++
		}
	}
	return n
}

func distinct(xs []int) bool {
	ys := slices.Clone(xs)
	slices.Sort(ys)
	return slices.Equal(ys, slices.Compact(slices.Clone(ys)))
}

func TestCompareShrinking(t *testing.T) {
	var b strings.Builder
	fmt.Fprintf(&b, "\n%-44s | %-60s | %8s | %-40s | %8s\n", "property", "pbt minimum", "pbt", "rapid minimum", "rapid")
	fmt.Fprintf(&b, "%s\n", strings.Repeat("-", 172))
	for _, c := range comparisons {
		rp := &recorder{name: "pbt"}
		start := time.Now()
		pbt.Check(rp, c.pbt, pbt.NoSave(), pbt.Checks(100))
		pbtTime := time.Since(start)
		rr := &recorder{name: "rapid"}
		start = time.Now()
		rapid.Check(rr, c.rapid)
		rapidTime := time.Since(start)
		fmt.Fprintf(&b, "%-44s | %-60s | %8v | %-40s | %8v\n", c.name,
			values(rp.errors, " = ", "[pbt] "), pbtTime.Round(time.Millisecond),
			values(rr.logs, "] draw ", "[rapid] draw "), rapidTime.Round(time.Millisecond))
	}
	t.Log(b.String())
}

// values extracts the drawn values from a report.
func values(report []string, marker, prefix string) string {
	var out []string
	for _, line := range strings.Split(strings.Join(report, "\n"), "\n") {
		if strings.Contains(line, marker) && !strings.Contains(line, "error:") && !strings.Contains(line, "failed after") {
			out = append(out, strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), prefix)))
		}
	}
	return strings.Join(out, "; ")
}
