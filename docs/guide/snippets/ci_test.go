// SPDX-FileCopyrightText: 2026 Yoshi Yamaguchi <ymotongpoo@gmail.com>
// SPDX-License-Identifier: Apache-2.0

package snippets

import (
	"strconv"
	"testing"

	"go.ymotongpoo.com/pbt"
)

// snippet: decimal
func TestDecimal(t *testing.T) {
	opts := []pbt.Option{pbt.CheckCoverage()}
	if testing.Short() {
		opts = append(opts, pbt.Checks(20))
	}
	pbt.Check(t, func(t *pbt.T) {
		n := pbt.IntRange(-999, 999).Draw(t, "n")
		t.Cover(n < 0, 10, "negative")
		got, err := strconv.Atoi(strconv.Itoa(n))
		if err != nil || got != n {
			t.Fatalf("round trip of %d gave %d, %v", n, got, err)
		}
	}, opts...)
}

// snippet: end
