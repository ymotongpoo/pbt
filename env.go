// SPDX-FileCopyrightText: 2026 Yoshi Yamaguchi <ymotongpoo@gmail.com>
// SPDX-License-Identifier: Apache-2.0

package pbt

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"
	"sync/atomic"
	"time"
)

// suiteSettings holds the values that ten settings have before the options
// of a call apply: what the command line and the environment give to every
// Check of a run. The value of a setting is the flag when the command line
// set it, else the PBT_* variable when it is set, else the current value of
// the flag variable.
type suiteSettings struct {
	checks      int
	seed        uint64
	budget      time.Duration
	startSize   int
	maxSize     int
	search      int
	shrinkTime  time.Duration
	maxFailures int
	noSave      bool
	verbose     bool

	// Whether the variable is set, for the four settings that the reproduce
	// command repeats.
	envChecks, envStartSize, envMaxSize, envSearch bool
}

// readSuiteSettings reads the ten PBT_* variables, one for each flag that
// fits a setting for a whole module. The name of a variable is the name of
// its flag in upper case: -pbt.<name> corresponds to PBT_<NAME>.
//
// newConfig calls it for every Check, and nothing reads the variables at
// initialization. go test records the variables that a test binary reads
// only after the tests have started, and it reuses a cached result only
// when the recorded variables still have their values. A read in init or in
// a package-level variable would leave them out of that record, and a run
// with another value could return the cached result of the old one.
//
// It reads all ten in every call, also the variable of a setting that a
// flag overrides, and an invalid value is an error whatever overrides the
// setting: a job with a broken variable must not pass in silence. The error
// names the first invalid variable in the order below.
func readSuiteSettings() (suiteSettings, error) {
	var (
		s suiteSettings
		e envReader
	)
	s.checks, s.envChecks = setting(&e, "PBT_CHECKS", "pbt.checks", *flagChecks, envInt)
	s.seed, _ = setting(&e, "PBT_SEED", "pbt.seed", *flagSeed, envUint64)
	s.budget, _ = setting(&e, "PBT_BUDGET", "pbt.budget", *flagBudget, envDuration)
	s.startSize, s.envStartSize = setting(&e, "PBT_STARTSIZE", "pbt.startsize", *flagStartSize, envInt)
	s.maxSize, s.envMaxSize = setting(&e, "PBT_MAXSIZE", "pbt.maxsize", *flagMaxSize, envInt)
	s.search, s.envSearch = setting(&e, "PBT_SEARCHSTEPS", "pbt.searchsteps", *flagSearch, envInt)
	s.shrinkTime, _ = setting(&e, "PBT_SHRINKTIME", "pbt.shrinktime", *flagShrinkTime, envDuration)
	s.maxFailures, _ = setting(&e, "PBT_FAILURES", "pbt.failures", *flagFailures, envInt)
	s.noSave, _ = setting(&e, "PBT_NOSAVE", "pbt.nosave", *flagNoSave, envBool)
	s.verbose, _ = setting(&e, "PBT_V", "pbt.v", *flagV, envBool)
	return s, e.err
}

// envReader keeps the first invalid variable of one readSuiteSettings call.
type envReader struct{ err error }

// setting returns the value of one setting before the options apply, and
// whether its variable is set. A variable that is unset or empty has no
// effect. flagValue is the current value of the flag variable, and parse
// reads the text as package flag reads the value of the flag.
func setting[V any](e *envReader, variable, flagName string, flagValue V, parse func(string) (V, error)) (v V, set bool) {
	text := os.Getenv(variable)
	if text == "" {
		return flagValue, false
	}
	v, err := parse(text)
	if err != nil {
		if e.err == nil {
			e.err = fmt.Errorf("%s=%q: %v", variable, text, err)
		}
		return flagValue, true
	}
	if flagOnCommandLine(flagName) {
		return flagValue, true
	}
	return v, true
}

// flagOnCommandLine reports whether someone set the flag of that name, also
// to its default value: the command line through flag.Parse, which package
// testing calls before the first test, or the program through flag.Set. A
// test that assigns to the flag variable has not set the flag.
//
// It is a variable so that a test can stand in for the command line:
// nothing unsets a flag, so a test that called flag.Set would change the
// answer for every later test.
var flagOnCommandLine = func(name string) bool { return flagWasSet[name].Load() }

// flagWasSet holds, for each flag that has a variable, whether someone set
// the flag. init fills the map, and it does not change afterwards.
var flagWasSet = map[string]*atomic.Bool{}

