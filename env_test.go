// SPDX-FileCopyrightText: 2026 Yoshi Yamaguchi <ymotongpoo@gmail.com>
// SPDX-License-Identifier: Apache-2.0

package pbt

import (
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// commandLine makes pbt see the named flags, and no others, as set on the
// command line until the test ends. flag.CommandLine cannot unset a flag,
// so the tests do not call flag.Set.
func commandLine(t *testing.T, names ...string) {
	t.Helper()
	old := flagOnCommandLine
	t.Cleanup(func() { flagOnCommandLine = old })
	flagOnCommandLine = func(name string) bool { return slices.Contains(names, name) }
}

// setFlagVar gives a flag variable a value until the test ends.
func setFlagVar[V any](t *testing.T, p *V, v V) {
	t.Helper()
	old := *p
	t.Cleanup(func() { *p = old })
	*p = v
}

// suiteDefaults gives a test the settings of a run with no variable and no
// flag: it unsets the ten variables, gives the flag variables the built-in
// defaults and empties the command line. The flags without a variable get
// their defaults too, so that a flag passed to go test does not change what
// a test sees.
func suiteDefaults(t *testing.T) {
	t.Helper()
	clearSuiteEnv(t)
	commandLine(t)
	setFlagVar(t, flagCoverage, false)
	setFlagVar(t, flagCausality, 0)
	setFlagVar(t, flagReplay, "")
	setFlagVar(t, flagWarnHealth, "")
	setFlagVar(t, flagCheckHealth, "")
	setFlagVar(t, flagIgnoreHealth, "")
	setFlagVar(t, flagJSON, "")
	setFlagVar(t, flagObserve, "")
	setFlagVar(t, flagChecks, defaultChecks)
	setFlagVar(t, flagSeed, 0)
	setFlagVar(t, flagBudget, 0)
	setFlagVar(t, flagStartSize, defaultStartSize)
	setFlagVar(t, flagMaxSize, defaultMaxSize)
	setFlagVar(t, flagSearch, defaultSearchSteps)
	setFlagVar(t, flagShrinkTime, defaultShrink)
	setFlagVar(t, flagFailures, 1)
	setFlagVar(t, flagNoSave, false)
	setFlagVar(t, flagV, false)
}

// flagOf returns the name of the flag of a variable: PBT_<NAME> belongs to
// -pbt.<name>.
func flagOf(variable string) string {
	return "pbt." + strings.ToLower(strings.TrimPrefix(variable, "PBT_"))
}

// childEnv returns the environment of a test binary that a test runs as a
// second process: the environment of this process without the variables
// whose names start with PBT_, and then the marker that selects the child.
// A setting or a marker from the shell of a developer does not reach the
// child. Windows does not tell the case of a name apart, so neither does
// the filter.
func childEnv(marker string) []string {
	var env []string
	for _, kv := range os.Environ() {
		if len(kv) < 4 || !strings.EqualFold(kv[:4], "PBT_") {
			env = append(env, kv)
		}
	}
	return append(env, marker+"=1")
}

func TestSuiteVariablesAreNamedAfterFlags(t *testing.T) {
	if len(suiteVariables) != 10 || len(flagWasSet) != 10 {
		t.Fatalf("%d variables and %d recorded flags, want 10 of each", len(suiteVariables), len(flagWasSet))
	}
	for _, name := range suiteVariables {
		if !strings.HasPrefix(name, "PBT_") || flag.Lookup(flagOf(name)) == nil || flagWasSet[flagOf(name)] == nil {
			t.Errorf("%s: no recorded flag -%s", name, flagOf(name))
		}
	}
	// The flags of pbt without a variable keep the values of package flag.
	flag.VisitAll(func(f *flag.Flag) {
		if !strings.HasPrefix(f.Name, "pbt.") {
			return
		}
		_, recorded := f.Value.(interface{ Type() string })
		if _, has := flagWasSet[f.Name]; has != recorded {
			t.Errorf("-%s: recorded = %t, want %t", f.Name, recorded, has)
		}
	})
}

// pbt reads the environment in one place: the function setting, which
// readSuiteSettings calls once for each variable, in the order of the
// table. Only newConfig calls readSuiteSettings, and only Check and
// CheckExists call newConfig. go test records the variables that a test
// reads for its cache, and it does not record a read at initialization, so
// a read anywhere else could leave a variable out of the cache key.
//
// The test follows these calls by name in the files of the package. It
// does not prove that no other path reaches the environment.
func TestEnvironmentIsReadInOnePlace(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var reads, variables, flags []string
	callers := map[string][]string{}
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			where := "the package level"
			if fn, ok := decl.(*ast.FuncDecl); ok {
				where = fn.Name.Name
			}
			ast.Inspect(decl, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.SelectorExpr:
					pkg, ok := n.X.(*ast.Ident)
					if ok && (pkg.Name == "os" || pkg.Name == "syscall") && slices.Contains(
						[]string{"Getenv", "LookupEnv", "Environ", "ExpandEnv", "Expand"}, n.Sel.Name) {
						reads = append(reads, fmt.Sprintf("%s.%s in %s of %s", pkg.Name, n.Sel.Name, where, name))
					}
				case *ast.CallExpr:
					fn, ok := n.Fun.(*ast.Ident)
					if !ok {
						return true
					}
					callers[fn.Name] = append(callers[fn.Name], where)
					if fn.Name == "setting" {
						if len(n.Args) != 5 {
							t.Fatalf("%s: setting has %d arguments", fset.Position(n.Pos()), len(n.Args))
						}
						for i, list := range []*[]string{&variables, &flags} {
							lit, ok := n.Args[i+1].(*ast.BasicLit)
							if !ok {
								t.Fatalf("%s: argument %d is not a literal", fset.Position(n.Pos()), i+2)
							}
							text, err := strconv.Unquote(lit.Value)
							if err != nil {
								t.Fatal(err)
							}
							*list = append(*list, text)
						}
					}
				}
				return true
			})
		}
	}
	if want := []string{"os.Getenv in setting of env.go"}; !slices.Equal(reads, want) {
		t.Errorf("reads of the environment = %q, want %q", reads, want)
	}
	for callee, want := range map[string][]string{
		"setting":           slices.Repeat([]string{"readSuiteSettings"}, len(suiteVariables)),
		"readSuiteSettings": {"newConfig"},
		"newConfig":         {"Check", "CheckExists"},
	} {
		if got := slices.Sorted(slices.Values(callers[callee])); !slices.Equal(got, want) {
			t.Errorf("%s is called in %q, want %q", callee, got, want)
		}
	}
	if !slices.Equal(variables, suiteVariables) {
		t.Errorf("readSuiteSettings reads %q, want %q", variables, suiteVariables)
	}
	for i, variable := range variables {
		if flags[i] != flagOf(variable) {
			t.Errorf("%s is read for -%s, want -%s", variable, flags[i], flagOf(variable))
		}
	}
}

// shownFlag is what a program sees of a flag: the value as a flag.Getter
// gives it, its text, its default, and the name of its type as
// github.com/spf13/pflag derives it from a value of package flag.
type shownFlag struct {
	name      string
	get       any
	text, def string
	kind      string
}

func (want shownFlag) check(t *testing.T, f *flag.Flag) {
	t.Helper()
	if got := f.Value.(flag.Getter).Get(); f.Name != want.name || got != want.get || f.Value.String() != want.text || f.DefValue != want.def {
		t.Errorf("-%s: Get = %v, String = %s, default = %s, want -%s with %v, %s and %s",
			f.Name, got, f.Value, f.DefValue, want.name, want.get, want.text, want.def)
	}
	if kind := f.Value.(interface{ Type() string }).Type(); kind != want.kind {
		t.Errorf("-%s: Type = %s, want %s", f.Name, kind, want.kind)
	}
	// Only a boolean flag has the method IsBoolFlag, as in package flag.
	boolean, ok := f.Value.(interface{ IsBoolFlag() bool })
	if _, wantBool := want.get.(bool); ok != wantBool || ok && !boolean.IsBoolFlag() {
		t.Errorf("-%s: IsBoolFlag exists = %t, want %t", f.Name, ok, wantBool)
	}
	// Package flag prints a zero value of the type of the value to decide
	// whether the help text shows the default.
	zero := reflect.Zero(reflect.TypeOf(f.Value)).Interface().(flag.Value)
	if wantZero := fmt.Sprint(reflect.Zero(reflect.TypeOf(want.get))); zero.String() != wantZero {
		t.Errorf("-%s: the zero value prints %q, want %q", f.Name, zero, wantZero)
	}
}

