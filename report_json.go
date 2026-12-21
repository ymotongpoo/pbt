// SPDX-FileCopyrightText: 2026 Yoshi Yamaguchi <ymotongpoo@gmail.com>
// SPDX-License-Identifier: Apache-2.0

package pbt

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"sync"
	"time"
)

var flagJSON = flag.String("pbt.json", "", "append a JSON run report to this file")

// ReportJSON appends one JSON object and newline to path after each call to
// [Check], [CheckFails] or [CheckExists], as does -pbt.json=path. An empty
// path disables reports. The parent directory must exist.
// Writes use O_APPEND, a process-wide mutex and one Write per line, including
// parallel subtests. This does not coordinate separate processes on filesystems
// that lack atomic append. A write or close error calls TB.Errorf and fails
// the test even when CheckFails found the expected counterexample.
//
// The schema is "go.ymotongpoo.com/pbt/report/v1". Consumers should ignore unknown
// fields. Its fields are:
//   - schema, test, seed (a hexadecimal string) and kind ("check" for Check
//     and CheckFails, "exists" for CheckExists).
//   - expect is "failure" on every CheckFails run, even when no case fails.
//     Check and CheckExists omit this field. Older reports also omit it.
//   - status (passed, failed, gave_up, no_witness or error) records the
//     property run's outcome. The errors array lists messages sent to TB.Errorf.
//     For CheckFails, a nonempty failures array means the expectation was
//     met. The status can be "failed" with no errors when a case fails,
//     or "passed" with an error when all cases pass.
//   - checks_passed, rejected, discards: search-only counts; rejected counts
//     failing candidates, including CheckExists candidates. Replay and shrink
//     evaluations are excluded. A found witness counts as one passed check.
//   - budget_exhausted and durations_seconds with total, search and shrink.
//     Total includes replay and reporting, up to serialization; search includes
//     case execution; shrink includes all failures' or the witness's shrinking.
//   - failures: objects with identity, headline, draws, saved_path, reproduce,
//     messages, logs, panic and stateful.
//     Each draw has label, generator, value (rendered text), depth, go and
//     go_reason. Draws obey ReportLimit and ReportDepth, and preserve duplicates
//     in their original order. Go is an untruncated Go expression of the value
//     as Draw returned it, before the property could change a slice or map in
//     place; value renders the value at the end of the case. A top-level
//     scalar carries a conversion when an untyped constant would declare
//     another type, as in int8(-3). Go is null when go_reason is nested_draw
//     (depth > 0), unfinished_draw, unsupported_type (anything other than
//     bool, string, the integer and float types, and unnamed slices, arrays
//     and maps of supported types), non_finite_float, negative_zero or
//     too_long (over 65,536 bytes). Go_reason is empty when go is set. Go
//     describes this invocation: a report from a later replay holds the
//     replayed value, which differs from the original after a generator
//     change even when the saved case is not stale.
//     Messages and logs contain the report's error and log lines in order,
//     including output from OnFail. Panic is null or contains the rendered value
//     and frames shown in the text report.
//     Stateful is null or describes the first stateful failure. It has mode
//     (sequential or parallel), failure (precondition, postcondition, panic or
//     no_interleaving), branch and step (1-based when applicable, 0 otherwise),
//     command (the call form), error, history (sequential calls or the parallel
//     prefix), branches (one history per branch that ran), and model_state
//     (the logged state or null). A history entry has step, var, call, result
//     and panic. For a panicking call, result is empty and panic holds the
//     rendered value. Otherwise panic is null. ReportLimit applies to stateful
//     results, panic values, errors and model states.
//   - saved_cases: saved files in replay order, starting with ReplayFile or
//     -pbt.replay, then the testdata directory in filename order. Each object
//     has path, source (replay or testdata), and status (fails, passes,
//     discarded, invalid or not_replayed). A discarded replay was skipped by
//     the property or a generator. An invalid file could not be read or
//     decoded. A not_replayed file was listed after the failure limit was
//     reached. Identity is the failure identity for fails, and error is the
//     read or decode error for invalid. Both are empty in other statuses.
//     Stale indicates that the replay differs from the saved draw comments,
//     regardless of health options. It is the draw comparison of HealthStale
//     alone: for a discarded replay, read status. Each cleaned path appears
//     once. NoReplay omits the testdata directory. CheckFails and CheckExists
//     always emit an empty array.
//   - witness: a case object like a failure, present only when CheckExists succeeds.
//   - health: objects with kind (a HealthCheck constant name) and message.
//   - statistics: cases, labels (Classify/Collect counts), classes (Aggregate
//     counts), samples (total Aggregate samples), covers (label to required_percent,
//     hits and verdict: met, unmet or undecided), and measures (name to count,
//     min, max, sum and mean). These follow the search's accumulated statistics;
//     CheckExists accumulates rejected candidates rather than its witness.
//   - objectives: objects with name and best over non-discarded search cases,
//     using Maximize's sign convention
//     (Minimize negates values).
//
// Non-finite statistics or objective numbers are strings: "NaN", "+Inf", "-Inf".
// Strings are not HTML-escaped: <, > and & appear as themselves.
// Empty collections are emitted as [] or {}. Errors before seed selection leave
// seed at its configured value. A report records this invocation's outcome,
// independently of other errors already reported by the enclosing test.
func ReportJSON(path string) Option { return func(c *config) { c.reportJSON = path } }

