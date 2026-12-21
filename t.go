// SPDX-FileCopyrightText: 2026 Yoshi Yamaguchi <ymotongpoo@gmail.com>
// SPDX-License-Identifier: Apache-2.0

package pbt

import (
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"time"
)

// choiceKind tells the shrinker how a recorded choice maps to a value.
type choiceKind uint8

const (
	// kindPlain choices map monotonically to values: a smaller choice is a
	// simpler value.
	kindPlain choiceKind = iota
	// kindFlag choices are booleans and indices that decide structure
	// (continue a list, pick an alternative). They are never redistributed.
	kindFlag
	// kindZigzag choices encode a signed offset from a center; see
	// zigzagDecode and offsetOf.
	kindZigzag
)

// choiceMeta describes how a recorded choice maps to a value, so that the
// shrinker can reason in value space. It is kept to sixteen bytes because
// one is recorded per choice.
type choiceMeta struct {
	// zz and tailPos describe zigzag choices: choices up to zz alternate
	// between the two sides of the center, choices beyond zz continue on
	// the positive side when tailPos is set and on the negative side
	// otherwise.
	zz      uint64
	kind    choiceKind
	tailPos bool
}

var (
	plainMeta = choiceMeta{kind: kindPlain}
	flagMeta  = choiceMeta{kind: kindFlag}
)

// Defaults shared by Check and Gen.Example.
const (
	defaultChecks      = 100
	defaultStartSize   = 1
	defaultMaxSize     = 42
	defaultShrink      = 30 * time.Second
	defaultTestdata    = "testdata/pbt"
	defaultSearchSteps = 1000
	maxDiscardRatio    = 10
)

// maxSpanDepth bounds generator recursion. Go cannot recover from a stack
// overflow, so a runaway recursive generator discards the test case instead.
const maxSpanDepth = 1000

// drawMode selects the distribution used when a choice is generated afresh.
type drawMode uint8

const (
	modeBiased  drawMode = iota // small values and edges are over-represented
	modeUniform                 // every value is equally likely
	modeText                    // the rune table of Rune: mostly printable ASCII
)

// spanReplay reconnects the old tail when a changed generator span closes.
// The span is named by its sequence number, the number of spans begun
// before it, which is stable because all choices before that span are
// unchanged. Its index in spans is not: leaf spans are dropped when they
// close, so a span that is still open, or a leaf that is about to be
// dropped, can sit at the index the span had in the old trace.
type spanReplay struct {
	seq  int32
	tail []uint64
}

// span records which choices one generator consumed. Spans nest like the
// generators that produced them and are the unit the shrinker deletes,
// reorders and replaces. Most draws that consume a single choice and
// nothing else leave no span: the choice itself is the unit.
type span struct {
	label      string
	start, end int32
	parent     int32 // index of the enclosing span, or -1
	depth      int32
	seq        int32 // spans begun before this one in the case
	noshrink   bool  // the shrinker must not change the choices inside
}

// drawRecord is one value the property drew, kept for the report: every
// draw at the top level, and every labeled draw inside a generator.
type drawRecord struct {
	choices int // choices consumed by a top-level draw, for large-case diagnostics
	pc      uintptr
	label   string
	gen     string
	value   any
	depth   int
	// goExpr and goReason hold the value as a Go expression, written when
	// Draw returns so that later changes to a slice or map do not reach
	// it, or the reason there is none. Only top-level draws of a run
	// that writes a JSON report have them.
	goExpr   string
	goReason string
}

type (
	stopTest    struct{}
	discardTest struct{ reason string }
)

// A signature can replace the failure identity, but never its kind.
type failureKind uint8

const (
	failureAssertion failureKind = iota
	failurePanic
	failureStateful
	failureCommandPanic
	failureDeadline
)

// Property is a test case parameterized by the values it draws from t.
type Property func(t *T)

