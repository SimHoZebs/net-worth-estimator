package integrationledger

import (
	"testing"
)

// Completeness against duplication: row identities stay unique across
// the list, the findings, and the diagram sources, and the repeat bank
// feed adds nothing and resurrects nothing.

func TestLedgerIdentitiesUniqueAcrossSurfaces(t *testing.T) {
	world := ledgerSetup(t, nil)
	ledgerDeletePhantom(t, world)
	findings, _ := ledgerDetect(t, world.ownerSC)

	seen := map[string]string{}
	claim := func(id, surface string) {
		if first, dup := seen[id]; dup {
			t.Fatalf("row %s on %s and %s", id, first, surface)
		}
		seen[id] = surface
	}
	for _, row := range ledgerList(t, world) {
		claim(row.ID, "list")
	}
	for _, finding := range findings {
		if _, ok := seen[finding.TransactionID]; !ok {
			t.Fatalf("finding row %s names no listed row", finding.TransactionID)
		}
	}
	graph := ledgerFlows(t, world, world.expected.WindowStart, world.expected.WindowEnd)
	for id := range ledgerEdgeSources(graph) {
		if _, ok := seen[id]; !ok {
			t.Fatalf("diagram source %s names no listed row", id)
		}
	}
}

func TestLedgerResyncAddsNothing(t *testing.T) {
	world := ledgerSetup(t, nil)
	ledgerDeletePhantom(t, world)
	before, err := world.ownerSC.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	beforeIDs := map[string]bool{}
	for _, transaction := range before.Transactions {
		beforeIDs[transaction.ID] = true
	}
	// The pack repeats its final feed: the repeat must add no rows and
	// must not resurrect the deleted phantom.
	feeds := world.pack.BankFeeds()
	ledgerApplyFeeds(t, world, len(feeds)-1, len(feeds))
	after, err := world.ownerSC.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	if len(after.Transactions) != len(before.Transactions) {
		t.Fatalf("transactions = %d after re-sync, want %d", len(after.Transactions), len(before.Transactions))
	}
	for _, transaction := range after.Transactions {
		if !beforeIDs[transaction.ID] {
			t.Fatalf("re-sync minted row %q", transaction.Name)
		}
		if transaction.Name == "PHANTOM" {
			t.Fatal("deleted phantom resurrected by re-sync")
		}
	}
	// The findings still cover exactly the four grocery rows.
	findings, _ := ledgerDetect(t, world.ownerSC)
	if len(findings) != world.expected.DetectCount {
		t.Fatalf("findings = %d after re-sync, want %d", len(findings), world.expected.DetectCount)
	}
}