const reportSchema = "go.ymotongpoo.com/pbt/report/v1"

type jsonDraw struct {
	Label     string  `json:"label"`
	Generator string  `json:"generator"`
	Value     string  `json:"value"`
	Depth     int     `json:"depth"`
	Go        *string `json:"go"`
	GoReason  string  `json:"go_reason"`
	display   string
}
type jsonCase struct {
	Identity  string               `json:"identity"`
	Headline  string               `json:"headline"`
	Draws     []jsonDraw           `json:"draws"`
	SavedPath string               `json:"saved_path"`
	Reproduce string               `json:"reproduce"`
	Messages  []string             `json:"messages"`
	Logs      []string             `json:"logs"`
	Panic     *jsonPanic           `json:"panic"`
	Stateful  *jsonStatefulFailure `json:"stateful"`
}
type jsonSavedCase struct {
	Path     string `json:"path"`
	Source   string `json:"source"`
	Status   string `json:"status"`
	Identity string `json:"identity"`
	Stale    bool   `json:"stale"`
	Error    string `json:"error"`
}
type jsonPanic struct {
	Value  string   `json:"value"`
	Frames []string `json:"frames"`
}
type jsonStatefulFailure struct {
	Mode       string          `json:"mode"`
	Failure    string          `json:"failure"`
	Branch     int             `json:"branch"`
	Step       int             `json:"step"`
	Command    string          `json:"command"`
	Error      string          `json:"error"`
	History    []jsonHistory   `json:"history"`
	Branches   [][]jsonHistory `json:"branches"`
	ModelState *string         `json:"model_state"`
}
type jsonHistory struct {
	Step   int     `json:"step"`
	Var    string  `json:"var"`
	Call   string  `json:"call"`
	Result string  `json:"result"`
	Panic  *string `json:"panic"`
}
type jsonHealth struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
}
type jsonObjective struct {
	Name string `json:"name"`
	Best any    `json:"best"`
}
type jsonCover struct {
	Required float64 `json:"required_percent"`
	Hits     int     `json:"hits"`
	Verdict  string  `json:"verdict"`
}
type jsonMeasure struct {
	Count int `json:"count"`
	Min   any `json:"min"`
	Max   any `json:"max"`
	Sum   any `json:"sum"`
	Mean  any `json:"mean"`
}
type jsonStats struct {
	Cases    int                    `json:"cases"`
	Labels   map[string]int         `json:"labels"`
	Classes  map[string]int         `json:"classes"`
	Samples  int                    `json:"samples"`
	Covers   map[string]jsonCover   `json:"covers"`
	Measures map[string]jsonMeasure `json:"measures"`
}
type jsonDurations struct {
	Total  float64 `json:"total"`
	Search float64 `json:"search"`
	Shrink float64 `json:"shrink"`
}
type jsonReport struct {
	Schema      string          `json:"schema"`
	Test        string          `json:"test"`
	Seed        string          `json:"seed"`
	Kind        string          `json:"kind"`
	Expect      string          `json:"expect,omitempty"`
	Status      string          `json:"status"`
	Errors      []string        `json:"errors"`
	Passed      int             `json:"checks_passed"`
	Rejected    int             `json:"rejected"`
	Discards    int             `json:"discards"`
	BudgetEnded bool            `json:"budget_exhausted"`
	Durations   jsonDurations   `json:"durations_seconds"`
	Failures    []jsonCase      `json:"failures"`
	SavedCases  []jsonSavedCase `json:"saved_cases"`
	Witness     *jsonCase       `json:"witness,omitempty"`
	Health      []jsonHealth    `json:"health"`
	Statistics  jsonStats       `json:"statistics"`
	Objectives  []jsonObjective `json:"objectives"`
}
type runOutput struct {
	report jsonReport
	start  time.Time
	paths  map[string]string
	best   []utility
}