// T is the handle a property receives. It records every choice the
// generators make, offers the reporting methods of testing.TB, and carries
// the size parameter of the current test case.
//
// A property fails when it calls one of the Error, Fatal or Fail methods, or
// when it panics. Skip and Assume discard the current test case instead.
type T struct {
	causal        *causalTrace // opt-in command boundaries, independent of shrink spans
	timing        *caseTiming  // non-nil only for observed cases, including replays
	health        *healthStats
	discardSource string // what discarded the case, for HealthFilter and the note of a saved replay
	discardCall   string // source of the latest discard call; recoverPanic copies it under mu
	name          string

	rng     *rand.Rand // source of fresh choices; nil when replaying
	prefix  []uint64   // choices replayed before falling back to rng or zero
	choices []uint64
	metas   []choiceMeta
	spans   []span
	open    []int       // stack of indices into spans
	realign *spanReplay // shrink-only replay; never used in generation
	spanSeq int32       // spans begun so far, for spanReplay

	size    int
	maxSize int

	draws        []drawRecord
	omitDrawSite bool
	goExprs      bool // write top-level draws as Go expressions for ReportJSON
	savedReplay  bool // record the caller of a user discard during file replay
	labelDepth   int  // labeled draws in progress: the nesting the report shows

	// Statistics of this test case, merged into the run's totals when the
	// case passes.
	labels   []labelRecord // Classify and Collect calls in one shared slice
	samples  []string
	measures []measurement
	covers   []coverRecord

	hasUtility    bool
	moreUtilities []utility
	utilityName   string
	utility       float64

	// recActive and recBudget implement Bounded: the outermost bounded
	// draw of a value sets the budget, and every nested one, of any type,
	// spends it.
	makeBudget *budget // shared by Make and generated code
	recActive  bool
	recBudget  int

	mu            sync.Mutex // guards failed, messages and logs, which may be touched from other goroutines
	failKey       string     // where and how the case first failed; shrinking keeps this failure
	signature     string     // optional case-wide replacement for failKey
	hasSignature  bool
	failKind      failureKind
	failed        bool
	discarded     bool
	discardReason string
	messages      []string
	logs          []string
	panicVal      any
	stack         []byte
	panicText     *string          // panicVal rendered once, shared by the text and JSON reports
	stateful      *statefulFailure // first stateful failure, recorded on the test goroutine
	cleanups      []func()
	onFail        []func()
	onFailRan     bool
}

type labelKind uint8

const (
	labelClassifyTrue labelKind = iota
	labelClassifyFalse
	labelCollect
)

type labelRecord struct {
	text string
	kind labelKind
}

type measurement struct {
	name  string
	value float64
}

type coverRecord struct {
	label string
	pct   float64
	hit   bool
}

func newT(name string, prefix []uint64, size, maxSize int, rng *rand.Rand) *T {
	n := max(len(prefix), 64)
	return &T{
		name: name, rng: rng, prefix: prefix, size: size, maxSize: maxSize,
		choices: make([]uint64, 0, n),
		metas:   make([]choiceMeta, 0, n),
		spans:   make([]span, 0, n/2),
	}
}

// draw records the next choice in [0, max] and returns it. While a prefix is
// being replayed the recorded choice is clamped to max; once the prefix and
// the random source are exhausted, every choice is 0, the simplest value.
func (t *T) draw(max uint64, meta choiceMeta, mode drawMode) uint64 {
	var v uint64
	switch i := len(t.choices); {
	case i < len(t.prefix):
		v = min(t.prefix[i], max)
	case t.rng != nil:
		v = fresh(t.rng, max, mode, t.size, t.maxSize)
	}
	t.choices = append(t.choices, v)
	t.metas = append(t.metas, meta)
	return v
}

// drawBool records a boolean choice that is true with probability p when it
// is generated afresh. False is the simpler value.
func (t *T) drawBool(p float64) bool {
	var v uint64
	switch i := len(t.choices); {
	case i < len(t.prefix):
		v = min(t.prefix[i], 1)
	case t.rng != nil:
		if t.rng.Float64() < p {
			v = 1
		}
	}
	t.choices = append(t.choices, v)
	t.metas = append(t.metas, flagMeta)
	return v == 1
}

// drawIndex records an index into weights. When generated afresh the index
// is sampled proportionally to its weight; an index with weight 0 is never
// generated but can be reached by shrinking.
func (t *T) drawIndex(weights []int, total int) int {
	n := uint64(len(weights) - 1)
	var v uint64
	switch i := len(t.choices); {
	case i < len(t.prefix):
		v = min(t.prefix[i], n)
	case t.rng != nil:
		r := t.rng.IntN(total)
		for k, w := range weights {
			if r < w {
				v = uint64(k)
				break
			}
			r -= w
		}
	}
	t.choices = append(t.choices, v)
	t.metas = append(t.metas, flagMeta)
	return int(v)
}

// forced records a choice whose value the generator dictates, for example
// the decision to continue a list that is still below its minimum length.
// Recording it keeps the sequence aligned with the one a free draw produces.
func (t *T) forced(v uint64) {
	t.choices = append(t.choices, v)
	t.metas = append(t.metas, flagMeta)
}

