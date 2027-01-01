// SPDX-FileCopyrightText: 2026 Yoshi Yamaguchi <ymotongpoo@gmail.com>
// SPDX-License-Identifier: Apache-2.0

package pbt

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"unsafe"
)

func savedStaleFixture(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	cfg, _ := newConfig([]Option{Seed(1), TestdataDir(dir)})
	r := &runner{tb: &fakeTB{name: "stale"}, cfg: cfg, prop: staleProperty(0, true)}
	path, err := r.save(r.run([]uint64{0}, 1, nil))
	if err != nil {
		t.Fatal(err)
	}
	return dir, path
}

func staleProperty(offset int, fail bool) Property {
	g := Custom("versioned", func(pt *T) int { return IntRange(0, 9).drawSpan(pt) + offset })
	return func(pt *T) {
		g.Draw(pt, "x")
		if fail {
			pt.Error("bad")
		}
	}
}

func TestHealthStaleReplayPaths(t *testing.T) {
	for _, explicit := range []bool{false, true} {
		for _, fails := range []bool{false, true} {
			for _, multiple := range []bool{false, true} {
				t.Run(fmt.Sprintf("explicit=%v/fails=%v/multiple=%v", explicit, fails, multiple), func(t *testing.T) {
					dir, path := savedStaleFixture(t)
					opts := []Option{Seed(1), Checks(1), TestdataDir(dir), NoSave(), WarnHealth(HealthStale)}
					if explicit {
						opts = append(opts, ReplayFile(path), NoReplay())
					}
					if multiple {
						opts = append(opts, MaxFailures(2))
					}
					tb := &fakeTB{name: "stale"}
					Check(tb, staleProperty(1, fails), opts...)
					out := healthOutput(tb)
					for _, want := range []string{fmt.Sprintf("%q", path), "HealthStale", "draw 1", `saved "x (versioned) = 0"`, `replayed now "x (versioned) = 1"`} {
						if !strings.Contains(out, want) {
							t.Fatalf("missing %q: %s", want, out)
						}
					}
					if (len(tb.errors) != 0) != fails || strings.Count(out, "is stale at draw") != 1 {
						t.Fatal(out)
					}
				})
			}
		}
	}
}

func TestHealthStaleOptions(t *testing.T) {
	defaultFlags(t)
	dir, path := savedStaleFixture(t)
	for _, tc := range []struct {
		name       string
		opts       []Option
		warn, fail bool
	}{
		{"off", nil, true, false},
		{"default", []Option{CheckHealth()}, true, false},
		{"warn", []Option{WarnHealth(HealthStale)}, true, false},
		{"fail", []Option{CheckHealth(HealthStale)}, true, true},
		{"warn-after-check", []Option{CheckHealth(HealthStale), WarnHealth(HealthStale)}, true, true},
		{"ignore", []Option{WarnHealth(HealthStale), CheckHealth(HealthStale), IgnoreHealth(HealthStale)}, false, false},
		{"ignore-first", []Option{IgnoreHealth(HealthStale), CheckHealth(HealthStale), WarnHealth(HealthStale)}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tb := &fakeTB{name: "stale"}
			Check(tb, staleProperty(1, false), append([]Option{Seed(1), Checks(1), TestdataDir(dir), NoSave()}, tc.opts...)...)
			if out := healthOutput(tb); strings.Contains(out, "HealthStale") != tc.warn || (len(tb.errors) > 0) != tc.fail {
				t.Fatal(out)
			}
		})
	}
	// Replay reads the old v1 format and never rewrites it.
	data, err := os.ReadFile(path)
	if err != nil || !strings.HasPrefix(string(data), persistHeader+"\n") || !strings.Contains(string(data), "# x (versioned) = 0\n") {
		t.Fatal(string(data), err)
	}
}

func TestStaleFirstDifferentDrawAndCounts(t *testing.T) {
	draw := func(n int) drawRecord { return drawRecord{label: "x", gen: "Int()", value: n} }
	old := &T{size: 1, draws: []drawRecord{draw(1), draw(2), draw(3)}}
	data := encodeCase(old)
	for _, tc := range []struct {
		draws []drawRecord
		want  string
	}{
		{[]drawRecord{draw(1), draw(20), draw(30)}, "draw 2"},
		{[]drawRecord{draw(1)}, `replayed now "(no draw)"`},
		{append(append([]drawRecord(nil), old.draws...), draw(4)), `saved "(no draw)"`},
	} {
		note := staleDrawNote("saved", data, &T{draws: tc.draws})
		if note == nil || !strings.Contains(note.text, tc.want) {
			t.Fatal(note)
		}
	}
	if note := staleDrawNote("saved", data, old); note != nil {
		t.Fatal(note)
	}
}

