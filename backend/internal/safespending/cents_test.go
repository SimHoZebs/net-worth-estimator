package safespending

import (
	"testing"

	moneypkg "github.com/simhozebs/net-worth-estimator/backend/internal/money"
)

// TestSafeSpendingSummaryCentsExact pins cent-exactness of every money field
// the summary serves, across every characterization fixture and cut, plus
// the bills identity paid + scheduled = total and the left identity.
func TestSafeSpendingSummaryCentsExact(t *testing.T) {
	assertPtrCents := func(label string, value *float64) {
		t.Helper()
		if value == nil {
			return
		}
		if _, ok := moneypkg.Cents(*value); !ok || moneypkg.Round(*value) != *value {
			t.Fatalf("%s = %v is not cent-exact", label, *value)
		}
	}
	assertCents := func(label string, value float64) {
		t.Helper()
		if _, ok := moneypkg.Cents(value); !ok || moneypkg.Round(value) != value {
			t.Fatalf("%s = %v is not cent-exact", label, value)
		}
	}

	for _, fixture := range characterizationFixtures(t) {
		for _, cut := range cutGrid(t, fixture.closingDay, fixture.payoffDay) {
			summary := BuildAtCut(fixture.model, fixture.settings, nil, cut.cut)
			assertPtrCents("forecastCashRoom", summary.ForecastCashRoom)
			assertPtrCents("cash.available", summary.Cash.Available)
			assertPtrCents("cash.paycheckToday", summary.Cash.PaycheckToday)
			assertPtrCents("cash.dueBeforeNextPaycheck", summary.Cash.DueBeforeNextPaycheck)
			assertPtrCents("cash.spare", summary.Cash.Spare)
			for _, bill := range summary.Bills {
				assertPtrCents("bill.amount", bill.Amount)
			}
			for _, purchase := range summary.PlannedPurchases {
				assertPtrCents("savedByHorizon", purchase.SavedByHorizon)
			}
			for _, paycheck := range summary.Paychecks {
				assertPtrCents("paycheck.amount", paycheck.Amount)
				assertPtrCents("paycheck.billsTotal", paycheck.BillsTotal)
				assertPtrCents("paycheck.billsPaid", paycheck.BillsPaid)
				assertPtrCents("paycheck.billsScheduled", paycheck.BillsScheduled)
				assertCents("paycheck.savingsGoal", paycheck.SavingsGoal)
				assertPtrCents("paycheck.left", paycheck.Left)
				assertPtrCents("paycheck.cashLow", paycheck.CashLow)
				assertPtrCents("paycheck.purchasesTotal", paycheck.PurchasesTotal)
				for _, statement := range paycheck.Statements {
					assertPtrCents("statement.amount", statement.Amount)
					assertPtrCents("statement.outstanding", statement.Outstanding)
				}
				for _, bill := range paycheck.Bills {
					assertPtrCents("paycheck bill.amount", bill.Amount)
				}
				for _, draw := range paycheck.Purchases {
					assertCents("purchase draw.amount", draw.Amount)
				}
				if paycheck.BillsPaid != nil && paycheck.BillsScheduled != nil && paycheck.BillsTotal != nil {
					paidCents, _ := moneypkg.Cents(*paycheck.BillsPaid)
					scheduledCents, _ := moneypkg.Cents(*paycheck.BillsScheduled)
					totalCents, _ := moneypkg.Cents(*paycheck.BillsTotal)
					if paidCents+scheduledCents != totalCents {
						t.Fatalf("fixture %s cut %s: bills identity %d + %d != %d", fixture.name, cut.name, paidCents, scheduledCents, totalCents)
					}
				}
				if paycheck.PurchasesTotal != nil && paycheck.Left != nil && paycheck.Amount != nil && paycheck.BillsTotal != nil {
					drawCents := int64(0)
					for _, draw := range paycheck.Purchases {
						cents, _ := moneypkg.Cents(draw.Amount)
						drawCents += cents
					}
					purchasesCents, _ := moneypkg.Cents(*paycheck.PurchasesTotal)
					if drawCents != purchasesCents {
						t.Fatalf("fixture %s cut %s: purchasesTotal %d != sum of draws %d", fixture.name, cut.name, purchasesCents, drawCents)
					}
					// Left = amount − bills − savingsGoal − statements − purchases.
					amountCents, _ := moneypkg.Cents(*paycheck.Amount)
					billsCents, _ := moneypkg.Cents(*paycheck.BillsTotal)
					savingsCents, _ := moneypkg.Cents(paycheck.SavingsGoal)
					leftCents, _ := moneypkg.Cents(*paycheck.Left)
					wantLeft := amountCents - billsCents - savingsCents - purchasesCents
					statementsKnown := true
					for _, statement := range paycheck.Statements {
						if statement.Amount == nil {
							statementsKnown = false
							break
						}
						cents, _ := moneypkg.Cents(*statement.Amount)
						wantLeft -= cents
					}
					if statementsKnown && wantLeft != leftCents {
						t.Fatalf("fixture %s cut %s: left identity want %d cents, got %d", fixture.name, cut.name, wantLeft, leftCents)
					}
				}
			}
		}
	}
}
