// SPDX-FileCopyrightText: 2026 Yoshi Yamaguchi <ymotongpoo@gmail.com>
// SPDX-License-Identifier: Apache-2.0

package format

import (
	"testing"

	"go.ymotongpoo.com/pbt"
)

// checkMinimumSeeds detects alternatives whose tails fail to realign.
func checkMinimumSeeds(t *testing.T, g pbt.Gen[string], want string) {
	t.Helper()
	shrinksTo(t, g, always[string], want)
}