type staleGoString struct{}

func (staleGoString) GoString() string { return "unstable" }

type staleFormatter int

func (staleFormatter) Format(s fmt.State, verb rune) { fmt.Fprint(s, "unstable") }

func TestStaleUnstableRenderings(t *testing.T) {
	n := 1
	cyclic := map[string]any{}
	cyclic["self"] = cyclic
	for _, v := range []any{
		&n, unsafe.Pointer(&n), func() {}, make(chan int),
		[]any{&n}, map[string]any{"p": &n}, struct{ private *int }{&n},
		staleGoString{}, staleFormatter(1), cyclic, map[float64]int{math.NaN(): 1, math.NaN(): 2},
	} {
		if stableDrawValue(reflect.ValueOf(v), 0) {
			t.Fatalf("unstable %T accepted", v)
		}
		// An old address must not cause a warning, even when the text differs.
		data := []byte(persistHeader + "\nsize 1\n# x = old address\nchoices\n")
		if note := staleDrawNote("saved", data, &T{draws: []drawRecord{{label: "x", value: v}}}); note != nil {
			t.Fatal(note)
		}
	}
	// Skipping one unstable draw still checks the later stable draws.
	old := &T{draws: []drawRecord{{value: &n}, {value: 1}}}
	now := &T{draws: []drawRecord{{value: &n}, {value: 2}}}
	if note := staleDrawNote("saved", encodeCase(old), now); note == nil || !strings.Contains(note.text, "draw 2") {
		t.Fatal(note)
	}
}

func TestStaleMapsAndTruncation(t *testing.T) {
	old := &T{draws: []drawRecord{{label: "m", value: map[string]int{"b": 2, "a": 1}}}}
	now := &T{draws: []drawRecord{{label: "m", value: map[string]int{"a": 1, "b": 2}}}}
	if note := staleDrawNote("saved", encodeCase(old), now); note != nil {
		t.Fatal(note)
	}
	now.draws[0].value = map[string]int{"a": 1, "b": 3}
	if note := staleDrawNote("saved", encodeCase(old), now); note == nil {
		t.Fatal("changed map not detected")
	}
	long := strings.Repeat("あ", defaultValueLimit)
	old.draws = []drawRecord{{label: "s", value: long + "a"}}
	data := encodeCase(old)
	if !strings.Contains(string(data), "more characters; raise the limit with ReportLimit") {
		t.Fatal("expected the historical fixed truncation")
	}
	now.draws = []drawRecord{{label: "s", value: long + "b"}}
	// The saved prefix and original length cannot distinguish equal-length tails.
	if note := staleDrawNote("saved", data, now); note != nil {
		t.Fatal(note)
	}
	now.draws[0].value = "changed" + long
	if note := staleDrawNote("saved", data, now); note == nil {
		t.Fatal("changed visible prefix not detected")
	}
	for _, limit := range []int{0, 1, 10000} {
		cfg, _ := newConfig([]Option{Seed(1), ReportLimit(limit), WarnHealth(HealthStale)})
		r := &runner{tb: &fakeTB{}, cfg: cfg, prop: func(pt *T) {
			Custom("long", func(*T) string { return long }).Draw(pt, "s")
		}}
		original := r.run(nil, 1, nil)
		r.checkStale("saved", encodeCase(original), r.run(original.choices, original.size, nil))
		if len(r.healthExtra) != 0 {
			t.Fatal(r.healthExtra)
		}
	}
}

func TestStaleSurvivesGenerationError(t *testing.T) {
	defaultFlags(t)
	for _, maxFailures := range []int{1, 2} {
		dir, _ := savedStaleFixture(t)
		calls := 0
		tb := &fakeTB{name: "stale"}
		Check(tb, func(pt *T) {
			staleProperty(1, false)(pt)
			calls++
			if calls > 1 {
				pt.Skip("no generated cases")
			}
		}, Seed(1), Checks(1), NoSave(), TestdataDir(dir), MaxFailures(maxFailures), WarnHealth(HealthStale))
		out := healthOutput(tb)
		if !strings.Contains(out, "gave up") || !strings.Contains(out, "HealthStale") {
			t.Fatal(out)
		}
	}
}