// A recordedFlag behaves as the value that package flag made, and records
// a Set that succeeded.
func TestRecordedFlag(t *testing.T) {
	fs := flag.NewFlagSet("", flag.ContinueOnError)
	var out strings.Builder
	fs.SetOutput(&out)
	count := fs.Int("count", 5, "a `number` of things")
	seed := fs.Uint64("seed", 0, "a `seed`")
	wait := fs.Duration("wait", 0, "a time to wait, as a `duration`")
	quiet := fs.Bool("quiet", false, "say nothing")
	loud := fs.Bool("loud", false, "say everything")
	sets := []*atomic.Bool{
		wrapFlag(fs.Lookup("count"), count), wrapFlag(fs.Lookup("seed"), seed), wrapFlag(fs.Lookup("wait"), wait),
		wrapFlag(fs.Lookup("quiet"), quiet), wrapFlag(fs.Lookup("loud"), loud),
	}
	// recorded tells which of count, seed, wait, quiet and loud are set.
	recorded := func() (r [5]bool) {
		for i, set := range sets {
			r[i] = set.Load()
		}
		return r
	}

	// An assignment to the flag variable is not a Set.
	*count = 6
	if recorded() != [5]bool{} {
		t.Fatalf("recorded = %v before anyone set a flag", recorded())
	}
	// The program can set a flag before the command line is parsed.
	if err := fs.Set("seed", "0x1c3"); err != nil || fs.Parsed() || *seed != 0x1c3 || recorded() != [5]bool{false, true} {
		t.Fatalf("seed = %#x, recorded = %v, error = %v", *seed, recorded(), err)
	}
	// A boolean flag needs no value, the value of another flag may be the
	// next argument, and the last of two values wins.
	if err := fs.Parse([]string{"-quiet", "-count", "5", "-count=7"}); err != nil {
		t.Fatal(err)
	}
	if *count != 7 || !*quiet || *loud || recorded() != [5]bool{true, true, false, true, false} {
		t.Fatalf("count = %d, quiet = %t, loud = %t, recorded = %v", *count, *quiet, *loud, recorded())
	}
	// A Set that fails is not recorded.
	if err := fs.Set("wait", "30"); err == nil || recorded() != [5]bool{true, true, false, true, false} {
		t.Fatalf("recorded = %v, error = %v, want an error and no record for wait", recorded(), err)
	}
	if err := fs.Set("wait", "30s"); err != nil || *wait != 30*time.Second || recorded() != [5]bool{true, true, true, true, false} {
		t.Fatalf("wait = %s, recorded = %v, error = %v", *wait, recorded(), err)
	}
	// A Set that fails does not take back the record of an earlier Set, and
	// a later Set still reaches the flag.
	if err := fs.Set("count", "many"); err == nil || recorded() != [5]bool{true, true, true, true, false} {
		t.Fatalf("recorded = %v, error = %v, want an error and the record of count", recorded(), err)
	}
	if err := fs.Set("count", "8"); err != nil || *count != 8 {
		t.Fatalf("count = %d, error = %v", *count, err)
	}

	for _, want := range []shownFlag{
		{"count", 8, "8", "5", "int"},
		{"seed", uint64(0x1c3), "451", "0", "uint64"},
		{"wait", 30 * time.Second, "30s", "0s", "duration"},
		{"quiet", true, "true", "false", "bool"},
		{"loud", false, "false", "false", "bool"},
	} {
		want.check(t, fs.Lookup(want.name))
	}
	// The help text shows a default that is not the zero value of the type.
	fs.PrintDefaults()
	const help = "  -count number\n    \ta number of things (default 5)\n" +
		"  -loud\n    \tsay everything\n" +
		"  -quiet\n    \tsay nothing\n" +
		"  -seed seed\n    \ta seed\n" +
		"  -wait duration\n    \ta time to wait, as a duration\n"
	if out.String() != help {
		t.Fatalf("help:\n%s\nwant:\n%s", out.String(), help)
	}
}

// Each of the ten flags of pbt shows its flag variable as before, and a
// Set of the flag reaches the record that flagOnCommandLine reads for its
// name, and no other record.
func TestRecordedFlagsOfPBT(t *testing.T) {
	suiteDefaults(t)
	setFlagVar(t, flagChecks, 7)
	setFlagVar(t, flagSeed, 0x1c3)
	setFlagVar(t, flagBudget, time.Minute)
	setFlagVar(t, flagStartSize, 5)
	setFlagVar(t, flagMaxSize, 60)
	setFlagVar(t, flagSearch, 234)
	setFlagVar(t, flagShrinkTime, 2*time.Minute)
	setFlagVar(t, flagFailures, 3)
	setFlagVar(t, flagNoSave, true)
	setFlagVar(t, flagV, true)
	// The test sets each flag to the value that it has, through the value
	// and not through flag.Set, and gives every record its state back.
	for name, set := range flagWasSet {
		was := set.Swap(false)
		t.Cleanup(func() { flagWasSet[name].Store(was) })
	}
	for i, want := range []shownFlag{
		{"pbt.checks", 7, "7", "100", "int"},
		{"pbt.seed", uint64(0x1c3), "451", "0", "uint64"},
		{"pbt.budget", time.Minute, "1m0s", "0s", "duration"},
		{"pbt.startsize", 5, "5", "1", "int"},
		{"pbt.maxsize", 60, "60", "42", "int"},
		{"pbt.searchsteps", 234, "234", "1000", "int"},
		{"pbt.shrinktime", 2 * time.Minute, "2m0s", "30s", "duration"},
		{"pbt.failures", 3, "3", "1", "int"},
		{"pbt.nosave", true, "true", "false", "bool"},
		{"pbt.v", true, "true", "false", "bool"},
	} {
		if want.name != flagOf(suiteVariables[i]) {
			t.Fatalf("row %d is -%s, want -%s", i, want.name, flagOf(suiteVariables[i]))
		}
		f := flag.Lookup(want.name)
		want.check(t, f)
		if err := f.Value.Set(f.Value.String()); err != nil {
			t.Fatal(err)
		}
		for name, set := range flagWasSet {
			if set.Load() != (name == want.name) {
				t.Errorf("after a Set of -%s, the record of -%s is %t", want.name, name, set.Load())
			}
		}
		flagWasSet[want.name].Store(false)
		want.check(t, f) // the Set changed nothing
	}
}

// A Check under a variable does not race with a program that sets a flag
// of its own. flag.Visit would: it walks the map that flag.Set writes.
// Under -race the detector reports such a race, and without it the runtime
// may stop the binary for a concurrent map iteration and map write.
func TestSuiteVariablesWhileAFlagIsSet(t *testing.T) {
	clearSuiteEnv(t)
	for name, value := range map[string]string{
		"PBT_CHECKS": "7", "PBT_SEED": "7", "PBT_BUDGET": "7s", "PBT_STARTSIZE": "7", "PBT_MAXSIZE": "7",
		"PBT_SEARCHSTEPS": "7", "PBT_SHRINKTIME": "7s", "PBT_FAILURES": "7", "PBT_NOSAVE": "true", "PBT_V": "true",
	} {
		t.Setenv(name, value)
	}
	// The flag of the program is in a flag set that stands in for the
	// command line while the writer runs, so the test leaves no flag set
	// behind. No other test runs meanwhile: this one is not parallel.
	commandLine := flag.CommandLine
	program := flag.NewFlagSet("program", flag.ContinueOnError)
	unrelated := program.Bool("unrelated", false, "a flag of the program")
	flag.CommandLine = program
	stopped := make(chan error, 1)
	go func() {
		for range 5000 {
			if err := flag.Set("unrelated", "true"); err != nil {
				stopped <- err
				return
			}
		}
		stopped <- nil
	}()
	var readErr error
	for range 5000 {
		if _, readErr = readSuiteSettings(); readErr != nil {
			break
		}
	}
	err := <-stopped
	flag.CommandLine = commandLine
	if err != nil || readErr != nil || !*unrelated {
		t.Fatalf("flag.Set: %v, readSuiteSettings: %v, unrelated = %t", err, readErr, *unrelated)
	}
}

