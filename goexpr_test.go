// SPDX-FileCopyrightText: 2026 Yoshi Yamaguchi <ymotongpoo@gmail.com>
// SPDX-License-Identifier: Apache-2.0

package pbt

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"go/types"
	"math"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// evalGoExpr type-checks expr as the right-hand side of x := expr and
// rebuilds its value, so that a test can compare it with the drawn value.
func evalGoExpr(expr string) (reflect.Value, error) {
	e, err := parser.ParseExpr(expr)
	if err != nil {
		return reflect.Value{}, err
	}
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}}
	if err := types.CheckExpr(token.NewFileSet(), nil, token.NoPos, e, info); err != nil {
		return reflect.Value{}, err
	}
	rt, err := reflectType(types.Default(info.Types[e].Type))
	if err != nil {
		return reflect.Value{}, err
	}
	return buildValue(info, e, rt)
}

func reflectType(t types.Type) (reflect.Type, error) {
	switch t := t.(type) {
	case *types.Basic:
		for p := range predeclared {
			if p.String() == t.Name() {
				return p, nil
			}
		}
	case *types.Slice:
		elem, err := reflectType(t.Elem())
		if err != nil {
			return nil, err
		}
		return reflect.SliceOf(elem), nil
	case *types.Array:
		elem, err := reflectType(t.Elem())
		if err != nil {
			return nil, err
		}
		return reflect.ArrayOf(int(t.Len()), elem), nil
	case *types.Map:
		key, err := reflectType(t.Key())
		if err != nil {
			return nil, err
		}
		elem, err := reflectType(t.Elem())
		if err != nil {
			return nil, err
		}
		return reflect.MapOf(key, elem), nil
	}
	return nil, fmt.Errorf("unexpected type %s", t)
}

func buildValue(info *types.Info, e ast.Expr, rt reflect.Type) (reflect.Value, error) {
	out := reflect.New(rt).Elem()
	if c := info.Types[e].Value; c != nil {
		switch rt.Kind() {
		case reflect.Bool:
			out.SetBool(constant.BoolVal(c))
		case reflect.String:
			out.SetString(constant.StringVal(c))
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			v, exact := constant.Int64Val(constant.ToInt(c))
			if !exact || out.OverflowInt(v) {
				return out, fmt.Errorf("%s does not fit %s", c, rt)
			}
			out.SetInt(v)
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
			v, exact := constant.Uint64Val(constant.ToInt(c))
			if !exact || out.OverflowUint(v) {
				return out, fmt.Errorf("%s does not fit %s", c, rt)
			}
			out.SetUint(v)
		case reflect.Float32:
			v, _ := constant.Float32Val(constant.ToFloat(c))
			out.SetFloat(float64(v))
		case reflect.Float64:
			v, _ := constant.Float64Val(constant.ToFloat(c))
			out.SetFloat(v)
		}
		return out, nil
	}
	switch e := e.(type) {
	case *ast.Ident:
		if e.Name == "nil" {
			return out, nil
		}
	case *ast.CallExpr:
		if len(e.Args) == 1 {
			return buildValue(info, e.Args[0], rt)
		}
	case *ast.CompositeLit:
		switch rt.Kind() {
		case reflect.Slice:
			out.Set(reflect.MakeSlice(rt, len(e.Elts), len(e.Elts)))
			fallthrough
		case reflect.Array:
			for i, elt := range e.Elts {
				v, err := buildValue(info, elt, rt.Elem())
				if err != nil {
					return out, err
				}
				out.Index(i).Set(v)
			}
			return out, nil
		case reflect.Map:
			out.Set(reflect.MakeMap(rt))
			for _, elt := range e.Elts {
				kv := elt.(*ast.KeyValueExpr)
				k, err := buildValue(info, kv.Key, rt.Key())
				if err != nil {
					return out, err
				}
				v, err := buildValue(info, kv.Value, rt.Elem())
				if err != nil {
					return out, err
				}
				out.SetMapIndex(k, v)
			}
			return out, nil
		}
	}
	return out, fmt.Errorf("unexpected expression %T", e)
}

// checkGoExprRoundTrip asserts that goExpr writes v as an expression whose
// type is the type of v and whose value is v.
func checkGoExprRoundTrip(t TB, v any) {
	t.Helper()
	expr, reason := goExprWithin(v, math.MaxInt)
	if reason != "" {
		t.Errorf("goExpr(%#v) gives no expression: %s", v, reason)
		return
	}
	got, err := evalGoExpr(expr)
	if err != nil {
		t.Errorf("goExpr(%#v) = %s: %v", v, expr, err)
		return
	}
	if got.Type() != reflect.TypeOf(v) || !reflect.DeepEqual(got.Interface(), v) {
		t.Errorf("goExpr(%#v) = %s, which is %#v of type %s", v, expr, got.Interface(), got.Type())
	}
}