func TestHealthStaleFlags(t *testing.T) {
	warn, check, ignore := *flagWarnHealth, *flagCheckHealth, *flagIgnoreHealth
	defer func() { *flagWarnHealth, *flagCheckHealth, *flagIgnoreHealth = warn, check, ignore }()
	*flagWarnHealth, *flagCheckHealth, *flagIgnoreHealth = "HealthStale", "stale", ""
	cfg, err := newConfig([]Option{Seed(1)})
	if err != nil || !cfg.healthEnabled(HealthStale) || !cfg.checkHealth[HealthStale] {
		t.Fatal(cfg, err)
	}
	*flagIgnoreHealth = "STALE"
	cfg, err = newConfig([]Option{Seed(1)})
	if err != nil || cfg.healthEnabled(HealthStale) {
		t.Fatal(cfg, err)
	}
	*flagWarnHealth = "unknown"
	if _, err := newConfig([]Option{Seed(1)}); err == nil || !strings.Contains(err.Error(), "-pbt.warnhealth") {
		t.Fatal(err)
	}
}

func TestStaleExplicitAndAutomaticReplayShareNote(t *testing.T) {
	dir, path := savedStaleFixture(t)
	tb := &fakeTB{name: "stale"}
	Check(tb, staleProperty(1, true), Seed(1), NoSave(), TestdataDir(dir), ReplayFile(path), MaxFailures(2), WarnHealth(HealthStale))
	if out := healthOutput(tb); len(tb.errors) != 1 || strings.Count(out, "is stale at draw") != 1 {
		t.Fatal(out)
	}
}

func TestStaleWhitespaceAndEmptyDraws(t *testing.T) {
	c := &T{draws: []drawRecord{{label: "a\nb ", gen: "custom\n", value: "text"}}}
	if note := staleDrawNote("saved", encodeCase(c), c); note != nil {
		t.Fatal(note)
	}
	if note := staleDrawNote("saved", encodeCase(&T{}), &T{}); note != nil {
		t.Fatal(note)
	}
}

// savedStaleFixture stores size 1. Start the search at 2 so the tests can
// choose each outcome even when a failing search case is replayed or shrunk.
func checkStaleReplay(dir string, replay, search Property, opts ...Option) *fakeTB {
	tb := &fakeTB{name: "stale"}
	Check(tb, func(pt *T) {
		if pt.Size() == 1 {
			replay(pt)
		} else if search != nil {
			search(pt)
		}
	}, append([]Option{TestdataDir(dir), Sizes(2, 2), Checks(1), Seed(1), NoSave()}, opts...)...)
	return tb
}

