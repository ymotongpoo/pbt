// SPDX-FileCopyrightText: 2026 Yoshi Yamaguchi <ymotongpoo@gmail.com>
// SPDX-License-Identifier: Apache-2.0

package pbt

import "fmt"

// Failure describes one counterexample after [CheckFails] has shrunk it.
type Failure struct {
	Report       string      // Console report for this case, including the command to rerun the test.
	Messages     []string    // Errors recorded on the case, including those from [T.OnFail].
	Signature    string      // Name set by [T.Signature], if any.
	HasSignature bool        // True even when the name was explicitly set to "".
	Kind         FailureKind // Cause of the first failure in the final case.
}

// FailureKind identifies how a case failed, independently of [T.Signature].
// The zero value does not identify a failure.
type FailureKind int

const (
	// FailureAssertion means the case called a failing method of [T].
	FailureAssertion FailureKind = iota + 1
	// FailurePanic means the property panicked outside a command's Run.
	// This includes panics in Pre, Post and Next, and panics caught by [NoPanic].
	FailurePanic
	// FailurePrecondition means a command's Pre returned false at execution time.
	FailurePrecondition
	// FailurePostcondition means a command's Post returned an error.
	FailurePostcondition
	// FailureCommandPanic means a command's Run panicked in a sequential
	// or parallel program.
	FailureCommandPanic
	// FailureNoInterleaving means no interleaving of a parallel program's
	// branches explains the observed results.
	FailureNoInterleaving
	// FailureDeadline means the property took longer than its [Deadline].
	FailureDeadline
)

// String returns the Go constant name of k.
func (k FailureKind) String() string {
	switch k {
	case FailureAssertion:
		return "FailureAssertion"
	case FailurePanic:
		return "FailurePanic"
	case FailurePrecondition:
		return "FailurePrecondition"
	case FailurePostcondition:
		return "FailurePostcondition"
	case FailureCommandPanic:
		return "FailureCommandPanic"
	case FailureNoInterleaving:
		return "FailureNoInterleaving"
	case FailureDeadline:
		return "FailureDeadline"
	default:
		return fmt.Sprintf("FailureKind(%d)", int(k))
	}
}

// CheckFails checks that prop can find a bug, for example when run against
// a deliberately faulty implementation. It returns shrunk counterexamples
// in discovery order without reporting them as errors through tb. It returns
// one by default and up to n with [MaxFailures](n). A panic also counts, so
// check the Kind and, when appropriate, the signature or messages.
//
// If no case fails, CheckFails calls tb.Errorf and returns nil. Check the
// length before indexing the result. Run errors such as a configuration
// error, too many discards, missed coverage or a failed health check still
// reach tb. Finding a counterexample satisfies the expectation. The
// enclosing test can still fail, for example if pbt cannot write the
// report or gives up while looking for a second counterexample.
//
// [ReportJSON] records the expectation on every run. A nonempty failures
// array means CheckFails found a counterexample. A nonempty errors array
// means it called tb.Errorf. Both can occur in the same report. [Verbose]
// logs one summary when CheckFails returns one or more counterexamples.
//
// The search uses [Seed](1) and the usual defaults unless opts override
// them. CheckFails ignores -pbt.seed, -pbt.checks, -pbt.startsize,
// -pbt.maxsize, -pbt.searchsteps, -pbt.budget, -pbt.failures and
// -pbt.coverage. It also ignores the environment variables of the first
// seven: PBT_SEED, PBT_CHECKS, PBT_STARTSIZE, PBT_MAXSIZE, PBT_SEARCHSTEPS,
// PBT_BUDGET and PBT_FAILURES. An explicit [CoverageGuided] still enables
// coverage guidance. Shrink time, causality, health checks, verbosity, JSON
// reports and observations follow the same options, flags and variables as
// [Check]: PBT_SHRINKTIME and PBT_V apply. A value that does not parse in
// any variable that [Check] lists is a configuration error.
//
// CheckFails never saves or reads counterexample files. [TestdataDir],
// [NoSave], [NoReplay], [ReplayFile], -pbt.nosave, PBT_NOSAVE and
// -pbt.replay have no effect. Stability replay and shrinking still run in
// memory. The reproduction command runs the test without any -pbt.* flags.
func CheckFails(tb TB, prop Property, opts ...Option) []Failure {
	tb.Helper()
	var failures []Failure
	// Apply the test's options between the search defaults and the file
	// policy. Leave the caller's option slice intact.
	options := make([]Option, 0, len(opts)+2)
	options = append(options, func(c *config) {
		c.seed, c.hasSeed = 1, true
		c.checks, c.maxFailures = defaultChecks, 1
		c.startSize, c.maxSize = defaultStartSize, defaultMaxSize
		c.search, c.budget, c.coverage = defaultSearchSteps, 0, false
	})
	options = append(options, opts...)
	options = append(options, func(c *config) {
		c.noSave, c.noReplay, c.replayFile = true, true, ""
		c.captureCase = func(f Failure) { failures = append(failures, f) }
	})
	Check(tb, prop, options...)
	return failures
}

// Log once after reporting all counterexamples, including any found during shrinking.
func (r *runner) logExpectedFailures(passed, count int) {
	if r.cfg.captureCase == nil || !r.cfg.verbose || count == 0 {
		return
	}
	r.tb.Helper()
	if count == 1 {
		r.tb.Logf("[pbt] failed as expected after %d passed checks (seed 0x%x)", passed, r.cfg.seed)
	} else {
		r.tb.Logf("[pbt] failed as expected with %d failures after %d passed checks (seed 0x%x)", count, passed, r.cfg.seed)
	}
}