func (t *T) beginSpan(label string) {
	parent, depth := int32(-1), int32(0)
	if n := len(t.open); n > 0 {
		parent = int32(t.open[n-1])
		depth = t.spans[parent].depth + 1
		if depth > maxSpanDepth {
			t.discardGenerator("generator nesting limit", fmt.Sprintf("generators nested more than %d levels deep in %s; bound the recursion, for example with Sized", maxSpanDepth, label))
		}
	}
	t.spans = append(t.spans, span{label: label, start: int32(len(t.choices)), end: -1, parent: parent, depth: depth, seq: t.spanSeq})
	t.spanSeq++
	t.open = append(t.open, len(t.spans)-1)
}

func (t *T) endSpan() {
	t.finishSpan(false)
}

func (t *T) finishSpan(keepLeaf bool) {
	n := len(t.open)
	i := t.open[n-1]
	t.open = t.open[:n-1]
	t.spans[i].end = int32(len(t.choices))
	if t.realign != nil && t.realign.seq == t.spans[i].seq {
		t.prefix = append(append([]uint64(nil), t.choices...), t.realign.tail...)
		t.realign = nil
	}
	// Drop small leaf spans unless the shrinker needs their boundaries.
	if !keepLeaf && i == len(t.spans)-1 && t.spans[i].end-t.spans[i].start <= 1 && !t.spans[i].noshrink {
		t.spans = t.spans[:i]
	}
}

func (t *T) closeSpans() {
	for len(t.open) > 0 {
		t.endSpan()
	}
}

// execute runs prop against t, turning the control-flow panics of FailNow and
// Skip into state and recording any other panic as a failure.
func (t *T) execute(prop Property) {
	defer t.applySignature()
	defer t.closeSpans()
	defer t.runCleanups()
	defer t.recoverPanic()
	prop(t)
}

// recoverPanic must be deferred directly. Capture the body's outcome before
// cleanup starts, and each cleanup's outcome before the next callback runs.
// A discard cannot hide a failure, and the first failure keeps its identity.
// The first discard keeps its reason too: it stopped the property, and a
// cleanup that discards afterwards does not replace it.
func (t *T) recoverPanic() {
	rec := recover()
	t.mu.Lock()
	defer t.mu.Unlock()
	switch rec := rec.(type) {
	case nil:
	case stopTest:
		t.mark(failureAssertion, "")
	case discardTest:
		if !t.failed && !t.discarded {
			t.discarded = true
			t.discardReason = rec.reason
			t.discardSource = t.discardCall
		}
	default:
		stack := debug.Stack()
		if t.panicVal == nil {
			t.panicVal = rec
			t.stack = stack
		}
		t.mark(failurePanic, panicKey(rec, stack))
	}
}

// panicKey names a panic by its type and the first frame outside this
// package, so that a panic at one site counts as the same failure whatever
// value it carried.
func panicKey(rec any, stack []byte) string {
	frames := userFrames(stack, 1, false)
	if len(frames) == 0 {
		return fmt.Sprintf("panic %T", rec)
	}
	return fmt.Sprintf("panic %T at %s", rec, strings.Fields(frames[0])[0])
}

// runCleanups runs every registered callback, last first, including those
// registered while cleaning up. A callback that panics does not stop the
// others; each outcome is recorded without replacing an earlier failure.
func (t *T) runCleanups() {
	for len(t.cleanups) > 0 {
		n := len(t.cleanups)
		f := t.cleanups[n-1]
		t.cleanups = t.cleanups[:n-1]
		func() {
			defer t.recoverPanic()
			f()
		}()
	}
}

func (t *T) discard(reason string) { t.discardFrom("", reason) }

// discardFrom discards the case and notes source, the text that names the
// discard in HealthFilter and in the note of a discarded saved replay. The
// source stays out of the panic value, which Recover hands to the property
// and which must not depend on the phase of the run.
func (t *T) discardFrom(source, reason string) {
	t.mu.Lock()
	t.discardCall = source
	t.mu.Unlock()
	panic(discardTest{reason: reason})
}

// A short generator name groups search discards for HealthFilter.
// On a saved replay the reason already describes the generator.
func (t *T) discardGenerator(name, reason string) {
	if t.health == nil {
		name = ""
	}
	t.discardFrom(name, reason)
}