func TestStaleDiscardedReplayNote(t *testing.T) {
	dir, saved := savedStaleFixture(t)
	match := staleProperty(0, false)
	skip := func(pt *T) { pt.Skip("expired") }
	filter := Filter(Just(0), func(int) bool { return false })
	var recursive Gen[int]
	recursive = Custom("recursive", func(pt *T) int { return recursive.Draw(pt, "") })
	for _, tc := range []struct {
		name, method, reason string
		draw, discard        Property
		diff                 string
	}{
		{"assume", "Assume", "assumption failed", match, func(pt *T) { pt.Assume(false) }, ""},
		{"skip", "Skip", "expired", match, skip, ""},
		{"empty", "Skip", "", match, func(pt *T) { pt.Skip() }, ""},
		{"skipf", "Skipf", "reason 7", match, func(pt *T) { pt.Skipf("reason %d", 7) }, ""},
		{"skipnow", "SkipNow", "skipped", match, func(pt *T) { pt.SkipNow() }, ""},
		{"different", "Skip", "expired", staleProperty(1, false), skip,
			` at draw 1: saved "x (versioned) = 0"; replayed now "x (versioned) = 1"`},
		{"unreached", "Skip", "expired", nil, skip,
			` at draw 1: saved "x (versioned) = 0"; replayed now "(no draw)"`},
		{"filter", "", fmt.Sprintf("Filter(Just(0)): no value satisfied the predicate in %d tries", maxFilterTries),
			match, func(pt *T) { filter.Draw(pt, "y") },
			` at draw 2: saved "(no draw)"; replayed now "y (Filter(Just(0))) = (the draw did not finish)"`},
		{"nesting", "", fmt.Sprintf("generators nested more than %d levels deep in recursive; bound the recursion, for example with Sized", maxSpanDepth),
			match, func(pt *T) { recursive.Draw(pt, "y") },
			` at draw 2: saved "(no draw)"; replayed now "y (recursive) = (the draw did not finish)"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := fmt.Sprintf("saved case %q is stale", saved)
			if tc.diff == "" {
				want += ": "
			} else {
				want += tc.diff + "; "
			}
			want += "the replay was discarded"
			if tc.method != "" {
				// Each discard function calls the method on its declaration line.
				pc := reflect.ValueOf(tc.discard).Pointer()
				file, line := runtime.FuncForPC(pc).FileLine(pc)
				want += fmt.Sprintf(" by %s at %s:%d", tc.method, filepath.Base(file), line)
			}
			if tc.reason != "" {
				want += " (" + tc.reason + ")"
			}
			want += ", so it does not count as a test"
			for _, ignore := range []bool{false, true} {
				report := filepath.Join(t.TempDir(), "report.jsonl")
				opts := []Option{ReportJSON(report)}
				if ignore {
					opts = append(opts, IgnoreHealth(HealthStale))
				}
				tb := checkStaleReplay(dir, func(pt *T) {
					if tc.draw != nil {
						tc.draw(pt)
					}
					tc.discard(pt)
				}, nil, opts...)
				r := readReports(t, report)[0]
				wantCases := []jsonSavedCase{{Path: saved, Source: "testdata", Status: "discarded", Stale: tc.diff != ""}}
				var wantHealth []jsonHealth
				if !ignore {
					wantHealth = []jsonHealth{{Kind: "HealthStale", Message: want}}
				}
				if !slices.Equal(r.SavedCases, wantCases) || !slices.Equal(r.Health, wantHealth) {
					t.Fatalf("ignore=%v: saved_cases = %+v, health = %+v; want %+v, %+v", ignore, r.SavedCases, r.Health, wantCases, wantHealth)
				}
				logged := slices.Contains(tb.logs, "[pbt] health: HealthStale: "+want+" (CheckHealth(HealthStale) makes this fail; IgnoreHealth(HealthStale) hides it)")
				if len(tb.errors) != 0 || logged == ignore {
					t.Fatalf("ignore=%v: %s", ignore, healthOutput(tb))
				}
			}
		})
	}
}

func TestStaleDiscardedReplayPaths(t *testing.T) {
	defaultFlags(t)
	dir, saved := savedStaleFixture(t)
	match := staleProperty(0, false)
	expired := func(pt *T) { match(pt); pt.Skip("expired") }
	for _, mode := range []string{"automatic", "explicit", "explicit-only", "no-replay"} {
		for _, limit := range []int{1, 2} {
			for _, search := range []string{"pass", "fail", "give-up"} {
				t.Run(fmt.Sprintf("%s/%d/%s", mode, limit, search), func(t *testing.T) {
					opts := []Option{MaxFailures(limit), Checks(limit), Sizes(2, 3)}
					explicit := mode == "explicit" || mode == "explicit-only"
					if explicit {
						opts = append(opts, ReplayFile(saved))
					}
					if mode == "explicit-only" || mode == "no-replay" {
						opts = append(opts, NoReplay())
					}
					for _, ignore := range []bool{false, true} {
						if ignore {
							opts = append(opts, IgnoreHealth(HealthStale))
						}
						tb := checkStaleReplay(dir, expired, func(pt *T) {
							switch search {
							case "fail":
								pt.Signature(fmt.Sprintf("size %d", pt.Size()))
								pt.Error("search failed")
							case "give-up":
								pt.SkipNow()
							}
						}, opts...)
						out := healthOutput(tb)
						wantCount := 1
						if mode == "no-replay" || ignore {
							wantCount = 0
						}
						if strings.Count(out, fmt.Sprintf("health: HealthStale: saved case %q is stale", saved)) != wantCount ||
							slices.Contains(tb.logs, "[pbt] replayed "+saved+": the case was discarded (expired)") != explicit {
							t.Fatalf("ignore=%v: %s", ignore, out)
						}
						if (len(tb.errors) == 0) != (search == "pass") || (search == "fail" && len(tb.errors) != limit) ||
							strings.Contains(out, "gave up after") != (search == "give-up") {
							t.Fatalf("ignore=%v: %s", ignore, out)
						}
					}
				})
			}
		}
	}
}

func TestStaleDiscardedReplayOptions(t *testing.T) {
	dir, _ := savedStaleFixture(t)
	match := staleProperty(0, false)
	discard := func(pt *T) { match(pt); pt.Assume(false) }
	for _, tc := range []struct {
		name       string
		opts       []Option
		note, fail bool
	}{
		{"default-checks", []Option{CheckHealth()}, true, false},
		{"enforced", []Option{CheckHealth(HealthStale)}, true, true},
		{"ignore-first", []Option{IgnoreHealth(HealthStale), CheckHealth(HealthStale), WarnHealth(HealthStale)}, false, false},
		{"ignore-last", []Option{WarnHealth(HealthStale), CheckHealth(HealthStale), IgnoreHealth(HealthStale)}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tb := checkStaleReplay(dir, discard, nil, tc.opts...)
			if out := healthOutput(tb); strings.Contains(out, "so it does not count as a test") != tc.note || (len(tb.errors) > 0) != tc.fail {
				t.Fatal(out)
			}
		})
	}
}

func TestStaleMatchingReplay(t *testing.T) {
	dir, _ := savedStaleFixture(t)
	for _, fails := range []bool{false, true} {
		tb := checkStaleReplay(dir, staleProperty(0, fails), nil, CheckHealth(HealthStale))
		if out := healthOutput(tb); strings.Contains(out, "HealthStale") || (len(tb.errors) > 0) != fails {
			t.Fatal(out)
		}
	}
}

func TestDiscardSourceOnlyOnSavedReplay(t *testing.T) {
	dir, saved := savedStaleFixture(t)
	cfg, _ := newConfig([]Option{TestdataDir(dir), Seed(1)})
	r := &runner{tb: &fakeTB{name: "stale"}, cfg: cfg, health: newHealthStats(), prop: (*T).SkipNow}
	replay := r.replayFile(saved, "testdata")
	if replay.health != nil || r.health.cases != 0 || replay.discardSource == "" {
		t.Fatalf("saved replay: health = %p, cases = %d, source = %q", replay.health, r.health.cases, replay.discardSource)
	}
	if internal := r.run(replay.choices, replay.size, nil); internal.discardSource != "" {
		t.Fatalf("internal replay recorded source %q", internal.discardSource)
	}
}

func TestStaleDiscardedReplayEachFile(t *testing.T) {
	dir, first := savedStaleFixture(t)
	cfg, _ := newConfig([]Option{Seed(1), TestdataDir(dir)})
	r := &runner{tb: &fakeTB{name: "stale"}, cfg: cfg, prop: staleProperty(0, true)}
	second, err := r.save(r.run([]uint64{1}, 1, nil))
	if err != nil || second == first {
		t.Fatal(second, err)
	}
	tb := checkStaleReplay(dir, func(pt *T) { staleProperty(0, false)(pt); pt.Skip("expired") }, nil)
	out := healthOutput(tb)
	for _, path := range []string{first, second} {
		if strings.Count(out, fmt.Sprintf("saved case %q is stale: the replay was discarded by Skip at ", path)) != 1 {
			t.Fatalf("%s: %s", path, out)
		}
	}
}

func TestStaleDiscardAttribution(t *testing.T) {
	dir, _ := savedStaleFixture(t)
	match := staleProperty(0, false)
	// The discard that stopped the property is named, not a later one in a cleanup.
	out := healthOutput(checkStaleReplay(dir, func(pt *T) {
		match(pt)
		pt.Cleanup(func() { pt.Skip("cleanup") })
		pt.Assume(false)
	}, nil))
	if !strings.Contains(out, "the replay was discarded by Assume at stale_test.go:") ||
		!strings.Contains(out, "(assumption failed), so it does not count as a test") || strings.Contains(out, "cleanup") {
		t.Fatal(out)
	}
	// A discard that the property recovered does not lend its caller to a later one.
	out = healthOutput(checkStaleReplay(dir, func(pt *T) {
		match(pt)
		Recover(func() { pt.Skip("recovered") })
		Filter(Just(0), func(int) bool { return false }).Draw(pt, "y")
	}, nil))
	if !strings.Contains(out, "the replay was discarded (Filter(Just(0)): no value satisfied") || strings.Contains(out, " by Skip") {
		t.Fatal(out)
	}
}

// Recover hands the panic value of a discard to the property. The value
// holds the reason alone, in the search, which records the caller of a
// discard, and in a replay, which does not.
func TestDiscardPanicValueOmitsSource(t *testing.T) {
	prop := func(pt *T) {
		first := Recover(func() { pt.Skip("same") })
		second := Recover(func() { pt.Skip("same") })
		if first != second || fmt.Sprint(first) != "{same}" {
			pt.Errorf("recovered %v and %v", first, second)
		}
	}
	tb := &fakeTB{name: "stale"}
	Check(tb, prop, Seed(1), Checks(3), NoSave(), NoReplay())
	cfg, _ := newConfig([]Option{Seed(1)})
	r := &runner{tb: &fakeTB{name: "stale"}, cfg: cfg, prop: prop}
	if replay := r.run(nil, 1, nil); len(tb.errors) != 0 || replay.failed || replay.discarded {
		t.Fatal(tb.errors, replay.messages)
	}
}