// outputTB records only errors issued by this runner, not other tests sharing TB.
type outputTB struct {
	TB
	output *runOutput
}

func (tb *outputTB) Errorf(format string, args ...any) {
	tb.TB.Helper()
	if tb.output.report.Status == "passed" {
		tb.output.report.Status = "failed"
	}
	tb.output.report.Errors = append(tb.output.report.Errors, fmt.Sprintf(format, args...))
	tb.TB.Errorf(format, args...)
}
func (r *runner) startOutput() {
	kind := "check"
	if r.exists {
		kind = "exists"
	}
	r.output = &runOutput{start: time.Now(), paths: map[string]string{}, report: jsonReport{
		Schema: reportSchema, Test: r.tb.Name(), Seed: fmt.Sprintf("0x%x", r.cfg.seed), Kind: kind, Status: "passed",
		Errors: []string{}, Failures: []jsonCase{}, SavedCases: []jsonSavedCase{}, Health: []jsonHealth{}, Objectives: []jsonObjective{},
	}}
	if r.cfg.captureCase != nil {
		r.output.report.Expect = "failure"
	}
	r.tb = &outputTB{TB: r.tb, output: r.output}
	if r.cfg.observe != "" {
		r.startObservations()
	}
}
func (r *runner) outputStatus(status string) {
	if r.output != nil {
		r.output.report.Status = status
	}
}
func (r *runner) outputSearchCase(t *T) {
	if !t.discarded {
		for i := 0; i < t.utilityCount(); i++ {
			u := t.utilityAt(i)
			index := -1
			for j, old := range r.output.best {
				if old.name == u.name {
					index = j
					break
				}
			}
			if index < 0 {
				r.output.best = append(r.output.best, u)
			} else if u.value > r.output.best[index].value {
				r.output.best[index] = u
			}
		}
	}
	switch {
	case t.discarded:
		r.output.report.Discards++
	case t.failed:
		r.output.report.Rejected++
	default:
		r.output.report.Passed++
	}
}
func (r *runner) finishOutput() {
	r.tb.Helper()
	out := &r.output.report
	out.BudgetEnded = r.budgetEnded
	out.Statistics = reportStatistics(r.stats)
	if len(out.Failures) == 0 {
		r.outputHealth()
	}
	for _, o := range r.output.best {
		out.Objectives = append(out.Objectives, jsonObjective{o.name, jsonNumber(o.value)})
	}
	out.Durations.Total = time.Since(r.output.start).Seconds()
	if r.observer != nil {
		r.finishObservations()
	}
	if r.cfg.reportJSON != "" {
		if err := appendJSONLine(r.cfg.reportJSON, out); err != nil {
			r.tb.Errorf("[pbt] cannot write JSON report %s: %v", r.cfg.reportJSON, err)
		}
	}
}
func (r *runner) outputHealth() {
	for _, n := range r.healthNotes() {
		note := jsonHealth{n.check.String(), n.text}
		duplicate := false
		for _, old := range r.output.report.Health {
			if old == note {
				duplicate = true
				break
			}
		}
		if !duplicate {
			r.output.report.Health = append(r.output.report.Health, note)
		}
	}
}

// caseReport runs the case's OnFail callbacks first, so that their output
// is in logs; format does not run them again.
func (r *runner) caseReport(t *T, headline string) jsonCase {
	t.runOnFail()
	path := r.output.paths[t.failKey]
	var panicked *jsonPanic
	if t.panicVal != nil {
		frames := userFrames(t.stack, 8, r.cfg.verbose)
		if frames == nil {
			frames = []string{}
		}
		panicked = &jsonPanic{Value: t.panicString(), Frames: frames}
	}
	t.mu.Lock()
	logs := append([]string{}, t.logs...)
	messages := append([]string{}, t.messages...)
	t.mu.Unlock()
	return jsonCase{
		Identity: t.failKey, Headline: headline, Draws: r.caseDraws(t), SavedPath: path, Reproduce: r.reproduceCommand(path),
		Messages: messages, Logs: logs, Panic: panicked, Stateful: reportStateful(t.stateful, r.cfg.valueLimit),
	}
}

