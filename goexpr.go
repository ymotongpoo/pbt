// SPDX-FileCopyrightText: 2026 Yoshi Yamaguchi <ymotongpoo@gmail.com>
// SPDX-License-Identifier: Apache-2.0

package pbt

import (
	"cmp"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// goExprLimit is the longest Go expression, in bytes, that a JSON report
// gives for a draw. A longer value gets the reason goTooLong instead of a
// cut expression.
const goExprLimit = 1 << 16

// The reasons a JSON draw gives when its go field is null.
const (
	goNestedDraw     = "nested_draw"
	goUnfinishedDraw = "unfinished_draw"
	goUnsupported    = "unsupported_type"
	goNonFinite      = "non_finite_float"
	goNegativeZero   = "negative_zero"
	goTooLong        = "too_long"
)

// predeclared lists the types whose values goExpr writes as literals. A
// defined type such as type Celsius int8 is a different reflect.Type, so
// it is not in the map.
var predeclared = map[reflect.Type]bool{}

func init() {
	for _, v := range []any{
		false, "", int(0), int8(0), int16(0), int32(0), int64(0),
		uint(0), uint8(0), uint16(0), uint32(0), uint64(0), uintptr(0),
		float32(0), float64(0),
	} {
		predeclared[reflect.TypeOf(v)] = true
	}
}

// goExprSupported reports whether goExpr can write values of type rt:
// predeclared scalars, and unnamed slices, arrays and maps of them.
func goExprSupported(rt reflect.Type) bool {
	if predeclared[rt] {
		return true
	}
	if rt.Name() != "" {
		return false
	}
	switch rt.Kind() {
	case reflect.Slice, reflect.Array:
		return goExprSupported(rt.Elem())
	case reflect.Map:
		return goExprSupported(rt.Key()) && goExprSupported(rt.Elem())
	}
	return false
}

// goExpr writes v as a Go expression of its own type, so that x := expr
// declares x with the type of v. It returns the expression, or "" and one
// of the reasons above.
func goExpr(v any) (string, string) { return goExprWithin(v, goExprLimit) }

// goExprWithin is goExpr with another size limit, for tests.
func goExprWithin(v any, limit int) (string, string) {
	if v == nil {
		return "", goUnsupported
	}
	rv := reflect.ValueOf(v)
	if !goExprSupported(rv.Type()) {
		return "", goUnsupported
	}
	w := goWriter{limit: limit}
	if reason := w.value(rv, true); reason != "" {
		return "", reason
	}
	return w.b.String(), ""
}

type goWriter struct {
	b     strings.Builder
	limit int
}

func (w *goWriter) write(s string) string {
	if w.b.Len()+len(s) > w.limit {
		return goTooLong
	}
	w.b.WriteString(s)
	return ""
}

// value writes rv. At the top, the expression carries its type; inside a
// composite literal, elements are untyped constants and nested literals
// omit their type, which the enclosing literal gives.
func (w *goWriter) value(rv reflect.Value, top bool) string {
	rt := rv.Type()
	switch rt.Kind() {
	case reflect.Slice, reflect.Map:
		if rv.IsNil() {
			if top {
				return w.write(rt.String() + "(nil)")
			}
			return w.write("nil")
		}
		// Each element takes at least one byte, so a longer collection
		// cannot fit; stop before walking it.
		if rv.Len() > w.limit {
			return goTooLong
		}
	}
	switch rt.Kind() {
	case reflect.Slice, reflect.Array:
		if top {
			if r := w.write(rt.String()); r != "" {
				return r
			}
		}
		if r := w.write("{"); r != "" {
			return r
		}
		for i := range rv.Len() {
			if i > 0 {
				if r := w.write(", "); r != "" {
					return r
				}
			}
			if r := w.value(rv.Index(i), false); r != "" {
				return r
			}
		}
		return w.write("}")
	case reflect.Map:
		if top {
			if r := w.write(rt.String()); r != "" {
				return r
			}
		}
		if r := w.write("{"); r != "" {
			return r
		}
		keys := rv.MapKeys()
		slices.SortFunc(keys, compareKeys)
		for i, k := range keys {
			if i > 0 {
				if r := w.write(", "); r != "" {
					return r
				}
			}
			if r := w.value(k, false); r != "" {
				return r
			}
			if r := w.write(": "); r != "" {
				return r
			}
			if r := w.value(rv.MapIndex(k), false); r != "" {
				return r
			}
		}
		return w.write("}")
	}
	// A quoted string takes at least its length and two quotes; stop
	// before quoting a string that cannot fit.
	if rt.Kind() == reflect.String && rv.Len() > w.limit-w.b.Len()-2 {
		return goTooLong
	}
	lit, reason := scalarLiteral(rv, top)
	if reason != "" {
		return reason
	}
	if top {
		switch rt.Kind() {
		case reflect.Bool, reflect.String, reflect.Int, reflect.Float64:
			// The default type of the untyped constant is already rt.
		default:
			lit = rt.String() + "(" + lit + ")"
		}
	}
	return w.write(lit)
}

// scalarLiteral writes a constant of a predeclared scalar type. A float64
// at the top keeps a decimal point or an exponent, so that it is not an
// integer constant.
func scalarLiteral(rv reflect.Value, top bool) (string, string) {
	switch rv.Kind() {
	case reflect.Bool:
		return strconv.FormatBool(rv.Bool()), ""
	case reflect.String:
		return strconv.Quote(rv.String()), ""
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(rv.Int(), 10), ""
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return strconv.FormatUint(rv.Uint(), 10), ""
	case reflect.Float32, reflect.Float64:
		f := rv.Float()
		switch {
		case math.IsNaN(f) || math.IsInf(f, 0):
			return "", goNonFinite
		case f == 0 && math.Signbit(f):
			return "", goNegativeZero
		}
		s := strconv.FormatFloat(f, 'g', -1, rv.Type().Bits())
		if top && rv.Kind() == reflect.Float64 && !strings.ContainsAny(s, ".e") {
			s += ".0"
		}
		return s, ""
	}
	return "", goUnsupported
}

// compareKeys orders map keys of a supported type: false before true,
// numbers by value, strings by bytes, and arrays element by element.
func compareKeys(a, b reflect.Value) int {
	switch a.Kind() {
	case reflect.Bool:
		x, y := a.Bool(), b.Bool()
		switch {
		case x == y:
			return 0
		case !x:
			return -1
		}
		return 1
	case reflect.String:
		return strings.Compare(a.String(), b.String())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return cmp.Compare(a.Int(), b.Int())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return cmp.Compare(a.Uint(), b.Uint())
	case reflect.Float32, reflect.Float64:
		return cmp.Compare(a.Float(), b.Float())
	case reflect.Array:
		for i := range a.Len() {
			if c := compareKeys(a.Index(i), b.Index(i)); c != 0 {
				return c
			}
		}
	}
	return 0
}