func TestGoExprLiterals(t *testing.T) {
	type celsius int8
	for _, tc := range []struct {
		value        any
		expr, reason string
	}{
		{true, "true", ""},
		{"a\"\n\x00\xff", `"a\"\n\x00\xff"`, ""},
		{-3, "-3", ""},
		{int8(-3), "int8(-3)", ""},
		{'0', "int32(48)", ""},
		{byte(7), "uint8(7)", ""},
		{uint64(math.MaxUint64), "uint64(18446744073709551615)", ""},
		{int64(math.MinInt64), "int64(-9223372036854775808)", ""},
		{uintptr(1), "uintptr(1)", ""},
		{1.0, "1.0", ""},
		{1e21, "1e+21", ""},
		{0.1, "0.1", ""},
		{float32(0.1), "float32(0.1)", ""},
		{float64(float32(0.1)), "0.10000000149011612", ""},
		{[]int(nil), "[]int(nil)", ""},
		{[]int{}, "[]int{}", ""},
		{[]uint64{math.MaxUint64}, "[]uint64{18446744073709551615}", ""},
		{[]float64{1, 2.5}, "[]float64{1, 2.5}", ""},
		{[]byte("hi"), "[]uint8{104, 105}", ""},
		{[2]bool{true}, "[2]bool{true, false}", ""},
		{[][]int{nil, {1}}, "[][]int{nil, {1}}", ""},
		{map[string]int(nil), "map[string]int(nil)", ""},
		{map[string]int{"b": 2, "a": 1}, `map[string]int{"a": 1, "b": 2}`, ""},
		{map[int8][]string{-1: nil, 2: {"x"}}, `map[int8][]string{-1: nil, 2: {"x"}}`, ""},
		{map[[2]int]bool{{1, 2}: true, {1, 1}: false}, "map[[2]int]bool{{1, 1}: false, {1, 2}: true}", ""},
		{map[bool]int{true: 1, false: 0}, "map[bool]int{false: 0, true: 1}", ""},
		{math.NaN(), "", goNonFinite},
		{math.Inf(1), "", goNonFinite},
		{[]float32{float32(math.Inf(-1))}, "", goNonFinite},
		{map[float64]int{math.NaN(): 1}, "", goNonFinite},
		{math.Copysign(0, -1), "", goNegativeZero},
		{celsius(-3), "", goUnsupported},
		{[]celsius{1}, "", goUnsupported},
		{[]any{1}, "", goUnsupported},
		{struct{}{}, "", goUnsupported},
		{new(int), "", goUnsupported},
		{complex(1, 2), "", goUnsupported},
		{nil, "", goUnsupported},
		{strings.Repeat("a", goExprLimit-2), `"` + strings.Repeat("a", goExprLimit-2) + `"`, ""},
		{strings.Repeat("a", goExprLimit-1), "", goTooLong},
		{make([]int, goExprLimit+1), "", goTooLong},
		{make([]int, goExprLimit/3), "", goTooLong},
	} {
		expr, reason := goExpr(tc.value)
		if expr != tc.expr || reason != tc.reason {
			if len(expr) > 80 {
				expr = expr[:80] + "..."
			}
			t.Errorf("goExpr(%T) = %q, %q; want %q, %q", tc.value, expr, reason, tc.expr, tc.reason)
			continue
		}
		if expr != "" {
			checkGoExprRoundTrip(t, tc.value)
		}
	}
}