// suiteSetting describes one setting for the test of the precedence.
type suiteSetting[V comparable] struct {
	variable string // PBT_<NAME>
	flagVar  *V
	def      V // built-in default
	text     string
	fromEnv  V // what text means; differs from def
	fromFlag V // a value for the flag that differs from fromEnv
	get      func(config) V
	opt      Option
	optText  string // a value of the variable that differs from what opt gives
	fromOpt  V
}

func (s suiteSetting[V]) test(t *testing.T) {
	name := flagOf(s.variable)
	var others []string
	for _, v := range suiteVariables {
		if v != s.variable {
			others = append(others, flagOf(v))
		}
	}
	t.Run(s.variable, func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			env     string // "-" leaves the variable unset
			flag    *V     // value of the flag variable; nil leaves the default
			flags   []string
			opts    []Option
			want    V
			invalid bool
		}{
			{name: "unset", env: "-", want: s.def},
			{name: "variable", env: s.text, want: s.fromEnv},
			{name: "empty variable", env: "", flag: &s.fromFlag, want: s.fromFlag},
			// A test that assigns to the flag variable is not the command line.
			{name: "variable over flag variable", env: s.text, flag: &s.fromFlag, want: s.fromEnv},
			{name: "flag", env: s.text, flag: &s.fromFlag, flags: []string{name}, want: s.fromFlag},
			{name: "flag at its default", env: s.text, flags: []string{name}, want: s.def},
			{name: "flags of other settings", env: s.text, flags: others, want: s.fromEnv},
			{name: "option over variable", env: s.optText, opts: []Option{s.opt}, want: s.fromOpt},
			{name: "option over flag", env: s.optText, flag: &s.fromFlag, flags: []string{name}, opts: []Option{s.opt}, want: s.fromOpt},
			{name: "invalid", env: "ten", invalid: true},
			{name: "invalid under a flag", env: "ten", flags: []string{name}, invalid: true},
			{name: "invalid under an option", env: "ten", opts: []Option{s.opt}, invalid: true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				suiteDefaults(t)
				if tc.env != "-" {
					t.Setenv(s.variable, tc.env)
				}
				if tc.flag != nil {
					setFlagVar(t, s.flagVar, *tc.flag)
				}
				commandLine(t, tc.flags...)
				c, err := newConfig(tc.opts)
				if tc.invalid {
					if err == nil || !strings.HasPrefix(err.Error(), s.variable+`="ten": invalid `) {
						t.Fatalf("error = %v, want one that names %s and its value", err, s.variable)
					}
					return
				}
				if err != nil || s.get(c) != tc.want {
					t.Fatalf("setting = %v, error = %v, want %v", s.get(c), err, tc.want)
				}
			})
		}
	})
}

func TestSuiteVariablePrecedence(t *testing.T) {
	seed := func(c config) uint64 {
		if !c.hasSeed {
			return 0 // the run picked a random seed
		}
		return c.seed
	}
	suiteSetting[int]{"PBT_CHECKS", flagChecks, defaultChecks, "7", 7, 9,
		func(c config) int { return c.checks }, Checks(3), "7", 3}.test(t)
	suiteSetting[uint64]{"PBT_SEED", flagSeed, 0, "0x1c3", 0x1c3, 9,
		seed, Seed(3), "0x1c3", 3}.test(t)
	suiteSetting[time.Duration]{"PBT_BUDGET", flagBudget, 0, "1m30s", 90 * time.Second, time.Hour,
		func(c config) time.Duration { return c.budget }, Budget(time.Second), "1m30s", time.Second}.test(t)
	suiteSetting[int]{"PBT_STARTSIZE", flagStartSize, defaultStartSize, "5", 5, 3,
		func(c config) int { return c.startSize }, Sizes(2, defaultMaxSize), "5", 2}.test(t)
	suiteSetting[int]{"PBT_MAXSIZE", flagMaxSize, defaultMaxSize, "60", 60, 50,
		func(c config) int { return c.maxSize }, Sizes(defaultStartSize, 20), "60", 20}.test(t)
	suiteSetting[int]{"PBT_SEARCHSTEPS", flagSearch, defaultSearchSteps, "234", 234, 99,
		func(c config) int { return c.search }, SearchSteps(12), "234", 12}.test(t)
	suiteSetting[time.Duration]{"PBT_SHRINKTIME", flagShrinkTime, defaultShrink, "2m", 2 * time.Minute, time.Hour,
		func(c config) time.Duration { return c.shrinkTime }, ShrinkTime(time.Second), "2m", time.Second}.test(t)
	suiteSetting[int]{"PBT_FAILURES", flagFailures, 1, "3", 3, 2,
		func(c config) int { return c.maxFailures }, MaxFailures(4), "3", 4}.test(t)
	// An option can only turn a boolean on, so its variable says false.
	suiteSetting[bool]{"PBT_NOSAVE", flagNoSave, false, "true", true, false,
		func(c config) bool { return c.noSave }, NoSave(), "false", true}.test(t)
	suiteSetting[bool]{"PBT_V", flagV, false, "true", true, false,
		func(c config) bool { return c.verbose }, Verbose(), "false", true}.test(t)
}

// A variable that says false is set: it wins over a flag variable that the
// command line did not set, and loses against the flag on the command line.
func TestSuiteVariableFalse(t *testing.T) {
	suiteDefaults(t)
	setFlagVar(t, flagNoSave, true)
	setFlagVar(t, flagV, true)
	t.Setenv("PBT_NOSAVE", "false")
	t.Setenv("PBT_V", "0")
	if c, err := newConfig(nil); err != nil || c.noSave || c.verbose {
		t.Fatalf("noSave = %t, verbose = %t, error = %v, want false from the variables", c.noSave, c.verbose, err)
	}
	commandLine(t, "pbt.nosave", "pbt.v")
	if c, err := newConfig(nil); err != nil || !c.noSave || !c.verbose {
		t.Fatalf("noSave = %t, verbose = %t, error = %v, want true from the flags", c.noSave, c.verbose, err)
	}
}

// PBT_SEED=0 picks a seed at random, as -pbt.seed=0 does. The variable is
// set, so it wins over a flag variable that the command line did not set.
func TestSuiteVariableZeroSeed(t *testing.T) {
	suiteDefaults(t)
	t.Setenv("PBT_SEED", "0")
	for _, flagValue := range []uint64{0, 5} {
		setFlagVar(t, flagSeed, flagValue)
		if c, err := newConfig(nil); err != nil || c.hasSeed {
			t.Fatalf("flag variable %d: seed = %d, fixed = %t, error = %v, want a random seed", flagValue, c.seed, c.hasSeed, err)
		}
	}
	commandLine(t, "pbt.seed")
	if c, err := newConfig(nil); err != nil || !c.hasSeed || c.seed != 5 {
		t.Fatalf("seed = %d, fixed = %t, error = %v, want 5 from the flag", c.seed, c.hasSeed, err)
	}
}

