// SPDX-FileCopyrightText: 2026 Yoshi Yamaguchi <ymotongpoo@gmail.com>
// SPDX-License-Identifier: Apache-2.0

package pbt

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// defaultReportDepth is how many levels of nested labeled draws a report
// lists under a top-level draw; the ReportDepth option changes it.
const defaultReportDepth = 3

// defaultValueLimit is how many characters of one drawn value a report
// shows before it cuts the text; the ReportLimit option changes it.
const defaultValueLimit = 2000

func (r *runner) reproduceCommand(path string) string {
	parts := strings.Split(r.tb.Name(), "/")
	for i, p := range parts {
		parts[i] = "^" + regexp.QuoteMeta(p) + "$"
	}
	command := "go test -run " + shellQuote(strings.Join(parts, "/"))
	if r.cfg.captureCase != nil {
		// CheckFails takes its search settings from the test and ignores replay files.
		return command
	}
	if path != "" {
		command += " -pbt.replay=" + shellQuote(path)
	} else {
		command += fmt.Sprintf(" -pbt.seed=0x%x", r.cfg.seed)
		// Test options apply again on rerun, so repeat a setting only when
		// the run used the value that the flag or the variable gave. A value
		// equal to the default is repeated too when the variable is set: the
		// command then gives the same run in a shell that still has the
		// variable, where a flag wins over it.
		suite := r.cfg.suite
		addFlag := func(name string, effective, suiteValue, defaultValue int, envSet bool) {
			if effective == suiteValue && (suiteValue != defaultValue || envSet) {
				command += fmt.Sprintf(" -pbt.%s=%d", name, effective)
			}
		}
		addFlag("checks", r.cfg.checks, suite.checks, defaultChecks, suite.envChecks)
		addFlag("startsize", r.cfg.startSize, suite.startSize, defaultStartSize, suite.envStartSize)
		addFlag("maxsize", r.cfg.maxSize, suite.maxSize, defaultMaxSize, suite.envMaxSize)
		addFlag("searchsteps", r.cfg.search, suite.search, defaultSearchSteps, suite.envSearch)
	}
	if r.cfg.maxFailures > 1 {
		command += fmt.Sprintf(" -pbt.failures=%d", r.cfg.maxFailures)
	}
	return command
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }

// report delivers only final counterexamples. Run errors, such as a coverage
// shortfall, go directly to the test handle even when capturing failures.
func (r *runner) report(t *T, headline string, trailer []string) {
	r.tb.Helper()
	// OnFail can add messages, but the case's identity is already fixed.
	signature, named := t.signature, t.hasSignature
	if r.output != nil {
		r.outputStatus("failed")
		r.output.report.Failures = append(r.output.report.Failures, r.caseReport(t, headline))
		r.outputHealth()
	}
	trailer = append([]string(nil), trailer...)
	for _, n := range r.healthNotes() {
		trailer = append(trailer, healthLine(n, false))
	}
	trailer = append(trailer, r.causality...)
	r.causality = nil
	report := r.format(t, headline, trailer)
	if capture := r.cfg.captureCase; capture != nil {
		capture(Failure{
			Report: report, Messages: slices.Clone(t.messages),
			Signature: signature, HasSignature: named, Kind: t.failKind,
		})
		return
	}
	r.tb.Errorf("%s", report)
}

// format renders a test case: the headline, every value the property drew,
// its logs, errors, panic and the trailer lines.
func (r *runner) format(t *T, headline string, trailer []string) string {
	t.runOnFail()
	var b strings.Builder
	fmt.Fprintf(&b, "[pbt] %s (size %d)\n", headline, t.size)
	if strings.HasPrefix(t.failKey, signaturePrefix) {
		fmt.Fprintf(&b, "[pbt] failure %s\n", failureIdentity(t.failKey))
	}
	for i := 0; i < t.utilityCount(); i++ {
		u := t.utilityAt(i)
		fmt.Fprintf(&b, "[pbt] utility %s = %s\n", u.name, formatNum(u.value))
	}
	omitted := 0
	for _, d := range t.draws {
		if d.depth > r.cfg.reportDepth {
			omitted++
			continue
		}
		indent := strings.Repeat("  ", d.depth)
		fmt.Fprintf(&b, "[pbt] %s%s\n", indent, strings.ReplaceAll(formatDrawSite(d, r.cfg.valueLimit, r.cfg.verbose), "\n", "\n[pbt]   "+indent))
	}
	if omitted > 0 {
		fmt.Fprintf(&b, "[pbt] (%d labeled draws nested deeper than %d levels omitted; raise the depth with ReportDepth)\n", omitted, r.cfg.reportDepth)
	}
	for _, l := range t.logs {
		fmt.Fprintf(&b, "[pbt] log: %s\n", l)
	}
	for _, m := range t.messages {
		fmt.Fprintf(&b, "[pbt] error: %s\n", m)
	}
	if t.panicVal != nil {
		fmt.Fprintf(&b, "[pbt] panic: %s\n", t.panicString())
		for _, fr := range userFrames(t.stack, 8, r.cfg.verbose) {
			fmt.Fprintf(&b, "[pbt]   %s\n", fr)
		}
	}
	for _, line := range trailer {
		fmt.Fprintf(&b, "[pbt] %s\n", line)
	}
	return strings.TrimRight(b.String(), "\n")
}

func formatDraw(d drawRecord) string {
	return formatDrawLimit(d, defaultValueLimit)
}

// formatDrawLimit formats a draw, cutting the value text at limit characters
// and saying how much was left out. A limit of 0 means no cut.
func formatDrawLimit(d drawRecord, limit int) string {
	return formatDrawSite(d, limit, false)
}

func renderDrawValue(d drawRecord, limit int) string {
	text := fmt.Sprintf("%#v", d.value)
	if _, ok := d.value.(undrawn); ok {
		text = "(the draw did not finish)"
	}
	return limitReportText(text, limit)
}

func limitReportText(text string, limit int) string {
	if limit > 0 && len(text) > limit {
		cut := text[:limit]
		for !utf8.ValidString(cut) {
			cut = cut[:len(cut)-1]
		}
		text = fmt.Sprintf("%s… (%d more characters; raise the limit with ReportLimit)", cut, utf8.RuneCountInString(text)-utf8.RuneCountInString(cut))
	}
	return text
}

func formatDrawSite(d drawRecord, limit int, verbose bool) string {
	text := renderDrawValue(d, limit)
	return formatDrawHead(d, verbose) + " = " + text
}

func formatDrawHead(d drawRecord, verbose bool) string {
	name := drawName(d)
	head := d.gen
	if name != "" {
		head = fmt.Sprintf("%s (%s)", name, d.gen)
	}
	if site := shortSite(d.pc); site != "" && (verbose || name == "") {
		head += " at " + site
	}
	return head
}

// userFrames extracts "file:line function" entries from a stack trace,
// dropping the runtime and this package unless verbose is set.
func userFrames(stack []byte, limit int, verbose bool) []string {
	lines := strings.Split(string(stack), "\n")
	var out []string
	for i := 1; i+1 < len(lines) && len(out) < limit; i += 2 {
		fn, loc := lines[i], strings.Fields(strings.TrimSpace(lines[i+1]))
		if len(loc) == 0 {
			continue
		}
		file, _, _ := strings.Cut(loc[0], ":")
		if !verbose && (strings.HasPrefix(fn, "panic(") || strings.HasPrefix(fn, "testing.") ||
			internalFrame(fn, file)) {
			continue
		}
		out = append(out, loc[0]+" "+fn)
	}
	return out
}