// Sorting a map literal can compare the two keys in either order.
func TestCompareBoolKeys(t *testing.T) {
	for _, tc := range []struct {
		a, b bool
		want int
	}{
		{false, false, 0},
		{false, true, -1},
		{true, false, 1},
		{true, true, 0},
	} {
		if got := compareKeys(reflect.ValueOf(tc.a), reflect.ValueOf(tc.b)); got != tc.want {
			t.Errorf("compareKeys(%t, %t) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestGoExprRoundTrip(t *testing.T) {
	finite := Filter(AnyFloat64(), func(f float64) bool {
		return !math.IsNaN(f) && !math.IsInf(f, 0) && !(f == 0 && math.Signbit(f))
	})
	finite32 := Map(finite, func(f float64) float32 { return float32(f) })
	finite32 = Filter(finite32, func(f float32) bool {
		return !math.IsInf(float64(f), 0) && !(f == 0 && math.Signbit(float64(f)))
	})
	values := OneOf(
		AsAny(Bool()), AsAny(String()), AsAny(Int()), AsAny(Integer[int8]()), AsAny(Integer[int16]()),
		AsAny(Int32()), AsAny(Int64()), AsAny(Uint()), AsAny(Byte()), AsAny(Integer[uint16]()),
		AsAny(Uint32()), AsAny(Uint64()), AsAny(Integer[uintptr]()), AsAny(finite), AsAny(finite32),
		AsAny(SliceOf(Int64())), AsAny(SliceOf(finite32)), AsAny(SliceOf(SliceOf(Uint64()))),
		AsAny(MapOf(String(), SliceOf(finite))), AsAny(MapOf(Integer[int8](), Bool())),
		AsAny(Map(SliceOfN(Int(), 3, 3), func(xs []int) [3]int { return [3]int(xs) })),
	)
	Check(t, func(t *T) {
		checkGoExprRoundTrip(t, values.Draw(t, "v"))
	})
}

func TestReportJSONGoExpressions(t *testing.T) {
	type celsius int8
	inner := Custom("inner", func(pt *T) int { return Just(5).Draw(pt, "child") })
	f, _ := reportedFailure(t, func(pt *T) {
		xs := Just([]int{3, 1, 2}).Draw(pt, "xs")
		m := Just(map[string]int{"a": 1}).Draw(pt, "m")
		Just(celsius(-3)).Draw(pt, "temperature")
		inner.Draw(pt, "outer")
		Just(int8(-3)).Draw(pt, "")
		slices.Sort(xs)
		m["a"] = 9
		Custom("stops", func(pt *T) int { pt.Fatal("stop"); return 0 }).Draw(pt, "stops")
	})
	type draw struct{ label, expr, reason string }
	var got []draw
	for _, d := range f.Draws {
		expr := "<null>"
		if d.Go != nil {
			expr = *d.Go
		}
		got = append(got, draw{d.Label, expr, d.GoReason})
	}
	want := []draw{
		{"xs", "[]int{3, 1, 2}", ""},
		{"m", `map[string]int{"a": 1}`, ""},
		{"temperature", "<null>", goUnsupported},
		{"outer", "5", ""},
		{"child", "<null>", goNestedDraw},
		{"", "int8(-3)", ""},
		{"stops", "<null>", goUnfinishedDraw},
	}
	if len(got) == len(want) {
		want[5].label = got[5].label // the generator and the call site
	}
	if !slices.Equal(got, want) {
		t.Fatalf("draws = %+v, want %+v", got, want)
	}
	if f.Draws[0].Value != "[]int{1, 2, 3}" || f.Draws[1].Value != `map[string]int{"a":9}` {
		t.Fatalf("value should show the case's end: %+v", f.Draws[:2])
	}
}

func TestReportJSONGoExpressionsWitnessAndReplay(t *testing.T) {
	defaultFlags(t)
	path := filepath.Join(t.TempDir(), "report.jsonl")
	CheckExists(&fakeTB{name: t.Name()}, func(pt *T) { Just(uint8(200)).Draw(pt, "b") },
		ReportJSON(path), Seed(1), Checks(1), ShrinkTime(0))
	w := readReports(t, path)[0].Witness
	if w == nil || len(w.Draws) != 1 || w.Draws[0].Go == nil || *w.Draws[0].Go != "uint8(200)" {
		t.Fatalf("witness = %+v", w)
	}

	// A saved case replays with the same comments, so the field does not
	// make it stale, and the replay report describes the replayed value.
	dir := t.TempDir()
	prop := func(pt *T) { Just([]string{"a"}).Draw(pt, "xs"); pt.Fatal("broken") }
	opts := []Option{TestdataDir(dir), Seed(1), Checks(1), ShrinkTime(0)}
	Check(&fakeTB{name: "saved"}, prop, opts...)
	Check(&fakeTB{name: "saved"}, prop, append(opts, ReportJSON(path))...)
	r := readReports(t, path)[1]
	if len(r.SavedCases) != 1 || r.SavedCases[0].Stale || len(r.Failures) != 1 ||
		r.Failures[0].Draws[0].Go == nil || *r.Failures[0].Draws[0].Go != `[]string{"a"}` {
		t.Fatalf("replay report = %+v", r)
	}
}

func TestGoExprsOffWithoutJSON(t *testing.T) {
	cfg, err := newConfig(nil)
	if err != nil {
		t.Fatal(err)
	}
	r := &runner{tb: &fakeTB{name: t.Name()}, prop: func(pt *T) { Just(1).Draw(pt, "x") }, cfg: cfg}
	pt := r.run(nil, 1, nil)
	if pt.draws[0].goExpr != "" || pt.draws[0].goReason != "" {
		t.Fatalf("draw = %+v", pt.draws[0])
	}
}