// The variables use the syntax of their flags: package flag and pbt accept
// the same texts and read the same values from them.
func TestSuiteVariablesParseAsFlags(t *testing.T) {
	suiteDefaults(t)
	agree := func(text string) error {
		fs := flag.NewFlagSet("", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		i, u := fs.Int("int", 0, ""), fs.Uint64("uint64", 0, "")
		d, b := fs.Duration("duration", 0, ""), fs.Bool("bool", false, "")
		gotI, errI := envInt(text)
		gotU, errU := envUint64(text)
		gotD, errD := envDuration(text)
		gotB, errB := envBool(text)
		for _, c := range []struct {
			kind      string
			flagErr   error
			err       error
			got, want any
		}{
			{"int", fs.Set("int", text), errI, gotI, *i},
			{"uint64", fs.Set("uint64", text), errU, gotU, *u},
			{"duration", fs.Set("duration", text), errD, gotD, *d},
			{"bool", fs.Set("bool", text), errB, gotB, *b},
		} {
			if (c.flagErr == nil) != (c.err == nil) {
				return fmt.Errorf("%s %q: flag error = %v, variable error = %v", c.kind, text, c.flagErr, c.err)
			}
			if c.err == nil && c.got != c.want {
				return fmt.Errorf("%s %q: flag = %v, variable = %v", c.kind, text, c.want, c.got)
			}
		}
		return nil
	}
	for _, text := range []string{
		"7", "+7", "-7", "0x1c3", "0X1C3", "0b101", "0o17", "017", "1_000", "1e3", "1.5", " 7", "7 ", "ten",
		"9223372036854775807", "9223372036854775808", "-9223372036854775808", "-9223372036854775809",
		"18446744073709551615", "18446744073709551616",
		"0", "30", "30s", "1m30s", "1.5h", "-1s", "100ms", "5 s", "1d",
		"1", "t", "T", "TRUE", "true", "True", "f", "F", "FALSE", "false", "False", "yes", "on", "tRuE",
		// Package flag does not trim a value.
		" true", "true ", "false\n", " 30s", "30s ", "\t7", "7\n", "",
	} {
		if err := agree(text); err != nil {
			t.Error(err)
		}
	}
	// Texts near the valid ones: digits, signs, base prefixes, units and
	// the letters of the booleans.
	texts := StringOf(SampledFrom([]rune("0123456789abcdefxXoObB_+-. hmsnuµTRUEFALStrueflas")))
	Check(t, func(pt *T) {
		if err := agree(texts.Draw(pt, "text")); err != nil {
			pt.Fatal(err)
		}
	}, NoSave())
}

func TestSuiteVariableErrors(t *testing.T) {
	never := func(*T) { t.Error("the property ran under an invalid configuration") }
	t.Run("messages", func(t *testing.T) {
		for _, tc := range []struct{ variable, value, want string }{
			{"PBT_CHECKS", "ten", `[pbt] PBT_CHECKS="ten": invalid integer`},
			{"PBT_CHECKS", "99999999999999999999", `[pbt] PBT_CHECKS="99999999999999999999": integer out of range`},
			{"PBT_SEED", "-1", `[pbt] PBT_SEED="-1": invalid unsigned integer`},
			{"PBT_SEED", "18446744073709551616", `[pbt] PBT_SEED="18446744073709551616": unsigned integer out of range`},
			{"PBT_BUDGET", "30", `[pbt] PBT_BUDGET="30": invalid duration (write a number with a unit, such as 30s)`},
			{"PBT_NOSAVE", "yes", `[pbt] PBT_NOSAVE="yes": invalid boolean (write true or false)`},
		} {
			suiteDefaults(t)
			t.Setenv(tc.variable, tc.value)
			for _, run := range []func(TB, Property, ...Option){Check, CheckExists} {
				tb := &fakeTB{name: t.Name()}
				run(tb, never)
				if !slices.Equal(tb.errors, []string{tc.want}) || len(tb.logs) != 0 {
					t.Errorf("errors = %q, logs = %q, want %q", tb.errors, tb.logs, tc.want)
				}
			}
			tb := &fakeTB{name: t.Name()}
			if got := CheckFails(tb, never); got != nil || !slices.Equal(tb.errors, []string{tc.want}) {
				t.Errorf("CheckFails = %v, errors = %q, want %q", got, tb.errors, tc.want)
			}
		}
	})

	// One error is enough: the first invalid variable in the order of the
	// table, whatever a flag or an option does to its setting.
	t.Run("order", func(t *testing.T) {
		suiteDefaults(t)
		var flags []string
		for _, name := range suiteVariables {
			t.Setenv(name, "?")
			flags = append(flags, flagOf(name))
		}
		opts := []Option{Checks(1), Seed(1), Budget(0), Sizes(1, 2), SearchSteps(1), ShrinkTime(0), MaxFailures(1), NoSave(), Verbose()}
		for _, name := range suiteVariables {
			for _, explicit := range [][]string{nil, flags} {
				commandLine(t, explicit...)
				tb := &fakeTB{name: t.Name()}
				Check(tb, never, opts...)
				if len(tb.errors) != 1 || !strings.HasPrefix(tb.errors[0], "[pbt] "+name+`="?": invalid `) {
					t.Fatalf("errors = %q, want one for %s", tb.errors, name)
				}
			}
			t.Setenv(name, "")
		}
		commandLine(t)
		tb := &fakeTB{name: t.Name()}
		Check(tb, func(*T) {}, opts...)
		if len(tb.errors) != 0 {
			t.Fatal(tb.errors)
		}
	})

	t.Run("JSON status", func(t *testing.T) {
		suiteDefaults(t)
		t.Setenv("PBT_MAXSIZE", "big")
		for name, run := range map[string]func(TB, ...Option){
			"Check":       func(tb TB, opts ...Option) { Check(tb, never, opts...) },
			"CheckExists": func(tb TB, opts ...Option) { CheckExists(tb, never, opts...) },
			"CheckFails":  func(tb TB, opts ...Option) { CheckFails(tb, never, opts...) },
		} {
			path := filepath.Join(t.TempDir(), "report.jsonl")
			tb := &fakeTB{name: t.Name()}
			run(tb, ReportJSON(path), Sizes(1, 2))
			reports := readReports(t, path)
			const want = `[pbt] PBT_MAXSIZE="big": invalid integer`
			if r := reports[0]; len(reports) != 1 || r.Status != "error" || len(r.Failures) != 0 ||
				!slices.Equal(r.Errors, []string{want}) || !slices.Equal(tb.errors, r.Errors) {
				t.Errorf("%s: %d reports, status = %q, errors = %q, want %q", name, len(reports), r.Status, r.Errors, want)
			}
		}
	})

	// With an invalid health flag too, either error is enough.
	t.Run("health flag", func(t *testing.T) {
		suiteDefaults(t)
		setFlagVar(t, flagCheckHealth, "nonsense")
		t.Setenv("PBT_V", "loud")
		tb := &fakeTB{name: t.Name()}
		Check(tb, never)
		if len(tb.errors) != 1 || !strings.Contains(tb.errors[0], "PBT_V") && !strings.Contains(tb.errors[0], "-pbt.checkhealth") {
			t.Fatal(tb.errors)
		}
	})

	// A value that parses and breaks a rule fails as the flag does.
	t.Run("rules", func(t *testing.T) {
		for _, tc := range []struct{ variable, value, want string }{
			{"PBT_CHECKS", "0", "[pbt] Checks(0): need at least one check"},
			{"PBT_BUDGET", "-1s", "[pbt] Budget(-1s): need a nonnegative duration"},
			{"PBT_STARTSIZE", "-1", "[pbt] Sizes(-1, 42): need 0 <= start <= max"},
			{"PBT_MAXSIZE", "0", "[pbt] Sizes(1, 0): need 0 <= start <= max"},
			{"PBT_SEARCHSTEPS", "0", "[pbt] SearchSteps(0): need at least one step"},
			{"PBT_FAILURES", "0", "[pbt] MaxFailures(0): need at least one failure"},
		} {
			suiteDefaults(t)
			t.Setenv(tc.variable, tc.value)
			tb := &fakeTB{name: t.Name()}
			Check(tb, never)
			if !slices.Equal(tb.errors, []string{tc.want}) {
				t.Errorf("%s=%s: errors = %q, want %q", tc.variable, tc.value, tb.errors, tc.want)
			}
			// An option that overrides the setting repairs it, as it does for the flag.
			tb = &fakeTB{name: t.Name()}
			Check(tb, func(*T) {}, Checks(1), Budget(0), Sizes(1, 2), SearchSteps(1), MaxFailures(1), NoSave(), NoReplay(), ReplayFile(""))
			if len(tb.errors) != 0 {
				t.Errorf("%s=%s under options: %q", tc.variable, tc.value, tb.errors)
			}
		}
	})
}

// pbt reads the ten variables and no others: the examples use PBT_MUTANTS
// and others for their own purposes, and the other flags have no variable.
func TestOtherVariablesHaveNoEffect(t *testing.T) {
	suiteDefaults(t)
	want, err := newConfig([]Option{Seed(1)})
	if err != nil {
		t.Fatal(err)
	}
	names := []string{
		"PBT_MUTANTS", "PBT_FLAKY", "PBT_MEASURE", "PBT_BOOKSTORE_DSN",
		"PBT_REPLAY", "PBT_JSON", "PBT_OBSERVE", "PBT_COVERAGE", "PBT_CAUSALITY",
		"PBT_WARNHEALTH", "PBT_CHECKHEALTH", "PBT_IGNOREHEALTH",
		"PBT_CHECK", "PBT_VERBOSE", "PBT_MAXFAILURES", "PBT_SEARCH", "PBT.CHECKS", "RAPID_CHECKS",
	}
	if runtime.GOOS != "windows" {
		// Windows does not tell the case of a name apart: there these are PBT_CHECKS.
		names = append(names, "PBT_checks", "pbt_checks")
	}
	for _, name := range names {
		t.Setenv(name, "7")
	}
	got, err := newConfig([]Option{Seed(1)})
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("config = %+v, error = %v, want %+v", got, err, want)
	}
	tb := &fakeTB{name: t.Name()}
	calls := 0
	Check(tb, func(*T) { calls++ }, NoSave(), NoReplay(), ReplayFile(""))
	if calls != defaultChecks || len(tb.errors) != 0 || len(tb.logs) != 0 {
		t.Fatalf("%d cases, errors = %q, logs = %q", calls, tb.errors, tb.logs)
	}
}

