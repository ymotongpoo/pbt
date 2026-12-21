// SPDX-FileCopyrightText: 2026 Yoshi Yamaguchi <ymotongpoo@gmail.com>
// SPDX-License-Identifier: Apache-2.0

package ledger

import (
	"fmt"
	"strings"
	"testing"

	"go.ymotongpoo.com/pbt"
)

// namedAudit checks the same invariants as audit. Both causes share the
// audit postcondition's automatic identity, so name the violated rule.
// Names omit account names and balances to keep shrinking on that rule.
func (h *harness) namedAudit(t *pbt.T) pbt.CommandGen {
	return pbt.Just(pbt.Command{Name: "audit",
		Run: func(pbt.Env) any { return h.ledger.Balances() },
		Post: func(_ pbt.Env, got any) error {
			balances := got.(map[string]int)
			total := 0
			// A fixed account order also makes the first overdraft stable.
			for _, name := range accounts {
				bal := balances[name]
				if bal < 0 {
					t.Signature("overdrawn account")
					return fmt.Errorf("%s is overdrawn: %d", name, bal)
				}
				total += bal
			}
			if want := opening * len(accounts); total != want {
				t.Signature("money not conserved")
				return fmt.Errorf("the ledger holds %d, want %d", total, want)
			}
			return nil
		}})
}

func namedInvariants(opts Options) pbt.Property {
	return func(t *pbt.T) {
		h := &harness{ledger: newLedger(opts)}
		commands := func() pbt.CommandGen {
			return pbt.Frequency(pbt.W(3, h.anyTransfer()), pbt.W(1, h.namedAudit(t)))
		}
		pbt.Commands(nil, commands, pbt.Length(0, 20)).Draw(t, "cmds").RunSequential(t)
	}
}

func TestLedgerNamedInvariants(t *testing.T) {
	pbt.Check(t, namedInvariants(Options{}), pbt.Seed(1))
}

func TestAuditCausesAreCaught(t *testing.T) {
	failures := pbt.CheckFails(t, namedInvariants(Options{
		AllowSelfTransfer: true,
		AllowOverdraft:    true,
	}), pbt.Seed(1), pbt.MaxFailures(2))
	if len(failures) != 2 {
		t.Fatalf("got %d failures, want 2", len(failures))
	}
	// The order of the two causes is not part of the contract of the test.
	causes := map[string]bool{}
	var reports []string
	for _, f := range failures {
		t.Logf("counterexample:\n%s", f.Report)
		if f.Kind != pbt.FailurePostcondition {
			t.Errorf("kind = %v, want %v", f.Kind, pbt.FailurePostcondition)
		}
		if !f.HasSignature {
			t.Errorf("the failure has no signature:\n%s", f.Report)
		}
		causes[f.Signature] = true
		reports = append(reports, f.Report)
	}
	if len(causes) != 2 || !causes["money not conserved"] || !causes["overdrawn account"] {
		t.Errorf("signatures = %v, want money not conserved and overdrawn account", causes)
	}
	report := strings.Join(reports, "\n")
	for _, want := range []string{
		"failure 1 of 2:", "failure 2 of 2:",
		`failure was named "overdrawn account"`,
		`failure was named "money not conserved"`,
		"postcondition of audit() failed:", "is overdrawn:", "the ledger holds",
	} {
		if !strings.Contains(report, want) {
			t.Errorf("expected %q in the audit report:\n%s", want, report)
		}
	}
}
