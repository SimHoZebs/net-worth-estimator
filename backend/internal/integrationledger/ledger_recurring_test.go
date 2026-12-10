package integrationledger

import (
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Completeness: the four monthly grocery charges are proposed as a
// monthly pattern, while the lookalike rows — same amount at other
// merchants, near-duplicate merchant spellings, pending, void, and
// deleted rows — never join it. Detection runs the real detector over
// the real claimed snapshot.

func TestLedgerRecurringProposesMonthlyCharge(t *testing.T) {
	world := ledgerSetup(t, nil)
	ledgerDeletePhantom(t, world)
	want := world.expected

	findings, _ := ledgerDetect(t, world.ownerSC)
	byTransaction := map[string]types.AnalysisFinding{}
	for _, finding := range findings {
		if finding.Kind != "recurring" {
			t.Fatalf("finding kind = %q, want recurring", finding.Kind)
		}
		byTransaction[finding.TransactionID] = finding
	}
	byName := ledgerTransactionIDs(t, world.ownerSC)
	groceries := byName["GROCER 123"]
	if len(groceries) != want.DetectCount {
		t.Fatalf("grocery rows = %d, want %d", len(groceries), want.DetectCount)
	}
	for _, id := range groceries {
		finding, ok := byTransaction[id]
		if !ok {
			t.Fatalf("grocery row %s has no monthly proposal", id)
		}
		if finding.Product != want.DetectCadence || finding.Provider != want.DetectMerchant {
			t.Fatalf("finding = %+v, want %s %s", finding, want.DetectMerchant, want.DetectCadence)
		}
		if len(finding.Evidence) == 0 {
			t.Fatalf("finding %s carries no evidence", id)
		}
	}
	// Lookalikes never join: same amount elsewhere, near-duplicate
	// spellings, pending, void, and (deleted) phantom rows.
	for _, name := range []string{"FUEL STOP", "GROCERY OUTLET", "CORNER GROCER", "PENDING EATS", "VOIDED MART"} {
		for _, id := range byName[name] {
			if _, ok := byTransaction[id]; ok {
				t.Fatalf("lookalike row %q joined the monthly proposal", name)
			}
		}
	}
	if len(findings) != want.DetectCount {
		t.Fatalf("findings = %d, want exactly the %d grocery rows", len(findings), want.DetectCount)
	}
}