// outcome is what a run shows: its cases, its output and its saved files.
type outcome struct {
	Sizes, Draws []int
	Logs, Errors []string
	Saved        []string
}

// Each variable does to Check and to CheckExists what the option of the
// same setting does, and the run differs from one without the setting.
// CheckExists reports at most one witness and saves nothing, so
// PBT_FAILURES and PBT_NOSAVE change nothing there, as their options.
func TestSuiteVariablesMatchOptions(t *testing.T) {
	const pass, reject, shrunk, two = "pass", "reject", "shrunk", "two"
	for _, tc := range []struct {
		variable, value string
		opt             Option
		check, exists   string // the property of each runner
		targeted, sleep bool
		existsIgnores   bool
	}{
		{variable: "PBT_CHECKS", value: "7", opt: Checks(7), check: pass, exists: reject},
		{variable: "PBT_SEED", value: "0x1c3", opt: Seed(0x1c3), check: pass, exists: reject},
		{variable: "PBT_BUDGET", value: "2s", opt: Budget(2 * time.Second), check: pass, exists: reject, sleep: true},
		{variable: "PBT_STARTSIZE", value: "9", opt: Sizes(9, defaultMaxSize), check: pass, exists: reject},
		{variable: "PBT_MAXSIZE", value: "10", opt: Sizes(defaultStartSize, 10), check: pass, exists: reject},
		{variable: "PBT_SEARCHSTEPS", value: "3", opt: SearchSteps(3), check: pass, exists: reject, targeted: true},
		{variable: "PBT_SHRINKTIME", value: "0", opt: ShrinkTime(0), check: shrunk, exists: shrunk},
		{variable: "PBT_FAILURES", value: "2", opt: MaxFailures(2), check: two, exists: reject, existsIgnores: true},
		{variable: "PBT_NOSAVE", value: "true", opt: NoSave(), check: shrunk, exists: reject, existsIgnores: true},
		{variable: "PBT_V", value: "true", opt: Verbose(), check: pass, exists: reject},
	} {
		for _, runner := range []string{"Check", "CheckExists"} {
			t.Run(tc.variable+"/"+runner, func(t *testing.T) {
				// The bubble gives the budget a clock that only the property moves.
				synctest.Test(t, func(t *testing.T) {
					suiteDefaults(t)
					dir := t.TempDir()
					exists := runner == "CheckExists"
					kind := tc.check
					if exists {
						kind = tc.exists
					}
					run := func(opts ...Option) outcome {
						t.Helper()
						var o outcome
						prop := func(pt *T) {
							o.Sizes = append(o.Sizes, pt.Size())
							switch kind {
							case shrunk:
								// The case fails in Check and is the witness in CheckExists.
								x := ShrinkTo(IntRange(1000, 2000), Just(0)).Draw(pt, "x")
								o.Draws = append(o.Draws, x)
								if !exists {
									pt.Errorf("value %d", x)
								}
								return
							case two:
								multipleBugs(pt)
								return
							}
							x := IntRange(0, 1000).Draw(pt, "x")
							o.Draws = append(o.Draws, x)
							if tc.targeted {
								pt.Maximize("x", float64(x))
							}
							if tc.sleep {
								time.Sleep(time.Second)
							}
							if kind == reject {
								pt.Error("no witness")
							}
						}
						if err := os.RemoveAll(dir); err != nil {
							t.Fatal(err)
						}
						tb := &fakeTB{name: "TestX"}
						opts = append([]Option{TestdataDir(dir), NoReplay(), ReplayFile("")}, opts...)
						if tc.variable != "PBT_SEED" {
							opts = append(opts, Seed(1))
						}
						if exists {
							CheckExists(tb, prop, opts...)
						} else {
							Check(tb, prop, opts...)
						}
						o.Logs, o.Errors = tb.logs, tb.errors
						saved, err := filepath.Glob(filepath.Join(dir, "*", "*"))
						if err != nil {
							t.Fatal(err)
						}
						o.Saved = saved
						return o
					}

					want := run(tc.opt)
					without := run()
					t.Setenv(tc.variable, tc.value)
					got := run()
					if !reflect.DeepEqual(got, want) {
						t.Errorf("%s=%s gave another run than the option:\n got %+v\nwant %+v", tc.variable, tc.value, got, want)
					}
					if ignored := exists && tc.existsIgnores; reflect.DeepEqual(without, want) != ignored {
						t.Errorf("the run without the setting and the run with it: equal = %t, want %t\nwithout %+v\n   with %+v", !ignored, ignored, without, want)
					}
				})
			})
		}
	}
}