func reportStateful(f *statefulFailure, limit int) *jsonStatefulFailure {
	if f == nil {
		return nil
	}
	var kind string
	switch f.kind {
	case FailurePrecondition:
		kind = "precondition"
	case FailurePostcondition:
		kind = "postcondition"
	case FailureCommandPanic:
		kind = "panic"
	case FailureNoInterleaving:
		kind = "no_interleaving"
	}
	branches := make([][]jsonHistory, len(f.branches))
	for i, history := range f.branches {
		branches[i] = reportHistory(history, limit)
	}
	return &jsonStatefulFailure{
		Mode: f.mode, Failure: kind, Branch: f.branch, Step: f.step, Command: f.command,
		Error: limitReportText(f.err, limit), History: reportHistory(f.history, limit),
		Branches: branches, ModelState: limitOptionalReportText(f.modelState, limit),
	}
}

func reportHistory(history []stepHistory, limit int) []jsonHistory {
	out := make([]jsonHistory, 0, len(history))
	for i, h := range history {
		out = append(out, jsonHistory{
			Step: i + 1, Var: h.variable.String(), Call: h.call,
			Result: limitReportText(h.result, limit), Panic: limitOptionalReportText(h.panic, limit),
		})
	}
	return out
}

func limitOptionalReportText(value *string, limit int) *string {
	if value == nil {
		return nil
	}
	limited := limitReportText(*value, limit)
	return &limited
}

// caseDraws is shared with observation traces; rendering never invokes OnFail.
func (r *runner) caseDraws(t *T) []jsonDraw {
	draws := make([]jsonDraw, 0, len(t.draws))
	for _, d := range t.draws {
		if d.depth > r.cfg.reportDepth {
			continue
		}
		label := drawName(d)
		if label == "" {
			label = d.gen
			if site := shortSite(d.pc); site != "" {
				label += " at " + site
			}
		}
		expr, reason := drawGoExpr(d)
		draws = append(draws, jsonDraw{
			Label: label, Generator: d.gen, Value: renderDrawValue(d, r.cfg.valueLimit), Depth: d.depth,
			Go: expr, GoReason: reason, display: formatDrawHead(d, r.cfg.verbose),
		})
	}
	return draws
}

// drawGoExpr gives the go and go_reason fields of a draw. It only reads
// what Draw stored, so observation traces pay nothing for it.
func drawGoExpr(d drawRecord) (*string, string) {
	switch {
	case d.depth > 0:
		return nil, goNestedDraw
	case isUndrawn(d.value):
		return nil, goUnfinishedDraw
	case d.goReason != "":
		return nil, d.goReason
	case d.goExpr == "":
		return nil, ""
	}
	expr := d.goExpr
	return &expr, ""
}
func reportStatistics(st *stats) jsonStats {
	if st == nil {
		st = newStats()
	}
	out := jsonStats{Cases: st.cases, Labels: st.labels, Classes: st.samples, Samples: st.nsamples,
		Covers: map[string]jsonCover{}, Measures: map[string]jsonMeasure{}}
	for label, c := range st.covers {
		verdict := "undecided"
		switch st.status(c) {
		case coverMet:
			verdict = "met"
		case coverUnmet:
			verdict = "unmet"
		}
		out.Covers[label] = jsonCover{c.pct, c.hit, verdict}
	}
	for name, m := range st.measures {
		out.Measures[name] = jsonMeasure{m.count, jsonNumber(m.min), jsonNumber(m.max), jsonNumber(m.sum), jsonNumber(m.sum / float64(m.count))}
	}
	return out
}
func jsonNumber(v float64) any {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return fmt.Sprint(v)
	}
	return v
}

var jsonFileMu sync.Mutex

// appendJSONLine writes value as one line. HTML escaping is off, so that
// Go renderings such as <nil> and &T{...} read as the text report prints them.
func appendJSONLine(path string, value any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(value); err != nil {
		return err
	}
	line := buf.Bytes()
	jsonFileMu.Lock()
	defer jsonFileMu.Unlock()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	n, err := f.Write(line)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if n != len(line) {
		return io.ErrShortWrite
	}
	return closeErr
}

func isUndrawn(v any) bool {
	_, ok := v.(undrawn)
	return ok
}
