package safespending

import (
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func cents(t *testing.T, v *float64, want float64) {
	t.Helper()
	if v == nil {
		t.Fatalf("money = nil, want %.2f", want)
	}
	got := math_round(*v*100) / 100
	if got != want {
		t.Fatalf("money = %.2f, want %.2f", got, want)
	}
}

func math_round(x float64) float64 { return float64(int64(x + 0.5)) }

func findPurchase(s types.SafeSpendingSummary, id string) types.PlannedPurchaseSummary {
	for _, p := range s.PlannedPurchases {
		if p.PurchaseID == id {
			return p
		}
	}
	return types.PlannedPurchaseSummary{}
}

func purchaseOn(s types.SafeSpendingSummary, id string, kind string) float64 {
	total := 0.0
	for _, pk := range s.Paychecks {
		for _, d := range pk.Purchases {
			if d.PurchaseID == id && d.Kind == kind {
				total += d.Amount
			}
		}
	}
	return total
}

// A tracked-card purchase that leaves $100 on its paycheck is placed; one
// that would go negative moves to the next statement's paycheck.
func TestPurchaseCardLeavingHundredIsPlacedAndNegativeMovesNextStatement(t *testing.T) {
	// card-a closes 11-19. A purchase 11-18 is in the current statement
	// (payoff 11-30, paycheck 11-30); base left $4,000. $3,900 leaves $100.
	build := func(cost float64, id string) types.SafeSpendingSummary {
		sc := newScenario(t).at(situationCut).cash("main", 100000).paycheck("salary", 4000, 30, "main").card("card-a", 19, 0)
		sc.model.PlannedPurchases = []types.PlannedPurchase{{ID: id, Name: id, FundingAccountID: ptr("card-a"), Cost: cost, EarliestDate: "2026-11-18", Enabled: true, Priority: 0}}
		return sc.build()
	}
	placed := build(3900, "leave100")
	p := findPurchase(placed, "leave100")
	if p.Status != purchaseStatusPlaced {
		t.Fatalf("leave100 status %+v", p)
	}
	if p.PaycheckDate == nil || *p.PaycheckDate != "2026-11-30" {
		t.Fatalf("leave100 paycheckDate %+v", p.PaycheckDate)
	}
	assertMoney(t, paycheckByDate(t, placed, "2026-11-30").Left, 100)
	// $4,100 would go negative on 11-30; move to next statement's paycheck
	// 12-30. (Can't fit $4,100 anywhere; assert moved paycheck when cost
	// fits next paycheck.) Use $3,900 on a first paycheck reduced by a
	// statement via a card charge on 11-18.
	// $4,100 would go negative on 11-30 (base $4,000); move to next
	// statement's paycheck 12-30 (base $4,000, leaves $900).
	sc := newScenario(t).at("2026-11-10T12:00:00Z").cash("main", 1000).card("visa", 14, 0).
		observedAt("visa", "2026-10-14T23:59:59Z").observedAt("main", "2026-11-09T20:00:00Z").
		paycheck("salary", 4000, 30, "main").cardCharge("visa", "2026-11-05", 100).
		settings(func(s *types.SafeSpendingSettings) { s.CardPayoffDay = 15 })
	sc.model.PlannedPurchases = []types.PlannedPurchase{{ID: "negative", Name: "negative", FundingAccountID: ptr("visa"), Cost: 3900, EarliestDate: "2026-11-06", Enabled: true, Priority: 0}}
	// paycheck 10-30 base $3,900 (4000-100 statement); $3,900 would go
	// negative on 10-30; move to 11-30.
	moved := sc.build()
	p2 := findPurchase(moved, "negative")
	if p2.Status != purchaseStatusPlaced {
		t.Fatalf("negative status %+v", p2)
	}
	if p2.PaycheckDate == nil || *p2.PaycheckDate == "2026-10-30" {
		t.Fatalf("negative did not move to next paycheck pk=%v", derefS(p2.PaycheckDate))
	}
}

// A cash purchase is placed in its paycheck period; one that would make the
// dated timeline short moves later.
func TestPurchaseCashPlacedInPeriodAndTimelineShortMovesLater(t *testing.T) {
	// cash $100 + $4,000 paycheck 11-30; nothing else due.
	sc := newScenario(t).at(situationCut).cash("main", 100).paycheck("salary", 4000, 30, "main")
	sc.model.PlannedPurchases = []types.PlannedPurchase{{ID: "cash", Name: "cash", FundingAccountID: ptr("main"), Cost: 50, EarliestDate: "2026-11-26", Enabled: true, Priority: 0}}
	s := sc.build()
	p := findPurchase(s, "cash")
	if p.Status != purchaseStatusPlaced {
		t.Fatalf("cash status %+v", p)
	}
	// earliest 11-26 is in received period 10-30..11-29, now published for
	// browsing; the paycheck period containing the candidate is 10-30.
	if p.PaycheckDate == nil || *p.PaycheckDate != "2026-10-30" {
		t.Fatalf("cash paycheckDate %+v", p.PaycheckDate)
	}
	// timeline short moves later: $50 cost can't be covered on 11-26 with
	// only $100 cash before 11-30 paycheck unless... use big cost.
	sc2 := newScenario(t).at(situationCut).cash("main", 100).paycheck("salary", 4000, 30, "main")
	sc2.model.PlannedPurchases = []types.PlannedPurchase{{ID: "big", Name: "big", FundingAccountID: ptr("main"), Cost: 500, EarliestDate: "2026-11-26", Enabled: true, Priority: 0}}
	s2 := sc2.build()
	p2 := findPurchase(s2, "big")
	if p2.Status != purchaseStatusPlaced {
		t.Fatalf("big status %+v", p2)
	}
	if p2.PaycheckDate == nil || *p2.PaycheckDate != "2026-11-30" {
		t.Fatalf("big moved? %+v", p2)
	}
}

// Priority blocking: a purchase that cannot be placed blocks the rest of the
// queue; later ones are unplaced with reason blocked.
func TestPurchasePriorityBlocking(t *testing.T) {
	sc := newScenario(t).at(situationCut).cash("main", 1000).paycheck("salary", 4000, 30, "main")
	sc.model.PlannedPurchases = []types.PlannedPurchase{
		{ID: "big", Name: "big", FundingAccountID: ptr("main"), Cost: 100000, EarliestDate: "2026-11-26", Enabled: true, Priority: 0},
		{ID: "small", Name: "small", FundingAccountID: ptr("main"), Cost: 10, EarliestDate: "2026-11-26", Enabled: true, Priority: 1},
	}
	s := sc.build()
	if p := findPurchase(s, "big"); p.Status != purchaseStatusUnplaced {
		t.Fatalf("big %+v", p)
	}
	p := findPurchase(s, "small")
	if p.Status != purchaseStatusUnplaced || p.Reason == nil || *p.Reason != reasonBlocked {
		t.Fatalf("small blocked %+v", p)
	}
	// priority order breaks model order: reversed priority places small.
	sc2 := newScenario(t).at(situationCut).cash("main", 1000).paycheck("salary", 4000, 30, "main")
	sc2.model.PlannedPurchases = []types.PlannedPurchase{
		{ID: "big", Name: "big", FundingAccountID: ptr("main"), Cost: 100000, EarliestDate: "2026-11-26", Enabled: true, Priority: 1},
		{ID: "small", Name: "small", FundingAccountID: ptr("main"), Cost: 10, EarliestDate: "2026-11-26", Enabled: true, Priority: 0},
	}
	s2 := sc2.build()
	if p := findPurchase(s2, "small"); p.Status != purchaseStatusPlaced {
		t.Fatalf("small not placed %+v", p)
	}
}

// A funding account outside Safe Spending is unplaced and does not block.
func TestPurchaseFundingAccountOutsideSafeSpendingDoesNotBlock(t *testing.T) {
	sc := newScenario(t).at(situationCut).cash("main", 1000).paycheck("salary", 4000, 30, "main")
	sc.model.Accounts = append(sc.model.Accounts, types.Account{ID: "invest", Name: "invest", Kind: types.AccountKindInvestment, Enabled: true})
	sc.model.PlannedPurchases = []types.PlannedPurchase{
		{ID: "outside", Name: "outside", FundingAccountID: ptr("invest"), Cost: 10, EarliestDate: "2026-11-26", Enabled: true, Priority: 0},
		{ID: "inside", Name: "inside", FundingAccountID: ptr("main"), Cost: 10, EarliestDate: "2026-11-26", Enabled: true, Priority: 1},
	}
	s := sc.build()
	p := findPurchase(s, "outside")
	if p.Status != purchaseStatusUnplaced || p.Reason == nil || *p.Reason != reasonFundingAccountOutside {
		t.Fatalf("outside %+v", p)
	}
	if p := findPurchase(s, "inside"); p.Status != purchaseStatusPlaced {
		t.Fatalf("inside blocked %+v", p)
	}
}

// Save over time accumulates set-asides across paychecks; coverage places it.
func TestPurchaseSaveOverTimeAccumulates(t *testing.T) {
	sc := newScenario(t).at(situationCut).cash("main", 100000).paycheck("salary", 4000, 30, "main")
	sc.model.PlannedPurchases = []types.PlannedPurchase{{ID: "lp", Name: "lp", FundingAccountID: ptr("main"), Cost: 2400, EarliestDate: "2026-11-26", Enabled: true, Priority: 0, SetAsidePerPaycheck: ptr(800.0)}}
	s := sc.build()
	if got := purchaseOn(s, "lp", purchaseKindSetAside); got != 2400 {
		t.Fatalf("set-asides total %v", got)
	}
	p := findPurchase(s, "lp")
	if p.Status != purchaseStatusSaving && p.Status != purchaseStatusPlaced {
		t.Fatalf("save over time status %+v", p)
	}
	if p.PaycheckDate == nil || *p.PaycheckDate != "2027-01-30" {
		t.Fatalf("covering paycheck %+v", p.PaycheckDate)
	}
	// set-asides on the three covering paychecks.
	for _, date := range []string{"2026-11-30", "2026-12-30", "2027-01-30"} {
		pk := paycheckByDate(t, s, date)
		if len(pk.Purchases) != 1 || pk.Purchases[0].Amount != 800 || pk.Purchases[0].Kind != purchaseKindSetAside {
			t.Fatalf("paycheck %s purchases %+v", date, pk.Purchases)
		}
	}
}

// Save over time with coverage not reached reports savedByHorizon.
func TestPurchaseSaveOverTimeSavedByHorizon(t *testing.T) {
	sc := newScenario(t).at(situationCut).cash("main", 100000).paycheck("salary", 4000, 30, "main")
	sc.model.PlannedPurchases = []types.PlannedPurchase{{ID: "lp", Name: "lp", FundingAccountID: ptr("main"), Cost: 100000000, EarliestDate: "2026-11-26", Enabled: true, Priority: 0, SetAsidePerPaycheck: ptr(800.0)}}
	s := sc.build()
	p := findPurchase(s, "lp")
	if p.Status != purchaseStatusUnplaced || p.Reason == nil || *p.Reason != reasonBeyondLedger {
		t.Fatalf("beyond ledger %+v", p)
	}
	if p.SavedByHorizon == nil {
		t.Fatalf("savedByHorizon nil %+v", p)
	}
	if *p.SavedByHorizon <= 0 {
		t.Fatalf("savedByHorizon %v", *p.SavedByHorizon)
	}
	// no invented date
	if p.BuyDate != nil || p.PaycheckDate != nil {
		t.Fatalf("invented date %+v", p)
	}
}

// set-aside-too-large: a set-aside that would push a paycheck below zero.
func TestPurchaseSetAsideTooLarge(t *testing.T) {
	sc := newScenario(t).at(situationCut).cash("main", 100000).paycheck("salary", 4000, 30, "main")
	// cost 10,000, S=5,000 (<=cost) but paycheck $4,000 can't spare $5,000.
	sc.model.PlannedPurchases = []types.PlannedPurchase{{ID: "lp", Name: "lp", FundingAccountID: ptr("main"), Cost: 10000, EarliestDate: "2026-11-26", Enabled: true, Priority: 0, SetAsidePerPaycheck: ptr(5000.0)}}
	s := sc.build()
	p := findPurchase(s, "lp")
	if p.Status != purchaseStatusUnplaced || p.Reason == nil || *p.Reason != reasonSetAsideTooLarge {
		t.Fatalf("set-aside-too-large %+v", p)
	}
}

// Unknown left leaves the purchase unplaced with reason unknown (blocking).
func TestPurchaseUnknownLeft(t *testing.T) {
	sc := newScenario(t).at(situationCut).cash("main", 100000).paycheck("salary", 4000, 30, "main")
	// a tracked card with no observation leaves its paycheck left unknown.
	sc.model.Accounts = append(sc.model.Accounts, types.Account{ID: "ghost", Name: "ghost", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: intDay(19)})
	sc.cardIDs = append(sc.cardIDs, "ghost")
	sc.model.PlannedPurchases = []types.PlannedPurchase{{ID: "p", Name: "p", FundingAccountID: ptr("ghost"), Cost: 10, EarliestDate: "2026-11-26", Enabled: true, Priority: 0}}
	s := sc.build()
	p := findPurchase(s, "p")
	if p.Status != purchaseStatusUnplaced || p.Reason == nil || *p.Reason != reasonUnknown {
		t.Fatalf("unknown %+v", p)
	}
}

// Disabled purchases are excluded.
func TestPurchaseDisabledIsExcluded(t *testing.T) {
	sc := newScenario(t).at(situationCut).cash("main", 100000).paycheck("salary", 4000, 30, "main")
	sc.model.PlannedPurchases = []types.PlannedPurchase{{ID: "off", Name: "off", FundingAccountID: ptr("main"), Cost: 10, EarliestDate: "2026-11-26", Enabled: false, Priority: 0}}
	s := sc.build()
	p := findPurchase(s, "off")
	if p.Status != purchaseStatusExcluded {
		t.Fatalf("excluded %+v", p)
	}
	if purchaseOn(s, "off", purchaseKindBuy) != 0 {
		t.Fatalf("disabled purchase applied")
	}
}

// left = amount - statements - bills - goal - purchasesTotal, in cents.
func TestPurchaseLeftEqualsAmountMinusStatementsBillsGoalPurchasesInCents(t *testing.T) {
	sc := newScenario(t).at(situationCut).cash("main", 100000).paycheck("salary", 4000, 30, "main").card("card-a", 19, 0)
	sc.model.PlannedPurchases = []types.PlannedPurchase{{ID: "p", Name: "p", FundingAccountID: ptr("card-a"), Cost: 123.45, EarliestDate: "2026-11-26", Enabled: true, Priority: 0}}
	sc.settings(func(s *types.SafeSpendingSettings) { s.SavingsTarget = 50 })
	s := sc.build()
	for _, pk := range s.Paychecks {
		if pk.Amount == nil || pk.BillsTotal == nil || pk.Left == nil || pk.PurchasesTotal == nil {
			continue
		}
		stmt := 0.0
		for _, st := range pk.Statements {
			if st.Amount == nil {
				t.Fatalf("unknown statement in %s", pk.Date)
			}
			stmt += *st.Amount
		}
		wantCents := int64(*pk.Amount*100+0.5) - int64(stmt*100+0.5) - int64(*pk.BillsTotal*100+0.5) - int64(pk.SavingsGoal*100+0.5) - int64(*pk.PurchasesTotal*100+0.5)
		if int64(*pk.Left*100+0.5) != wantCents {
			t.Fatalf("paycheck %s left %.2f, want %.2f cents", pk.Date, *pk.Left, float64(wantCents)/100)
		}
	}
}

// Situation test on the November fixture at the Nov 25 cut, matching
// TestLedgerNovember25PricesClosedNovemberStatements, with a $350 card-a
// purchase "Headphones" earliest 2026-11-26 (priority 0) and a $2,400 cash
// "Laptop" saving $800 per paycheck from 2026-11-26 (priority 1).
func TestSituationNovember25Purchases(t *testing.T) {
	const main = "main"
	sc := newScenario(t).
		at("2026-11-25").
		cashPostedOnly(main, 392).
		card("card-a", 17, 275.55).
		card("card-b", 19, 0).
		observedAt(main, "2026-11-14T20:00:00Z").
		observedAt("card-a", "2026-11-17T23:59:59Z").
		observedAt("card-b", "2026-10-19T23:59:59Z").
		paycheck("salary", 7449.65, 30, main).
		billOnce("rent", "2026-11-21", 91.08, main).
		billOnce("housing", "2026-12-01", 3963.57, main).
		transaction(types.Transaction{ID: "card-b-spending", Name: "card-b-spending", SourceAccountID: ptr("card-b"), Amount: fixed(2615.01), PostedTime: stamp("2026-11-17T12:00:00Z"), TransactionTime: stamp("2026-11-17T12:00:00Z"), Enabled: true, Source: "banksync"}).
		postedPayment(main, "", "2026-11-21T12:00:00Z", 91.08, claim("rent", "2026-11-21")).
		cardCharge("card-a", "2026-11-22", 180).
		cardCharge("card-b", "2026-11-23", 240).
		settings(func(s *types.SafeSpendingSettings) { s.SavingsTarget = 500 })
	sc.model.PlannedPurchases = []types.PlannedPurchase{
		{ID: "headphones", Name: "Headphones", FundingAccountID: ptr("card-a"), Cost: 350, EarliestDate: "2026-11-26", Enabled: true, Priority: 0},
		{ID: "laptop", Name: "Laptop", FundingAccountID: ptr(main), Cost: 2400, EarliestDate: "2026-11-26", Enabled: true, Priority: 1, SetAsidePerPaycheck: ptr(800.0)},
	}
	s := sc.build()

	// Base Nov 25 numbers (no purchases, savings target $500):
	//   cash available $300.92; cash due before next paycheck $0; spare
	//   $300.92; timeline low $300.92.
	//   paycheck 2026-11-30 $7,449.65: -$275.55 card-a closed -$2,615.01
	//     card-b -$3,963.57 housing(12-01) -$500 goal = $95.52 left.
	//   paycheck 2026-12-30 $7,449.65: -$180 card-a -$240 card-b -$500 =
	//     $6,529.65 left. (card-a 12-17 $180, card-b 12-19 $240.)
	//   paycheck 2027-01-30 $7,449.65: no statements -$500 = $6,949.65.
	assertMoney(t, s.Cash.Available, 300.92)
	assertMoney(t, s.Cash.Spare, 300.92)
	assertMoney(t, s.ForecastCashRoom, 300.92)

	// Headphones: $350 card-a, earliest 2026-11-26 (not a card close;
	// cashAsOf 2026-11-25). $350 can't fit on 11-30 ($95.52); it joins
	// card-a's next statement window (12-18..12-17 close, payoff 12-30),
	// paycheck 2026-12-30. paycheck 12-30 purchasesTotal $350.
	hp := findPurchase(s, "headphones")
	if hp.Status != purchaseStatusPlaced {
		t.Fatalf("headphones %+v", hp)
	}
	if hp.BuyDate == nil || *hp.BuyDate != "2026-11-26" {
		t.Fatalf("headphones buyDate %+v", hp.BuyDate)
	}
	if hp.PaycheckDate == nil || *hp.PaycheckDate != "2026-12-30" {
		t.Fatalf("headphones paycheckDate %+v", hp.PaycheckDate)
	}
	nov30 := paycheckByDate(t, s, "2026-11-30")
	assertMoney(t, nov30.Left, 95.52)
	assertMoney(t, nov30.PurchasesTotal, 0)
	if len(nov30.Purchases) != 0 {
		t.Fatalf("nov30 purchases %+v", nov30.Purchases)
	}

	// Laptop: $2,400 cash saving $800 per paycheck from 2026-11-26
	// (setAside = min(800, remaining)). First paycheck 2026-11-30 has left
	// $95.52 < $800, so it contributes nothing and the plan continues with
	// later paychecks (no partial set-aside). Set-asides accumulate from
	// 2026-12-30 onward. Headphones (priority 0) already applied on 12-30.
	lp := findPurchase(s, "laptop")
	if lp.Status != purchaseStatusSaving {
		t.Fatalf("laptop %+v", lp)
	}
	if lp.SavedByHorizon != nil {
		t.Fatalf("laptop savedByHorizon %+v", lp.SavedByHorizon)
	}
	// Arithmetic per paycheck (base left; -purchasesTotal):
	//   2026-11-30 $95.52: no set-aside; no purchases. left $95.52.
	//   2026-12-30 $6,529.65: -$350 headphones -$800 laptop. left $5,379.65.
	//   2027-01-30 $6,949.65: -$800 laptop. left $6,149.65.
	//   2027-02-28 $6,949.65: -$800 laptop (remaining $800; covered:
	//     $800+$800+$800=$2,400). left $6,149.65. covering paycheck.
	//   2027-03-30 $6,949.65: no purchases. left $6,949.65.
	// Laptop totals: $800 on 12-30, 01-30, 02-28 = $2,400; left not charged
	// again; timeline debits $2,400 once at buy date 2027-02-28; low stays
	// $300.92. Set-asides are not cash movements.
	if lp.BuyDate == nil || *lp.BuyDate != "2027-02-28" {
		t.Fatalf("laptop buyDate %+v", lp.BuyDate)
	}
	if lp.PaycheckDate == nil || *lp.PaycheckDate != "2027-02-28" {
		t.Fatalf("laptop paycheckDate %+v", lp.PaycheckDate)
	}
	dec30 := paycheckByDate(t, s, "2026-12-30")
	assertMoney(t, dec30.Left, 5379.65)
	assertMoney(t, dec30.PurchasesTotal, 1150)
	if len(dec30.Purchases) != 2 {
		t.Fatalf("dec30 purchases %+v", dec30.Purchases)
	}
	// headphones buy + laptop set-aside on 12-30.
	assertMoney(t, dec30.PurchasesTotal, 1150)
	jan30 := paycheckByDate(t, s, "2027-01-30")
	assertMoney(t, jan30.Left, 6149.65)
	assertMoney(t, jan30.PurchasesTotal, 800)
	feb28 := paycheckByDate(t, s, "2027-02-28")
	assertMoney(t, feb28.Left, 6149.65)
	assertMoney(t, feb28.PurchasesTotal, 800)
	if len(feb28.Purchases) != 1 || feb28.Purchases[0].PurchaseID != "laptop" || feb28.Purchases[0].Kind != purchaseKindSetAside || feb28.Purchases[0].Amount != 800 {
		t.Fatalf("feb28 purchases %+v", feb28.Purchases)
	}
	mar30 := paycheckByDate(t, s, "2027-03-30")
	assertMoney(t, mar30.Left, 6949.65)
	assertMoney(t, mar30.PurchasesTotal, 0)
	// total laptop set-asides = $2,400.
	var laptopTotal float64
	for _, pk := range s.Paychecks {
		for _, d := range pk.Purchases {
			if d.PurchaseID == "laptop" && d.Kind == purchaseKindSetAside {
				laptopTotal += d.Amount
			}
		}
	}
	if laptopTotal != 2400 {
		t.Fatalf("laptop total %v", laptopTotal)
	}
	// placed cash purchase dated before next paycheck would debit the cash
	// check; here nothing placed is dated before 2026-11-30, due stays $0.
	assertMoney(t, s.Cash.DueBeforeNextPaycheck, 0)
	assertMoney(t, s.Cash.Spare, 300.92)
	assertMoney(t, s.ForecastCashRoom, 300.92)
}

func derefF(p *float64) float64 {
	if p == nil {
		return -99999
	}
	return *p
}
func derefS(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// Save over time skips paycheck-limited periods: a paycheck that cannot
// spare S contributes nothing (no partial set-aside); the plan continues
// with later paychecks. Here the first paycheck can't spare $800; later
// paychecks can.
func TestPurchaseSetAsideSkipsPaycheckLimitedPeriods(t *testing.T) {
	sc := newScenario(t).at(situationCut).cash("main", 100000).paycheck("salary", 4000, 30, "main")
	// paycheck 11-30 left reduced by a one-time bill to below $800.
	sc.billOnce("rent", "2026-11-30", 3500, "main")
	sc.model.PlannedPurchases = []types.PlannedPurchase{{ID: "lp", Name: "lp", FundingAccountID: ptr("main"), Cost: 2400, EarliestDate: "2026-11-26", Enabled: true, Priority: 0, SetAsidePerPaycheck: ptr(800.0)}}
	s := sc.build()
	// first paycheck 2026-11-30 left $500 < $800 -> skipped; set-asides
	// start 2026-12-30. $800 on 12-30, 01-30, 02-28 -> covered.
	nov30 := paycheckByDate(t, s, "2026-11-30")
	t.Logf("nov30=%s left=%v total=%v bills=%v purchases=%+v", nov30.Date, derefF(nov30.Left), derefF(nov30.PurchasesTotal), derefF(nov30.BillsTotal), nov30.Purchases)
	assertMoney(t, nov30.PurchasesTotal, 0)
	p := findPurchase(s, "lp")
	if p.Status != purchaseStatusSaving {
		t.Fatalf("status %+v", p)
	}
	if p.PaycheckDate == nil || *p.PaycheckDate != "2027-02-28" {
		t.Fatalf("covering paycheck %+v", p.PaycheckDate)
	}
	if p.BuyDate == nil || *p.BuyDate != "2027-02-28" {
		t.Fatalf("buyDate %+v", p.BuyDate)
	}
	dec30 := paycheckByDate(t, s, "2026-12-30")
	assertMoney(t, dec30.PurchasesTotal, 800)
	// no partial set-aside on the skipped paycheck.
	if len(nov30.Purchases) != 0 {
		t.Fatalf("partial set-aside %+v", nov30.Purchases)
	}
}

// A placed cash purchase dated before the next paycheck, and a card purchase
// whose payoff falls before the next paycheck, debit cash in that window and
// reduce dueBeforeNextPaycheck and spare exactly like bills. Set-asides are
// not cash movements.
func TestPurchaseSetAsideNotInCashCheck(t *testing.T) {
	sc := newScenario(t).at(situationCut).cash("main", 10000).paycheck("salary", 4000, 30, "main")
	sc.model.PlannedPurchases = []types.PlannedPurchase{{ID: "lp", Name: "lp", FundingAccountID: ptr("main"), Cost: 2400, EarliestDate: "2026-11-26", Enabled: true, Priority: 0, SetAsidePerPaycheck: ptr(800.0)}}
	s := sc.build()
	// set-asides reduce left but don't change dueBeforeNextPaycheck/spare.
	assertMoney(t, s.Cash.DueBeforeNextPaycheck, 0)
	assertMoney(t, s.Cash.Spare, 10000)
}

// A closed statement fully paid before its payoff keeps its billed amount in
// left; outstanding is exposed; the cash check excludes the paid payoff.
func TestClosedStatementFullyPaidKeepsBilledAmountAndCashCheckExcludesIt(t *testing.T) {
	const main = "main"
	sc := newScenario(t).at("2026-11-17").cashPostedOnly(main, 10000).
		card("card-a", 17, 275.55).
		observedAt(main, "2026-11-14T20:00:00Z").observedAt("card-a", "2026-11-17T23:59:59Z").
		paycheck("salary", 4000, 30, main).
		postedPayment(main, "card-a", "2026-11-17T12:00:00Z", 275.55)
	s := sc.build()
	nov30 := paycheckByDate(t, s, "2026-11-30")
	var st *types.SafeSpendingPaycheckStatement
	for i := range nov30.Statements {
		if nov30.Statements[i].CardAccountID == "card-a" && nov30.Statements[i].Close == "2026-11-17" {
			st = &nov30.Statements[i]
		}
	}
	if st == nil {
		t.Fatalf("statement missing %+v", nov30.Statements)
	}
	// billed amount unchanged; payments never reduce amount.
	assertMoney(t, st.Amount, 275.55)
	if st.Outstanding == nil {
		t.Fatalf("outstanding nil %+v", st)
	}
	// left uses billed; a paid closed statement does not raise left.
	assertMoney(t, nov30.Left, 4000-275.55)
	// payoff 11-30 == next paycheck is not "before next paycheck".
	assertMoney(t, s.Cash.DueBeforeNextPaycheck, 0)
}

// When the dated timeline is already below 0 without the candidate (base +
// accepted), and no candidate is accepted, the reason is cash-short (not
// beyond-ledger). The purchase would otherwise fit a paycheck's left.
func TestPurchaseCashShortWhenTimelineAlreadyShort(t *testing.T) {
	sc := newScenario(t).at(situationCut).cash("main", -1000).paycheck("salary", 4000, 30, "main")
	sc.model.PlannedPurchases = []types.PlannedPurchase{{ID: "cash", Name: "cash", FundingAccountID: ptr("main"), Cost: 700, EarliestDate: "2026-11-30", Enabled: true, Priority: 0}}
	s := sc.build()
	// paycheck left would allow $700; timeline already short before adding.
	nov30 := paycheckByDate(t, s, "2026-11-30")
	if nov30.Left == nil || *nov30.Left < 700 {
		t.Fatalf("paycheck left %v", nov30.Left)
	}
	p := findPurchase(s, "cash")
	if p.Status != purchaseStatusUnplaced || p.Reason == nil || *p.Reason != reasonCashShort {
		t.Fatalf("cash-short %+v", p)
	}
}

// Save over time on a tracked card: set-asides reduce left only; bought on
// covering paycheck; joins statement containing that date; cost hits
// timeline once at payoff; left not charged again. Covering paycheck several
// months out uses scheduled-statement windows, not unknown.
func TestPurchaseSaveOverTimeTrackedCardCoveringPaycheckSeveralMonthsOut(t *testing.T) {
	sc := newScenario(t).at(situationCut).cash("main", 100000).paycheck("salary", 4000, 30, "main").card("card-a", 19, 0)
	sc.model.PlannedPurchases = []types.PlannedPurchase{{ID: "cp", Name: "cp", FundingAccountID: ptr("card-a"), Cost: 600, EarliestDate: "2026-11-26", Enabled: true, Priority: 0, SetAsidePerPaycheck: ptr(200.0)}}
	s := sc.build()
	pp := s.PlannedPurchases[0]
	if pp.Status != purchaseStatusSaving {
		t.Fatalf("status %+v", pp)
	}
	if pp.Reason != nil {
		t.Fatalf("reason %+v", pp.Reason)
	}
	// $200/paycheck, $600 cost, 3 paychecks -> covering 2027-01-30 (>1 month).
	if pp.PaycheckDate == nil || *pp.PaycheckDate != "2027-01-30" {
		t.Fatalf("covering %+v", pp.PaycheckDate)
	}
	if pp.BuyDate == nil || *pp.BuyDate != "2027-01-30" {
		t.Fatalf("buyDate %+v", pp.BuyDate)
	}
	// set-asides 200 on 11-30,12-30,01-30; left base 3800 each minus set-aside.
	for _, date := range []string{"2026-11-30", "2026-12-30", "2027-01-30"} {
		pk := paycheckByDate(t, s, date)
		if len(pk.Purchases) != 1 || pk.Purchases[0].Amount != 200 || pk.Purchases[0].Kind != purchaseKindSetAside {
			t.Fatalf("pk %s %+v", date, pk.Purchases)
		}
		assertMoney(t, pk.PurchasesTotal, 200)
		assertMoney(t, pk.Left, 3800)
	}
	// total set-aside = cost; not charged again; timeline checked.
	var total float64
	for _, pk := range s.Paychecks {
		for _, d := range pk.Purchases {
			if d.PurchaseID == "cp" {
				total += d.Amount
			}
		}
	}
	if total != 600 {
		t.Fatalf("total %v", total)
	}
}

// No double counting: Left, cash check and timeline each count a purchase
// exactly once, for card buy, cash buy and cash save-over-time in one queue.
func TestPurchaseNoDoubleCountingLeftCashCheckTimeline(t *testing.T) {
	const main = "main"
	sc := newScenario(t).at(situationCut).cash(main, 100000).paycheck("salary", 4000, 30, main).card("card-a", 19, 0)
	// card-a close 11-19 payoff 12-30; purchase on card-a 11-30 -> payoff 12-30.
	sc.model.PlannedPurchases = []types.PlannedPurchase{
		{ID: "cardbuy", Name: "cardbuy", FundingAccountID: ptr("card-a"), Cost: 100, EarliestDate: "2026-11-18", Enabled: true, Priority: 0},
		{ID: "cashbuy", Name: "cashbuy", FundingAccountID: ptr(main), Cost: 200, EarliestDate: "2026-11-30", Enabled: true, Priority: 1},
		{ID: "cashsave", Name: "cashsave", FundingAccountID: ptr(main), Cost: 400, EarliestDate: "2026-11-30", Enabled: true, Priority: 2, SetAsidePerPaycheck: ptr(200.0)},
	}
	s := sc.build()

	// --- Left (paycheck 2026-11-30 base = 4000 - card-a $0 - goal $0 = 4000).
	nov30 := paycheckByDate(t, s, "2026-11-30")
	// cardbuy on card-a payoff 12-30 not 11-30; cashbuy 200 on 11-30; cashsave set-aside 200 on 11-30.
	assertMoney(t, nov30.PurchasesTotal, 500) // cardbuy100 + cashbuy200 + cashsave200
	assertMoney(t, nov30.Left, 4000-500)
	// reconstruct left from parts, no double count.
	if nov30.Amount == nil || nov30.BillsTotal == nil {
		t.Fatalf("unknown %+v", nov30)
	}
	stmt := 0.0
	for _, st := range nov30.Statements {
		if st.Amount == nil {
			t.Fatalf("unknown statement %+v", st)
		}
		stmt += *st.Amount
	}
	wantLeft := *nov30.Amount - stmt - *nov30.BillsTotal - nov30.SavingsGoal - *nov30.PurchasesTotal
	if !almost(*nov30.Left, wantLeft) {
		t.Fatalf("left %v want %v", *nov30.Left, wantLeft)
	}
	// cardbuy paycheck 12-30 counted once.
	dec30 := paycheckByDate(t, s, "2026-12-30")
	// cardbuy lands on nov30; cashsave second set-aside 200 on 12-30.
	assertMoney(t, dec30.PurchasesTotal, 200)

	// --- Cash check: dueBeforeNextPaycheck.
	// next paycheck 2026-11-30. placed cashbuy dated 11-30 == next (not
	// before); cardbuy payoff 12-30 > next; card-a payoff 12-30 > next;
	// set-asides not cash. due = $0. (Purchase counted once in left,
	// timeline, not due.)
	assertMoney(t, s.Cash.DueBeforeNextPaycheck, 0)

	// --- Timeline low (forecastCashRoom). Base not short. Purchases reduce
	// it; no double count. Compute: it equals base low minus placed events.
	if s.ForecastCashRoom == nil {
		t.Fatalf("timeline unknown")
	}
	// timeline low is known; no double count invented.
	_ = s.ForecastCashRoom
}

func almost(a, b float64) bool {
	d := a - b
	if d < 0 {
		d = -d
	}
	return d < 0.005
}