func TestReproduceCommandWithVariables(t *testing.T) {
	const name = "TestEnv"
	fail := func(pt *T) { pt.Fatal("fail") }
	for _, tc := range []struct {
		name  string
		env   map[string]string
		flags map[string]int // flags on the command line and their values
		opts  []Option
		want  string
	}{
		{name: "no variable", want: ""},
		{name: "checks", env: map[string]string{"PBT_CHECKS": "1000"}, want: " -pbt.checks=1000"},
		{name: "all four", env: map[string]string{"PBT_CHECKS": "250", "PBT_STARTSIZE": "5", "PBT_MAXSIZE": "60", "PBT_SEARCHSTEPS": "234"},
			want: " -pbt.checks=250 -pbt.startsize=5 -pbt.maxsize=60 -pbt.searchsteps=234"},
		// An empty variable is not set.
		{name: "empty variables", env: map[string]string{"PBT_CHECKS": "", "PBT_STARTSIZE": "", "PBT_MAXSIZE": "", "PBT_SEARCHSTEPS": ""}, want: ""},
		// In a shell that still has the variable, only the flag gives the default back.
		{name: "variables at the defaults", env: map[string]string{"PBT_CHECKS": "100", "PBT_STARTSIZE": "1", "PBT_MAXSIZE": "42", "PBT_SEARCHSTEPS": "1000"},
			want: " -pbt.checks=100 -pbt.startsize=1 -pbt.maxsize=42 -pbt.searchsteps=1000"},
		{name: "two variables at the defaults", env: map[string]string{"PBT_CHECKS": "100", "PBT_MAXSIZE": "42"},
			want: " -pbt.checks=100 -pbt.maxsize=42"},
		{name: "flag at the default over a variable", env: map[string]string{"PBT_CHECKS": "1000"},
			flags: map[string]int{"pbt.checks": defaultChecks}, want: " -pbt.checks=100"},
		{name: "flag over a variable", env: map[string]string{"PBT_CHECKS": "1000", "PBT_SEARCHSTEPS": "5"},
			flags: map[string]int{"pbt.checks": 30, "pbt.searchsteps": 40}, want: " -pbt.checks=30 -pbt.searchsteps=40"},
		{name: "flag at the default alone", flags: map[string]int{"pbt.checks": defaultChecks}, want: ""},
		// Options apply again on a rerun.
		{name: "options over variables", env: map[string]string{"PBT_CHECKS": "1000", "PBT_STARTSIZE": "5", "PBT_MAXSIZE": "60", "PBT_SEARCHSTEPS": "234"},
			opts: []Option{Checks(7), Sizes(2, 50), SearchSteps(12)}, want: ""},
		{name: "option equal to the variable", env: map[string]string{"PBT_CHECKS": "1000"}, opts: []Option{Checks(1000)}, want: " -pbt.checks=1000"},
		// The command keeps its set of flags: no budget, shrink time, nosave or v.
		{name: "other variables", env: map[string]string{"PBT_BUDGET": "1h", "PBT_SHRINKTIME": "1s", "PBT_NOSAVE": "true", "PBT_V": "false"}, want: ""},
		{name: "failures", env: map[string]string{"PBT_FAILURES": "3"}, want: " -pbt.failures=3"},
		{name: "seed", env: map[string]string{"PBT_SEED": "0x2a", "PBT_CHECKS": "5"}, want: " -pbt.checks=5"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			suiteDefaults(t)
			for variable, value := range tc.env {
				t.Setenv(variable, value)
			}
			var flags []string
			for flagName, value := range tc.flags {
				flags = append(flags, flagName)
				setFlagVar(t, map[string]*int{"pbt.checks": flagChecks, "pbt.searchsteps": flagSearch}[flagName], value)
			}
			commandLine(t, flags...)
			opts := []Option{NoSave(), NoReplay(), ReplayFile("")}
			if _, ok := tc.env["PBT_SEED"]; !ok {
				opts = append(opts, Seed(42))
			}
			path := filepath.Join(t.TempDir(), "report.jsonl")
			tb := &fakeTB{name: name}
			Check(tb, fail, append(opts, append(tc.opts, ReportJSON(path), Verbose())...)...)
			want := "go test -run '^" + name + "$' -pbt.seed=0x2a" + tc.want
			if len(tb.errors) == 0 {
				t.Fatal("no failure")
			}
			for _, report := range tb.errors {
				if !slices.Contains(strings.Split(report, "\n"), "[pbt] reproduce: "+want) {
					t.Errorf("want %s\ngot %s", want, report)
				}
			}
			if !slices.Contains(tb.logs, "[pbt] start: reproduce with "+want) {
				t.Errorf("start line: want %s\ngot %q", want, tb.logs)
			}
			for _, f := range readReports(t, path)[0].Failures {
				if f.Reproduce != want {
					t.Errorf("JSON: want %s\ngot %s", want, f.Reproduce)
				}
			}
		})
	}
}

// The command of a failure found under PBT_CHECKS finds it again in a shell
// without the variable, and in a shell that still has it.
func TestReproduceCommandReplacesVariable(t *testing.T) {
	suiteDefaults(t)
	t.Setenv("PBT_CHECKS", "20000")
	inputs := 0
	prop := func(pt *T) {
		inputs++
		if n := IntRange(0, 3000).Draw(pt, "n"); n == 1234 {
			pt.Fatalf("hit %d", n)
		}
	}
	opts := []Option{Seed(1), NoSave(), NoReplay(), ReplayFile(""), ShrinkTime(0)}
	tb := &fakeTB{name: "TestRare"}
	Check(tb, prop, opts...)
	const want = "[pbt] reproduce: go test -run '^TestRare$' -pbt.seed=0x1 -pbt.checks=20000"
	if len(tb.errors) != 1 || !slices.Contains(strings.Split(tb.errors[0], "\n"), want) || inputs <= defaultChecks {
		t.Fatalf("want a failure past the default number of checks with %q: %d cases, %q", want, inputs, tb.errors)
	}
	found := inputs

	// The rerun: the flags of the command on the command line.
	setFlagVar(t, flagChecks, 20000)
	setFlagVar(t, flagSeed, 1)
	commandLine(t, "pbt.seed", "pbt.checks")
	for _, shell := range []string{"", "20000", "50"} {
		t.Setenv("PBT_CHECKS", shell)
		inputs = 0
		again := &fakeTB{name: tb.name}
		Check(again, prop, opts...)
		if inputs != found || !slices.Equal(again.errors, tb.errors) {
			t.Fatalf("PBT_CHECKS=%q: the rerun ran %d cases, want %d; errors = %q, want %q", shell, inputs, found, again.errors, tb.errors)
		}
	}
}

// CheckFails ignores the variables of the search settings as it ignores
// their flags, so such a variable for the whole module does not change the
// cases that the search runs.
func TestCheckFailsSearchVariables(t *testing.T) {
	for _, tt := range []struct {
		name     string
		targeted bool
		opts     []Option
		want     int
	}{
		{"defaults", false, nil, defaultChecks},
		{"explicit", false, []Option{Seed(77), Checks(8), Sizes(3, 5)}, 8},
		{"targeted", true, nil, defaultSearchSteps},
		{"targeted explicit", true, []Option{Seed(0), SearchSteps(7)}, 7},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				suiteDefaults(t)
				type input struct{ size, x int }
				var inputs []input
				prop := func(pt *T) {
					x := IntRange(0, 1000).Draw(pt, "x")
					inputs = append(inputs, input{pt.Size(), x})
					if tt.targeted {
						pt.Maximize("x", float64(x))
					}
					time.Sleep(time.Second)
				}

				// The reference is CheckFails without the variables.
				tb := &fakeTB{name: t.Name()}
				if got := CheckFails(tb, prop, tt.opts...); got != nil || len(inputs) != tt.want {
					t.Fatalf("reference ran %d checks and returned %v", len(inputs), got)
				}
				want, wantLogs, wantErrors := inputs, tb.logs, tb.errors

				for variable, value := range map[string]string{
					"PBT_CHECKS": "4", "PBT_SEED": "123", "PBT_BUDGET": "2s", "PBT_STARTSIZE": "9",
					"PBT_MAXSIZE": "10", "PBT_SEARCHSTEPS": "3", "PBT_FAILURES": "2",
				} {
					t.Setenv(variable, value)
				}
				tb = &fakeTB{name: t.Name()}
				inputs = nil
				got := CheckFails(tb, prop, tt.opts...)
				if got != nil || !slices.Equal(inputs, want) || !slices.Equal(tb.logs, wantLogs) || !slices.Equal(tb.errors, wantErrors) {
					t.Fatalf("search changed under the variables: %d inputs, %v, %s", len(inputs), got, healthOutput(tb))
				}
				if len(tb.errors) != 1 || !strings.Contains(tb.errors[0], fmt.Sprintf("%d checks passed", tt.want)) {
					t.Fatal(tb.errors)
				}
				// The same variables must still reach an ordinary Check.
				tb = &fakeTB{name: t.Name()}
				inputs = nil
				Check(tb, prop, NoSave(), NoReplay(), ReplayFile(""))
				if len(tb.errors) != 0 || len(inputs) != 2 || inputs[0].size != 9 ||
					!strings.Contains(healthOutput(tb), "2s budget (seed 0x7b)") {
					t.Fatalf("ordinary Check: inputs = %v, output = %s", inputs, healthOutput(tb))
				}
			})
		})
	}
}