// pbt keeps this record itself and does not ask flag.Visit. flag.Visit
// walks a map that flag.Set writes for every flag of the program, so a
// Check that ran while a test set an unrelated flag would be a data race.
func init() {
	recordFlag("pbt.checks", flagChecks)
	recordFlag("pbt.seed", flagSeed)
	recordFlag("pbt.budget", flagBudget)
	recordFlag("pbt.startsize", flagStartSize)
	recordFlag("pbt.maxsize", flagMaxSize)
	recordFlag("pbt.searchsteps", flagSearch)
	recordFlag("pbt.shrinktime", flagShrinkTime)
	recordFlag("pbt.failures", flagFailures)
	recordFlag("pbt.nosave", flagNoSave)
	recordFlag("pbt.v", flagV)
}

// recordFlag makes the flag of that name record that someone sets it. The
// flag variable gives the type of the flag.
func recordFlag[V settingType](name string, variable *V) {
	flagWasSet[name] = wrapFlag(flag.Lookup(name), variable)
}

// wrapFlag puts a recordedFlag around the value of f and returns its record.
func wrapFlag[V settingType](f *flag.Flag, _ *V) *atomic.Bool {
	set := new(atomic.Bool)
	var value flag.Value = recordedFlag[V]{f.Value, set}
	if boolean, ok := value.(recordedFlag[bool]); ok {
		value = recordedBoolFlag{boolean}
	}
	f.Value = value
	return set
}

type settingType interface {
	int | uint64 | time.Duration | bool
}

// recordedFlag is the flag.Value of a flag that has a variable. It passes
// every call on to the value that package flag made for the flag, and
// records that a Set succeeded. In every other way it behaves as the value
// that it holds, so that a program sees the flags of pbt as before.
type recordedFlag[V settingType] struct {
	flag.Value
	set *atomic.Bool
}

// recordedBoolFlag is the recordedFlag of a boolean flag. Only a boolean
// flag has the method IsBoolFlag, as among the values of package flag.
type recordedBoolFlag struct{ recordedFlag[bool] }

// IsBoolFlag lets the command line give the flag without a value.
func (recordedBoolFlag) IsBoolFlag() bool { return true }

func (f recordedFlag[V]) Set(text string) error {
	if err := f.Value.Set(text); err != nil {
		return err
	}
	f.set.Store(true)
	return nil
}

// String also answers for the zero recordedFlag. Package flag calls String
// on a zero value of the type to decide whether a help text shows the
// default of the flag.
func (f recordedFlag[V]) String() string {
	if f.Value == nil {
		var zero V
		return fmt.Sprint(zero)
	}
	return f.Value.String()
}

// Get keeps the value a flag.Getter.
func (f recordedFlag[V]) Get() any { return f.Value.(flag.Getter).Get() }

// Type names the type of the flag for github.com/spf13/pflag, to which a
// program can add the flags of package flag. pflag derives the name from
// the type of a value of package flag, "int" from its intValue, unless the
// value has this method. Without it, pflag would name the flag after the
// wrapper: its typed getters would refuse the flag, and its help text
// would show that name.
func (f recordedFlag[V]) Type() string {
	var zero V
	switch any(zero).(type) {
	case bool:
		return "bool"
	case time.Duration:
		return "duration"
	case uint64:
		return "uint64"
	}
	return "int"
}

func envInt(text string) (int, error) {
	v, err := strconv.ParseInt(text, 0, strconv.IntSize)
	return int(v), numberReason(err, "integer")
}

func envUint64(text string) (uint64, error) {
	v, err := strconv.ParseUint(text, 0, 64)
	return v, numberReason(err, "unsigned integer")
}

func envDuration(text string) (time.Duration, error) {
	v, err := time.ParseDuration(text)
	if err != nil {
		return 0, errors.New("invalid duration (write a number with a unit, such as 30s)")
	}
	return v, nil
}

func envBool(text string) (bool, error) {
	v, err := strconv.ParseBool(text)
	if err != nil {
		return false, errors.New("invalid boolean (write true or false)")
	}
	return v, nil
}

// numberReason words an error of strconv without the value, which the
// message of setting already quotes.
func numberReason(err error, kind string) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, strconv.ErrRange):
		return fmt.Errorf("%s out of range", kind)
	default:
		return fmt.Errorf("invalid %s", kind)
	}
}
