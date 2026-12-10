package safespending

import (
	"strings"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func TestUnknownClosingDayCardLeavesLeftNullWithReason(t *testing.T) {
	model, settings := paydayFixture(t)
	// card-a has no closing day.
	for i := range model.Accounts {
		if model.Accounts[i].ID == "card-a" {
			model.Accounts[i].StatementClosingDay = nil
		}
	}
	summary := BuildAtCut(model, settings, nil, stamp(paydayCut))
	foundReason := false
	for _, r := range summary.Reasons {
		if strings.HasPrefix(r, ReasonCardClosingDayUnknown) && strings.Contains(r, "Card A") {
			foundReason = true
		}
	}
	if !foundReason {
		t.Fatalf("missing %s reason naming the card, got %+v", ReasonCardClosingDayUnknown, summary.Reasons)
	}
	if len(summary.Paychecks) == 0 {
		t.Fatal("no paychecks")
	}
	for _, p := range summary.Paychecks {
		if p.Left != nil {
			t.Fatalf("paycheck %s left=%v, want null", p.Date, *p.Left)
		}
		// no statements are invented for the unknown-day card
		for _, st := range p.Statements {
			if st.CardAccountID == "card-a" {
				t.Fatalf("statement invented for unknown-day card: %+v", st)
			}
		}
	}
	// cash check conservative: spare unknown, never silently zero
	if summary.Cash.Spare != nil {
		t.Fatalf("spare=%v, want null", *summary.Cash.Spare)
	}
	// purchase queue: card purchase on such a card is not placed with invented funding
	model.PlannedPurchases = append(model.PlannedPurchases, types.PlannedPurchase{
		ID: "p1", Cost: 10, Enabled: true, FundingAccountID: strptr("card-a"), EarliestDate: "2026-11-01", Priority: 0,
	})
	summary = BuildAtCut(model, settings, nil, stamp(paydayCut))
	for _, pp := range summary.PlannedPurchases {
		if pp.PurchaseID == "p1" {
			if pp.Status == purchaseStatusPlaced || pp.Status == purchaseStatusSaving {
				t.Fatalf("purchase placed on unknown-day card: %+v", pp)
			}
		}
	}
}

func TestUnknownClosingDayCardSetAsideNotSaving(t *testing.T) {
	model, settings := paydayFixture(t)
	for i := range model.Accounts {
		if model.Accounts[i].ID == "card-a" {
			model.Accounts[i].StatementClosingDay = nil
		}
	}
	setAside := 5.0
	model.PlannedPurchases = append(model.PlannedPurchases, types.PlannedPurchase{
		ID: "p-save", Cost: 20, Enabled: true, FundingAccountID: strptr("card-a"), EarliestDate: "2026-11-01", Priority: 0, SetAsidePerPaycheck: &setAside,
	})
	summary := BuildAtCut(model, settings, nil, stamp(paydayCut))
	for _, pp := range summary.PlannedPurchases {
		if pp.PurchaseID != "p-save" {
			continue
		}
		if pp.Status == purchaseStatusSaving || pp.Status == purchaseStatusPlaced {
			t.Fatalf("set-aside purchase on unknown-day card placed: %+v", pp)
		}
		if pp.Status != purchaseStatusUnplaced || pp.Reason == nil || *pp.Reason != reasonUnknown {
			t.Fatalf("set-aside on unknown-day card = %+v, want unplaced/unknown", pp)
		}
	}
}