// CheckFails stops at the first counterexample under PBT_FAILURES, as it
// does under -pbt.failures: only MaxFailures makes it look for more.
func TestCheckFailsFailuresVariable(t *testing.T) {
	suiteDefaults(t)
	t.Setenv("PBT_FAILURES", "3")
	for _, tt := range []struct {
		name string
		opts []Option
		want int // generated cases
	}{
		{"default", nil, 1},
		{"one cause", []Option{MaxFailures(2)}, 3},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tb := &fakeTB{name: t.Name()}
			generated := 0
			got := CheckFails(tb, func(pt *T) {
				if pt.rng != nil {
					generated++
				}
				pt.Fatal("same failure")
			}, append([]Option{Checks(3)}, tt.opts...)...)
			if len(tb.errors) != 0 || len(got) != 1 || generated != tt.want {
				t.Fatalf("generated %d cases, failures = %v, errors = %q", generated, got, tb.errors)
			}
		})
	}
	// The same variable must still reach an ordinary Check.
	if c, err := newConfig(nil); err != nil || c.maxFailures != 3 {
		t.Fatalf("maxFailures = %d, error = %v, want 3", c.maxFailures, err)
	}
}

// PBT_SHRINKTIME and PBT_V apply to CheckFails, PBT_NOSAVE has no effect,
// and an invalid value in any variable fails the run.
func TestCheckFailsOtherVariables(t *testing.T) {
	prop := func(pt *T) {
		x := ShrinkTo(IntRange(1000, 2000), Just(0)).Draw(pt, "x")
		pt.Errorf("value %d", x)
	}
	saved := func(dir string) []string {
		files, err := filepath.Glob(filepath.Join(dir, "*", "*"))
		if err != nil {
			t.Fatal(err)
		}
		return files
	}

	suiteDefaults(t)
	dir := t.TempDir()
	tb := &fakeTB{name: "TestX"}
	plain := CheckFails(tb, prop, TestdataDir(dir))
	if len(plain) != 1 || !slices.Equal(plain[0].Messages, []string{"value 0"}) || len(tb.logs) != 0 || len(tb.errors) != 0 || len(saved(dir)) != 0 {
		t.Fatalf("failures = %+v, logs = %q, errors = %q, saved = %v", plain, tb.logs, tb.errors, saved(dir))
	}

	t.Setenv("PBT_SHRINKTIME", "0")
	t.Setenv("PBT_V", "true")
	for _, nosave := range []string{"false", "true"} {
		t.Setenv("PBT_NOSAVE", nosave)
		tb = &fakeTB{name: "TestX"}
		got := CheckFails(tb, prop, TestdataDir(dir))
		if len(got) != 1 || len(got[0].Messages) != 1 || got[0].Messages[0] == "value 0" || len(tb.errors) != 0 || len(saved(dir)) != 0 {
			t.Fatalf("PBT_NOSAVE=%s: failures = %+v, errors = %q, saved = %v", nosave, got, tb.errors, saved(dir))
		}
		if strings.Contains(got[0].Report, "saved to") || !strings.Contains(got[0].Report, "[pbt] reproduce: go test -run '^TestX$'\n") {
			t.Fatalf("PBT_NOSAVE=%s: report:\n%s", nosave, got[0].Report)
		}
		if !slices.Contains(tb.logs, "[pbt] start: reproduce with go test -run '^TestX$'") ||
			!slices.Contains(tb.logs, "[pbt] failed as expected after 0 passed checks (seed 0x1)") {
			t.Fatalf("PBT_NOSAVE=%s: logs = %q", nosave, tb.logs)
		}
	}

	for _, name := range suiteVariables {
		suiteDefaults(t)
		t.Setenv(name, "?")
		tb = &fakeTB{name: "TestX"}
		got := CheckFails(tb, func(*T) { t.Error("the property ran under an invalid configuration") },
			Checks(1), Seed(1), Budget(0), Sizes(1, 2), SearchSteps(1), ShrinkTime(0), MaxFailures(1), NoSave(), Verbose())
		if got != nil || len(tb.errors) != 1 || !strings.HasPrefix(tb.errors[0], "[pbt] "+name+`="?": invalid `) {
			t.Fatalf("%s: failures = %v, errors = %q", name, got, tb.errors)
		}
	}
}

const suiteEnvChild = "PBT_SUITE_ENV_CHILD"