// Name returns the name of the test that called Check.
func (t *T) Name() string { return t.name }

// Helper exists so that *T satisfies interfaces modeled on testing.TB. It
// does nothing.
func (t *T) Helper() {}

// Size returns the size parameter of the current test case. Sizes start at
// the configured start size and grow by one per passing case up to the
// maximum; collection generators scale their lengths with it.
func (t *T) Size() int { return t.size }

// Signature names this case's failure identity, replacing the assertion site,
// panic type and site, or stateful command check. Shrinking, MaxFailures, saved
// file suffixes and HealthFlaky all use this identity. Use stable names for
// causes, rather than names containing the generated values.
//
// It may be called before or after a failure. The last call wins, including
// calls in deferred functions and Cleanup callbacks; an empty name is valid.
// Conjunction shares one T, so calls in any sub-property name the whole case,
// even when another sub-property failed first. Passing cases ignore the name.
func (t *T) Signature(name string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.signature, t.hasSignature = name, true
}

// The prefix separates user names from automatic identities, even if a name
// happens to be a file and line or a stateful check description.
const signaturePrefix = "\x00signature:"

func (t *T) applySignature() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.failed && t.hasSignature {
		t.failKey = signaturePrefix + t.signature
	}
}

// Errorf records a failure and continues the test case.
func (t *T) Errorf(format string, args ...any) {
	t.fail(fmt.Sprintf(format, args...))
}

// Error records a failure and continues the test case.
func (t *T) Error(args ...any) {
	t.fail(fmt.Sprint(args...))
}

func (t *T) fail(msg string) { t.failAt(failureAssertion, callerKey(), msg) }

// failAt records a failure under the given identity. The first failure of a
// case fixes its identity; later ones only add messages.
func (t *T) failAt(kind failureKind, key, msg string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.mark(kind, key)
	t.messages = append(t.messages, msg)
}

// fatalAt records a failure under the given identity and stops the case.
func (t *T) fatalAt(kind failureKind, key, msg string) {
	t.failAt(kind, key, msg)
	panic(stopTest{})
}

// mark records the kind and identity of the first failure. The caller holds t.mu.
func (t *T) mark(kind failureKind, key string) {
	if !t.failed {
		t.failKind, t.failKey = kind, key
	}
	t.failed = true
	t.discarded = false
	t.discardReason = ""
	t.discardSource = ""
}

// callerKey names the first frame outside this package and the runtime,
// which is where the property decided to fail. The shrinker uses it to tell
// one failure from another.
func callerKey() string {
	var pcs [32]uintptr
	n := runtime.Callers(2, pcs[:])
	frames := runtime.CallersFrames(pcs[:n])
	for {
		f, more := frames.Next()
		if f.Function != "" && !internalFrame(f.Function, f.File) {
			return fmt.Sprintf("%s:%d", f.File, f.Line)
		}
		if !more {
			return ""
		}
	}
}

// internalFrame reports whether a stack frame belongs to this package or to
// the runtime rather than to the code under test. Test files of this package
// count as code under test, so that its own tests exercise the same paths
// as a user's.
func internalFrame(fn, file string) bool {
	if strings.HasPrefix(fn, "runtime.") || strings.HasPrefix(fn, "runtime/debug.") {
		return true
	}
	return strings.HasPrefix(fn, "go.ymotongpoo.com/pbt.") && !strings.HasSuffix(file, "_test.go")
}

// Fatalf records a failure and stops the test case.
func (t *T) Fatalf(format string, args ...any) {
	t.Errorf(format, args...)
	t.FailNow()
}

// Fatal records a failure and stops the test case.
func (t *T) Fatal(args ...any) {
	t.Error(args...)
	t.FailNow()
}

// Fail marks the test case as failed and continues.
func (t *T) Fail() {
	key := callerKey()
	t.mu.Lock()
	defer t.mu.Unlock()
	t.mark(failureAssertion, key)
}

// FailNow marks the test case as failed and stops it. It must be called from
// the goroutine running the property.
func (t *T) FailNow() {
	t.Fail()
	panic(stopTest{})
}

// Failed reports whether the test case has failed.
func (t *T) Failed() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.failed
}

// Logf records a message that is shown when the test case is the reported
// counterexample.
func (t *T) Logf(format string, args ...any) {
	t.log(fmt.Sprintf(format, args...))
}

// Log records a message that is shown when the test case is the reported
// counterexample.
func (t *T) Log(args ...any) {
	t.log(fmt.Sprint(args...))
}

