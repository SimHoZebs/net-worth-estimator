package safespending

import (
	"slices"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func fixturePaycheckRow(date string, received bool, statements []types.SafeSpendingPaycheckStatement, bills ...types.SafeSpendingBill) types.SafeSpendingPaycheck {
	return types.SafeSpendingPaycheck{
		Date:       date,
		Received:   received,
		Statements: statements,
		Bills:      bills,
		Left:       money(0),
	}
}

func openStatement(close string) types.SafeSpendingPaycheckStatement {
	return types.SafeSpendingPaycheckStatement{CardAccountID: "card-a", Close: close, Kind: "open"}
}

// Ported from the former client shownPaychecks tests: the range logic now
// lives in the ledger owner and serves its dates on the summary.
func TestShownPaycheckDatesEmptyLedger(t *testing.T) {
	if got := shownPaycheckDates(nil, "2026-12-22"); len(got) != 0 {
		t.Fatalf("shown = %v, want empty", got)
	}
}

func TestShownPaycheckDatesIncludesDefaultPaycheck(t *testing.T) {
	paychecks := []types.SafeSpendingPaycheck{
		fixturePaycheckRow("2026-12-01", true, nil),
		fixturePaycheckRow("2026-12-30", false, nil),
	}
	got := shownPaycheckDates(paychecks, "")
	if !slices.Equal(got, []string{"2026-12-30"}) {
		t.Fatalf("shown = %v, want the first unreceived paycheck only", got)
	}
}

func TestShownPaycheckDatesIncludesLatestReceivedWithVisibleBill(t *testing.T) {
	billRow := types.SafeSpendingBill{ID: "received-bill", Date: "2026-12-21", Amount: money(10), Status: "paid"}
	paychecks := []types.SafeSpendingPaycheck{
		fixturePaycheckRow("2026-12-01", true, nil, billRow),
		fixturePaycheckRow("2026-12-30", false, nil),
	}
	got := shownPaycheckDates(paychecks, "2026-12-22")
	if !slices.Equal(got, []string{"2026-12-01", "2026-12-30"}) {
		t.Fatalf("shown = %v, want the received paycheck with a visible bill plus the default", got)
	}

	// A bill dated on the cutoff is not visible under it, so it cannot pull
	// in the received paycheck.
	onCutoff := billRow
	onCutoff.Date = "2026-12-22"
	paychecks[0].Bills = []types.SafeSpendingBill{onCutoff}
	got = shownPaycheckDates(paychecks, "2026-12-22")
	if !slices.Equal(got, []string{"2026-12-30"}) {
		t.Fatalf("shown = %v, want the default only", got)
	}

	// With no cutoff, any served bill row counts.
	got = shownPaycheckDates(paychecks, "")
	if !slices.Contains(got, "2026-12-01") {
		t.Fatalf("shown = %v, want the received paycheck without a cutoff", got)
	}
}

func TestShownPaycheckDatesExtendsToOpenStatements(t *testing.T) {
	closed := types.SafeSpendingPaycheckStatement{CardAccountID: "card-a", Close: "2026-11-17", Kind: "closed"}
	paychecks := []types.SafeSpendingPaycheck{
		fixturePaycheckRow("2026-11-30", true, nil),
		fixturePaycheckRow("2026-12-30", false, []types.SafeSpendingPaycheckStatement{openStatement("2026-12-17")}),
		fixturePaycheckRow("2027-01-30", false, nil),
		fixturePaycheckRow("2027-02-28", false, []types.SafeSpendingPaycheckStatement{openStatement("2027-02-17")}),
		fixturePaycheckRow("2027-03-30", false, []types.SafeSpendingPaycheckStatement{closed}),
	}
	got := shownPaycheckDates(paychecks, "")
	want := []string{"2026-12-30", "2027-01-30", "2027-02-28"}
	if !slices.Equal(got, want) {
		t.Fatalf("shown = %v, want %v (closed statements do not extend the range)", got, want)
	}
}