// TestSuiteVariablesAndCommandLine runs TestSuiteVariablesChild in a second
// process, because only a real command line shows that the flags record
// what flag.Parse sets. The child prints the settings of one Check.
func TestSuiteVariablesAndCommandLine(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// child runs the test binary in an empty directory, so that no saved
	// case under testdata/pbt of the package is replayed. It returns the
	// output, the error of the process and each read of a PBT_* variable
	// after the tests of the child had started, in order. The reads come
	// from the log that a test binary writes for -test.testlogfile: go test
	// passes that flag when it can cache the result, and builds the key of
	// its cache from the log.
	child := func(t *testing.T, env []string, args ...string) (output string, read []string, err error) {
		t.Helper()
		log := filepath.Join(t.TempDir(), "testlog")
		args = append([]string{"-test.run=^TestSuiteVariablesChild$", "-test.v", "-test.testlogfile=" + log}, args...)
		cmd := exec.CommandContext(t.Context(), exe, args...)
		cmd.Env = append(childEnv(suiteEnvChild), env...)
		cmd.Dir = t.TempDir()
		out, err := cmd.CombinedOutput()
		data, logErr := os.ReadFile(log)
		if logErr != nil || !strings.HasPrefix(string(data), "# test log\n") {
			t.Fatalf("test log: %v\n%s\nchild: %v\n%s", logErr, data, err, out)
		}
		for _, line := range strings.Split(string(data), "\n") {
			if name, ok := strings.CutPrefix(line, "getenv "); ok && strings.HasPrefix(name, "PBT_") {
				read = append(read, name)
			}
		}
		return string(out), read, err
	}
	// The child reads the marker, and then all ten variables in the order
	// of the table once for each configuration that it builds.
	wantRead := func(configurations int) []string {
		return append([]string{suiteEnvChild}, slices.Repeat(suiteVariables, configurations)...)
	}

	variables := []string{"PBT_CHECKS=7", "PBT_SEED=0x1c3", "PBT_BUDGET=1m", "PBT_STARTSIZE=5", "PBT_MAXSIZE=60",
		"PBT_SEARCHSTEPS=234", "PBT_SHRINKTIME=2m", "PBT_FAILURES=3", "PBT_NOSAVE=true", "PBT_V=true"}
	for _, tc := range []struct {
		name string
		env  []string
		args []string
		want string
	}{
		{"defaults", nil, nil,
			"checks=100 seeded=false budget=0s sizes=1,42 search=1000 shrink=30s failures=1 nosave=false v=false"},
		{"variables", variables, nil,
			"checks=7 seeded=true seed=0x1c3 budget=1m0s sizes=5,60 search=234 shrink=2m0s failures=3 nosave=true v=true"},
		{"flags", nil, []string{"-pbt.checks=9", "-pbt.seed=3", "-pbt.budget=1h", "-pbt.startsize=3", "-pbt.maxsize=50",
			"-pbt.searchsteps=99", "-pbt.shrinktime=1h", "-pbt.failures=2", "-pbt.nosave", "-pbt.v"},
			"checks=9 seeded=true seed=0x3 budget=1h0m0s sizes=3,50 search=99 shrink=1h0m0s failures=2 nosave=true v=true"},
		{"flags over variables", variables,
			[]string{"-pbt.checks=9", "-pbt.seed=3", "-pbt.budget=1h", "-pbt.startsize=3", "-pbt.maxsize=50",
				"-pbt.searchsteps=99", "-pbt.shrinktime=1h", "-pbt.failures=2", "-pbt.nosave=false", "-pbt.v=false"},
			"checks=9 seeded=true seed=0x3 budget=1h0m0s sizes=3,50 search=99 shrink=1h0m0s failures=2 nosave=false v=false"},
		// The value of a flag may be the next argument.
		{"flags with separate values over variables", variables,
			[]string{"-pbt.checks", "9", "-pbt.seed", "3", "-pbt.budget", "1h", "-pbt.startsize", "3", "-pbt.maxsize", "50",
				"-pbt.searchsteps", "99", "-pbt.shrinktime", "1h", "-pbt.failures", "2"},
			"checks=9 seeded=true seed=0x3 budget=1h0m0s sizes=3,50 search=99 shrink=1h0m0s failures=2 nosave=true v=true"},
		{"flags at their defaults over variables", variables,
			[]string{"-pbt.checks=100", "-pbt.seed=0", "-pbt.budget=0", "-pbt.startsize=1", "-pbt.maxsize=42",
				"-pbt.searchsteps=1000", "-pbt.shrinktime=30s", "-pbt.failures=1", "-pbt.nosave=false", "-pbt.v=false"},
			"checks=100 seeded=false budget=0s sizes=1,42 search=1000 shrink=30s failures=1 nosave=false v=false"},
		{"one flag", []string{"PBT_CHECKS=7", "PBT_MAXSIZE=60"}, []string{"-pbt.checks=100"},
			"checks=100 seeded=false budget=0s sizes=1,60 search=1000 shrink=30s failures=1 nosave=false v=false"},
		// The flags without a variable are not the flags of the settings.
		{"other flags", variables, []string{"-pbt.causality=2", "-pbt.ignorehealth=slow", "-pbt.replay="},
			"checks=7 seeded=true seed=0x1c3 budget=1m0s sizes=5,60 search=234 shrink=2m0s failures=3 nosave=true v=true"},
		// One boolean from its flag and the other from its variable.
		{"nosave by flag and v by variable", variables, []string{"-pbt.nosave=false"},
			"checks=7 seeded=true seed=0x1c3 budget=1m0s sizes=5,60 search=234 shrink=2m0s failures=3 nosave=false v=true"},
		{"v by flag and nosave by variable", variables, []string{"-pbt.v=false"},
			"checks=7 seeded=true seed=0x1c3 budget=1m0s sizes=5,60 search=234 shrink=2m0s failures=3 nosave=true v=false"},
		// A flag keeps the syntax of package flag, and the last of two values wins.
		{"hexadecimal seed and a repeated flag", nil, []string{"-pbt.seed=0x1c3", "-pbt.checks=9", "-pbt.checks=11"},
			"checks=11 seeded=true seed=0x1c3 budget=0s sizes=1,42 search=1000 shrink=30s failures=1 nosave=false v=false"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, read, err := child(t, tc.env, tc.args...)
			if err != nil {
				t.Fatalf("child: %v\n%s", err, out)
			}
			if !strings.Contains(out, "settings: "+tc.want+"\n") {
				t.Errorf("want settings: %s\n%s", tc.want, out)
			}
			if !slices.Equal(read, wantRead(1)) {
				t.Errorf("the child read %q, want %q", read, wantRead(1))
			}
		})
	}

	// An invalid value fails the test also under the flag of its setting,
	// and the child still reads the variables after it. The child builds
	// two configurations here: its own and the one of the Check that reports
	// the error.
	t.Run("invalid", func(t *testing.T) {
		out, read, err := child(t, []string{"PBT_CHECKS=ten"}, "-pbt.checks=5")
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 || !strings.Contains(out, `[pbt] PBT_CHECKS="ten": invalid integer`) {
			t.Fatalf("child exit = %v, want status 1 for the invalid variable\n%s", err, out)
		}
		if !slices.Equal(read, wantRead(2)) {
			t.Errorf("the child read %q, want %q", read, wantRead(2))
		}
	})

	// A variable applies and a flag.Set counts also before the command line
	// is parsed.
	t.Run("before flag.Parse", func(t *testing.T) {
		cmd := exec.CommandContext(t.Context(), exe)
		cmd.Env = append(childEnv(suiteEnvChild), suiteEnvChild+"=before flag.Parse", "PBT_CHECKS=7")
		cmd.Dir = t.TempDir()
		// Standard output only: the runtime may write to standard error, as a
		// binary built with -cover does when it ends without GOCOVERDIR.
		out, err := cmd.Output()
		const want = "variable: parsed=false checks=7 error=<nil>\nflag.Set: parsed=false checks=13 error=<nil>\n"
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != suiteChildBeforeParseStatus || string(out) != want {
			var stderr []byte
			if exit != nil {
				stderr = exit.Stderr
			}
			t.Fatalf("child: %v\n%s\nwant status %d and:\n%s\nstandard error:\n%s", err, out, suiteChildBeforeParseStatus, want, stderr)
		}
	})

	// The help text keeps the built-in defaults under the variables. Package
	// flag names the argument of a flag after its type only for its own
	// values, so the usage of each flag names the argument.
	t.Run("help", func(t *testing.T) {
		cmd := exec.CommandContext(t.Context(), exe, "-help")
		cmd.Env = append(childEnv(suiteEnvChild), variables...)
		cmd.Dir = t.TempDir()
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("child: %v\n%s", err, out)
		}
		for _, want := range []string{
			"  -pbt.budget duration\n    \ttime budget for searching for cases, as a duration (0 means unlimited)\n",
			"  -pbt.checks number\n    \tnumber of test cases pbt.Check runs per property (default 100)\n",
			"  -pbt.failures number\n    \tmaximum number of distinct failures pbt.Check reports (default 1)\n",
			"  -pbt.maxsize size\n    \tsize parameter the test cases grow up to (default 42)\n",
			"  -pbt.nosave\n    \tdo not save failing test cases under testdata/pbt\n",
			"  -pbt.searchsteps number\n    \tnumber of steps of a targeted search (a property that calls Maximize or Minimize) (default 1000)\n",
			"  -pbt.seed seed\n    \tseed of the random number generator used by pbt.Check (0 picks one at random)\n",
			"  -pbt.shrinktime duration\n    \ttime budget for shrinking a failing test case, as a duration (default 30s)\n",
			"  -pbt.startsize size\n    \tsize parameter of the first test case (default 1)\n",
			"  -pbt.v\n    \tverbose output from pbt.Check\n",
		} {
			if !strings.Contains(string(out), want) {
				t.Errorf("the help text lacks:\n%s", want)
			}
		}
		if t.Failed() {
			t.Logf("help text:\n%s", out)
		}
	})
}

// suiteChildBeforeParse runs in TestMain, before package testing parses the
// command line. In the child of the case "before flag.Parse" it acts as a
// program that is not a test and uses pbt without a parsed command line:
// it prints the number of checks of a configuration, sets the flag as such
// a program can, prints the number again and ends the process. The status
// is not 0, so that a test binary that runs no test never counts as passed.
func suiteChildBeforeParse() {
	if os.Getenv(suiteEnvChild) != "before flag.Parse" {
		return
	}
	report := func(source string) {
		c, err := newConfig(nil)
		fmt.Printf("%s: parsed=%t checks=%d error=%v\n", source, flag.Parsed(), c.checks, err)
	}
	report("variable")
	if err := flag.Set("pbt.checks", "13"); err != nil {
		fmt.Println(err)
		os.Exit(2)
	}
	report("flag.Set")
	os.Exit(suiteChildBeforeParseStatus)
}

const suiteChildBeforeParseStatus = 3

func TestSuiteVariablesChild(t *testing.T) {
	if os.Getenv(suiteEnvChild) != "1" {
		t.Skip("run by TestSuiteVariablesAndCommandLine")
	}
	c, err := newConfig(nil)
	if err != nil {
		// Let Check report the error as a user sees it.
		Check(t, func(*T) {})
		return
	}
	seed := "seeded=false"
	if c.hasSeed {
		seed = fmt.Sprintf("seeded=true seed=0x%x", c.seed)
	}
	t.Logf("settings: checks=%d %s budget=%s sizes=%d,%d search=%d shrink=%s failures=%d nosave=%t v=%t",
		c.checks, seed, c.budget, c.startSize, c.maxSize, c.search, c.shrinkTime, c.maxFailures, c.noSave, c.verbose)
}