func (t *T) log(msg string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.logs = append(t.logs, msg)
}

// Skip discards the test case; it counts neither as passed nor as failed.
func (t *T) Skip(args ...any) { t.discardUser("Skip", fmt.Sprint(args...)) }

// Skipf discards the test case; it counts neither as passed nor as failed.
func (t *T) Skipf(format string, args ...any) { t.discardUser("Skipf", fmt.Sprintf(format, args...)) }

// SkipNow discards the test case; it counts neither as passed nor as failed.
func (t *T) SkipNow() { t.discardUser("SkipNow", "skipped") }

// Assume discards the test case unless cond holds. It is the equivalent of
// PropEr's ?IMPLIES. Check gives up when too many cases are discarded.
func (t *T) Assume(cond bool) {
	if !cond {
		t.discardUser("Assume", "assumption failed")
	}
}

// Cleanup registers f to run after the test case, whether it passed or not.
func (t *T) Cleanup(f func()) { t.cleanups = append(t.cleanups, f) }

// OnFail registers f to run when this test case is reported as the
// counterexample, after shrinking. It is the equivalent of PropEr's
// ?WHENFAIL. Output written with Logf inside f appears in the report.
func (t *T) OnFail(f func()) { t.onFail = append(t.onFail, f) }

// Collect records v for the statistics that Check prints when the property
// passes, as PropEr's collect/2 does. Values are grouped by their %v text.
// Every call counts, including repeated labels within a case, so the share
// relative to passing cases can exceed 100%.
func (t *T) Collect(v any) {
	t.labels = append(t.labels, labelRecord{text: fmt.Sprint(v), kind: labelCollect})
}

// Classify counts label in the statistics when cond holds, as PropEr's
// classify/3 does.
// Each true call counts, including repeated labels within a case; see Collect.
// Observations also records labels classified only with false.
func (t *T) Classify(cond bool, label string) {
	if cond {
		t.labels = append(t.labels, labelRecord{text: label, kind: labelClassifyTrue})
	} else if t.timing != nil {
		t.labels = append(t.labels, labelRecord{text: label, kind: labelClassifyFalse})
	}
}

// Aggregate records samples, as PropEr's aggregate/2 does with a list. Their
// shares are reported relative to all samples rather than to the cases; use
// it for the names of the commands a stateful test ran.
func (t *T) Aggregate(values ...any) {
	for _, v := range values {
		t.samples = append(t.samples, fmt.Sprint(v))
	}
}

// Measure records a numeric sample under name; Check prints its minimum,
// average and maximum, as PropEr's measure/3 does.
func (t *T) Measure(name string, value float64) {
	t.measures = append(t.measures, measurement{name: name, value: value})
}

// Cover declares that the cases for which cond holds must make up at least
// pct percent of all passing cases, as QuickCheck's cover does. A case
// counts once per label however often it calls Cover. Check warns when the
// observed share falls short of pct with 99.7% confidence; with the
// CheckCoverage option it keeps running cases until the share is decided
// either way, and fails on a shortfall or when the evidence stays short.
// A 100% requirement is checked without a statistical interval: it is met
// only if every passing case hits the label.
// pct must lie in (0, 100].
func (t *T) Cover(cond bool, pct float64, label string) {
	if !(pct > 0 && pct <= 100) {
		panic(fmt.Sprintf("pbt: Cover(%q): the required share must lie in (0, 100], not %v", label, pct))
	}
	t.covers = append(t.covers, coverRecord{label: label, pct: pct, hit: cond})
}

// panicString renders panicVal with %v once, so that the text and JSON
// reports show the same text even if the value's String method changes.
func (t *T) panicString() string {
	if t.panicText == nil {
		text := fmt.Sprintf("%v", t.panicVal)
		t.panicText = &text
	}
	return *t.panicText
}

// runOnFail runs the reported case's OnFail callbacks once.
func (t *T) runOnFail() {
	if t.onFailRan {
		return
	}
	t.onFailRan = true
	for _, f := range t.onFail {
		func() {
			defer func() {
				if rec := recover(); rec != nil {
					t.Logf("OnFail callback panicked: %v", rec)
				}
			}()
			f()
		}()
	}
}

// discardUser records the caller for search health checks and saved replays.
func (t *T) discardUser(method, reason string) {
	var source string
	if t.health != nil || t.savedReplay {
		source = method + " at " + filepath.Base(callerKey())
	}
	t.discardFrom(source, reason)
}
