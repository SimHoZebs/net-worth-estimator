package safespending

import (
	"sort"

	"github.com/simhozebs/net-worth-estimator/backend/internal/cardstatements"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Planned purchases are draws on the paycheck ledger. The queue is enabled
// purchases with a visible funding account, in priority order with model
// order breaking ties, placed greedily. A purchase that cannot be placed
// blocks the rest of the queue. The ledger is computed with all accepted
// draws applied. See docs/purchase-queue.md.

const (
	purchaseStatusPlaced   = "placed"
	purchaseStatusSaving   = "saving"
	purchaseStatusUnplaced = "unplaced"
	purchaseStatusExcluded = "excluded"

	purchaseKindBuy      = "buy"
	purchaseKindSetAside = "set-aside"

	reasonBlocked               = "blocked"
	reasonFundingAccountOutside = "funding-account-outside-safe-spending"
	reasonUnknown               = "unknown"
	reasonBeyondLedger          = "beyond-ledger"
	reasonSetAsideTooLarge      = "set-aside-too-large"
	reasonCashShort             = "cash-short"
	purchaseMoneyEpsilon        = 0.005
	purchaseLeftEpsilon         = 0.005
)

// timelineEvent is one extra dated cash debit added to the dated timeline.
type timelineEvent struct {
	date   string
	amount float64
	// purchaseID names the planned purchase behind the debit.
	purchaseID string
}

// purchaseDraw is one amount applied to a paycheck's left.
type purchaseDraw struct {
	purchaseID   string
	paycheckDate string
	amount       float64
	kind         string
}

type fundingKind int

const (
	fundingOutside fundingKind = iota
	fundingCard
	fundingCash
)

// applyPurchases places every queued purchase on the built paycheck ledger,
// applies accepted draws, recomputes left, and returns the extra dated cash
// events for the timeline. It never writes anything.
func applyPurchases(st *cutState, statements []statementSlice, base cashFlow, horizon string) []timelineEvent {
	s := st.s
	s.PlannedPurchases = []types.PlannedPurchaseSummary{}
	if s.Paychecks == nil {
		s.Paychecks = []types.SafeSpendingPaycheck{}
	}
	queue := orderedPurchases(st.model)
	shapes := snapshotPaychecks(s.Paychecks)
	dates := make([]string, 0, len(shapes))
	for _, sh := range shapes {
		dates = append(dates, sh.date)
	}
	tracked := cardstatements.TrackedCards(cardstatements.Cards(st.model, st.settings))

	acceptedEvents := []timelineEvent{}
	drawsByPaycheck := map[string][]types.PlannedPurchaseDraw{}
	blocked := false

	// currentLeft returns a paycheck's left with accepted + local draws.
	currentLeft := func(date string, local []purchaseDraw) (float64, bool) {
		idx := indexOfPaycheck(dates, date)
		if idx < 0 {
			return 0, false
		}
		sh := shapes[idx]
		if !sh.leftKnown {
			return 0, false
		}
		left := sh.left
		for _, d := range drawsByPaycheck[date] {
			left -= d.Amount
		}
		for _, d := range local {
			if d.paycheckDate == date {
				left -= d.amount
			}
		}
		return left, true
	}
	// timelineOK replays base + accepted + candidate; known reports no
	// unknown amounts anywhere in the timeline.
	timelineOK := func(candidate *timelineEvent) (bool, bool) {
		events := append([]timelineEvent{}, acceptedEvents...)
		if candidate != nil {
			events = append(events, *candidate)
		}
		return evalTimeline(s.Cash.Available, base, events, horizon)
	}
	// baseTimelineShort reports the dated timeline already below 0 without
	// any candidate, given accepted draws. Unknown does not count.
	baseTimelineShort := func() bool {
		ok, known := evalTimeline(s.Cash.Available, base, acceptedEvents, horizon)
		return known && !ok
	}

	for _, p := range queue {
		summary := types.PlannedPurchaseSummary{PurchaseID: p.ID}
		if !p.Enabled {
			summary.Status = purchaseStatusExcluded
			s.PlannedPurchases = append(s.PlannedPurchases, summary)
			continue
		}
		if blocked {
			summary.Status = purchaseStatusUnplaced
			summary.Reason = strptr(reasonBlocked)
			s.PlannedPurchases = append(s.PlannedPurchases, summary)
			continue
		}
		funding := classifyFunding(st, tracked, p)
		if funding == fundingOutside {
			summary.Status = purchaseStatusUnplaced
			summary.Reason = strptr(reasonFundingAccountOutside)
			s.PlannedPurchases = append(s.PlannedPurchases, summary)
			continue
		}

		earliest := p.EarliestDate
		if earliest == "" || earliest < s.CashAsOf {
			earliest = s.CashAsOf
		}
		accountID := ""
		if p.FundingAccountID != nil {
			accountID = *p.FundingAccountID
		}

		var committedDraws []purchaseDraw
		var committedEvent *timelineEvent
		placed := false

		if len(s.Paychecks) == 0 || earliest > horizon {
			summary.Status = purchaseStatusUnplaced
			summary.Reason = strptr(reasonBeyondLedger)
			blocked = true
			s.PlannedPurchases = append(s.PlannedPurchases, summary)
			continue
		}

		if p.SetAsidePerPaycheck != nil && *p.SetAsidePerPaycheck > 0 {
			// Save over time.
			S := *p.SetAsidePerPaycheck
			startIdx := -1
			for i, date := range dates {
				if date >= earliest {
					startIdx = i
					break
				}
			}
			remaining := p.Cost
			accumulated := 0.0
			local := []purchaseDraw{}
			outcome := types.PlannedPurchaseSummary{PurchaseID: p.ID}
			// Defensive symmetry with buy-from-one-paycheck: a tracked card
			// with no closing day makes nothing provable.
			sawUnknown := st.unknownClosingDay
			for i := startIdx; i >= 0 && i < len(dates); i++ {
				pkDate := dates[i]
				setAside := S
				if setAside > remaining {
					setAside = remaining
				}
				left, known := currentLeft(pkDate, local)
				if !known {
					outcome.Status = purchaseStatusUnplaced
					outcome.Reason = strptr(reasonUnknown)
					sawUnknown = true
					break
				}
				if left-setAside < -purchaseLeftEpsilon {
					// A paycheck that cannot spare the full set-aside
					// contributes nothing; no partial set-aside; the plan
					// continues with later paychecks.
					continue
				}
				local = append(local, purchaseDraw{purchaseID: p.ID, paycheckDate: pkDate, amount: setAside, kind: purchaseKindSetAside})
				accumulated += setAside
				remaining -= setAside
				if remaining <= purchaseMoneyEpsilon {
					event, eventKnown := purchaseTimelineEvent(funding, st, statements, accountID, pkDate, p.Cost, dates, p.ID)
					if !eventKnown {
						outcome.Status = purchaseStatusUnplaced
						outcome.Reason = strptr(reasonUnknown)
					} else if okT, knownT := timelineOK(event); !knownT {
						outcome.Status = purchaseStatusUnplaced
						outcome.Reason = strptr(reasonUnknown)
					} else if !okT {
						outcome.Status = purchaseStatusUnplaced
						outcome.Reason = strptr(reasonBeyondLedger)
					} else {
						outcome.Status = purchaseStatusSaving
						outcome.BuyDate = strptr(pkDate)
						outcome.PaycheckDate = strptr(pkDate)
						placed = true
						committedDraws = append([]purchaseDraw{}, local...)
						if event != nil {
							ev := *event
							committedEvent = &ev
						}
					}
					break
				}
			}
			if !placed {
				if sawUnknown {
					outcome.Status = purchaseStatusUnplaced
					outcome.Reason = strptr(reasonUnknown)
				} else if outcome.Status != purchaseStatusUnplaced {
					// coverage not reached within the ledger.
					outcome.Status = purchaseStatusUnplaced
					outcome.Reason = strptr(reasonBeyondLedger)
				}
				if !sawUnknown && outcome.Reason != nil && *outcome.Reason == reasonBeyondLedger {
					if accumulated <= purchaseMoneyEpsilon {
						// No paycheck from the start through the horizon
						// can spare S.
						outcome.Reason = strptr(reasonSetAsideTooLarge)
					} else {
						outcome.SavedByHorizon = money(accumulated)
					}
				}
				summary = outcome
				if summary.Status == "" {
					summary.Status = purchaseStatusUnplaced
				}
				if summary.Reason == nil {
					summary.Reason = strptr(reasonBeyondLedger)
				}
				blocked = true
			} else {
				summary = outcome
			}
		} else {
			// Buy from one paycheck.
			outcome := types.PlannedPurchaseSummary{PurchaseID: p.ID}
			candidates := candidateDates(st, statements, funding, accountID, earliest, horizon, dates)
			// A tracked card with no closing day cannot prove statement
			// windows or funding: nothing is placed on invented funding.
			sawUnknown := st.unknownClosingDay
			sawCashShort := false
			for _, d := range candidates {
				if d > horizon {
					continue
				}
				pkDate, eventDate, ok := purchaseTarget(funding, st, statements, accountID, d, dates)
				if !ok {
					continue
				}
				left, known := currentLeft(pkDate, nil)
				if !known {
					sawUnknown = true
					continue
				}
				if left-p.Cost < -purchaseLeftEpsilon {
					continue
				}
				event := &timelineEvent{date: eventDate, amount: p.Cost, purchaseID: p.ID}
				if okT, knownT := timelineOK(event); !knownT {
					sawUnknown = true
					continue
				} else if !okT {
					if knownT && baseTimelineShort() {
						sawCashShort = true
					}
					continue
				}
				placed = true
				outcome.Status = purchaseStatusPlaced
				outcome.BuyDate = strptr(d)
				outcome.PaycheckDate = strptr(pkDate)
				committedDraws = []purchaseDraw{{purchaseID: p.ID, paycheckDate: pkDate, amount: p.Cost, kind: purchaseKindBuy}}
				committedEvent = event
				break
			}
			if !placed {
				outcome.Status = purchaseStatusUnplaced
				if sawUnknown {
					outcome.Reason = strptr(reasonUnknown)
				} else if sawCashShort {
					outcome.Reason = strptr(reasonCashShort)
				} else {
					outcome.Reason = strptr(reasonBeyondLedger)
				}
				blocked = true
			}
			summary = outcome
		}

		s.PlannedPurchases = append(s.PlannedPurchases, summary)
		if placed {
			for _, d := range committedDraws {
				applyDraw(s, drawsByPaycheck, d)
			}
			if committedEvent != nil {
				acceptedEvents = append(acceptedEvents, *committedEvent)
			}
		}
	}

	// Recompute left with all accepted draws applied, in place.
	for i := range s.Paychecks {
		recomputeLeft(&s.Paychecks[i], st.unknownClosingDay)
	}
	return acceptedEvents
}

func applyDraw(s *types.SafeSpendingSummary, drawsByPaycheck map[string][]types.PlannedPurchaseDraw, d purchaseDraw) {
	// Draw amounts are served cent-rounded; purchasesTotal sums the rounded
	// draws so the displayed identity holds.
	amount := *money(d.amount)
	drawsByPaycheck[d.paycheckDate] = append(drawsByPaycheck[d.paycheckDate], types.PlannedPurchaseDraw{PurchaseID: d.purchaseID, Amount: amount, Kind: d.kind})
	for i := range s.Paychecks {
		if s.Paychecks[i].Date == d.paycheckDate {
			s.Paychecks[i].Purchases = append(s.Paychecks[i].Purchases, types.PlannedPurchaseDraw{PurchaseID: d.purchaseID, Amount: amount, Kind: d.kind})
		}
	}
}

type paycheckShape struct {
	date        string
	periodEnd   string
	amount      float64
	amountKnown bool
	left        float64
	leftKnown   bool
}

func snapshotPaychecks(paychecks []types.SafeSpendingPaycheck) []paycheckShape {
	out := make([]paycheckShape, 0, len(paychecks))
	for _, p := range paychecks {
		shape := paycheckShape{date: p.Date, periodEnd: p.PeriodEnd}
		if p.Amount != nil {
			shape.amount = *p.Amount
			shape.amountKnown = true
		}
		if p.Left != nil {
			shape.left = *p.Left
			shape.leftKnown = true
		}
		out = append(out, shape)
	}
	return out
}

func indexOfPaycheck(dates []string, date string) int {
	for i, d := range dates {
		if d == date {
			return i
		}
	}
	return -1
}

func strptr(v string) *string { return &v }

// orderedPurchases returns all purchases in queue order: lower priority
// first, model order breaking ties. Disabled purchases are kept (excluded)
// but do not participate in placement.
func orderedPurchases(model *types.FinancialModel) []types.PlannedPurchase {
	if model == nil {
		return nil
	}
	queue := append([]types.PlannedPurchase{}, model.PlannedPurchases...)
	sort.SliceStable(queue, func(i, j int) bool { return queue[i].Priority < queue[j].Priority })
	return queue
}

// classifyFunding maps a purchase's funding account to a safe-spending kind.
func classifyFunding(st *cutState, tracked map[string]bool, p types.PlannedPurchase) fundingKind {
	if p.FundingAccountID == nil {
		return fundingOutside
	}
	id := *p.FundingAccountID
	if id == "" {
		return fundingOutside
	}
	var account *types.Account
	for i := range st.model.Accounts {
		if st.model.Accounts[i].ID == id {
			account = &st.model.Accounts[i]
			break
		}
	}
	if account == nil || !account.Enabled {
		return fundingOutside
	}
	if tracked[id] && account.Kind == types.AccountKindCreditCard {
		return fundingCard
	}
	if account.Kind == types.AccountKindCash && st.selected[id] {
		return fundingCash
	}
	return fundingOutside
}

// candidateDates returns ordered candidate buy days for one purchase.
func candidateDates(st *cutState, statements []statementSlice, funding fundingKind, accountID string, earliest string, horizon string, dates []string) []string {
	cands := []string{earliest}
	if earliest > horizon {
		return cands
	}
	if funding == fundingCard {
		for _, w := range cardWindows(st, statements, accountID) {
			if w.start > earliest && w.start <= horizon {
				cands = append(cands, w.start)
			}
		}
	} else {
		for _, d := range dates {
			if d > earliest && d <= horizon {
				cands = append(cands, d)
			}
		}
	}
	return cands
}

type cardWindow struct {
	start string
	close string
}

// cardWindows lists statement windows for one card from the priced slices.
func cardWindows(st *cutState, statements []statementSlice, accountID string) []cardWindow {
	ws := []cardWindow{}
	for _, s := range statements {
		if s.cardID != accountID {
			continue
		}
		ws = append(ws, cardWindow{start: s.start, close: s.close})
	}
	sort.Slice(ws, func(i, j int) bool { return ws[i].close < ws[j].close })
	return ws
}

// purchaseTarget resolves the paycheck charged and the timeline event date
// for a candidate buy day. ok=false when no matching published paycheck /
// statement exists.
func purchaseTarget(funding fundingKind, st *cutState, statements []statementSlice, accountID string, d string, dates []string) (pkDate string, eventDate string, ok bool) {
	if funding == fundingCard {
		win, found := cardWindowAt(st, statements, accountID, d)
		if !found {
			return "", "", false
		}
		slice := findSlice(statements, accountID, win.close)
		if slice == nil || slice.amount == nil {
			return "", "", false
		}
		owner := latestPaycheckOnOrBefore(dates, slice.payoff)
		if owner == "" {
			return "", "", false
		}
		return owner, slice.payoff, true
	}
	// cash
	idx := -1
	for i, date := range dates {
		if date <= d {
			idx = i
		} else {
			break
		}
	}
	if idx < 0 {
		return "", "", false
	}
	// candidate d must fall inside period [date, periodEnd]
	// period end is derived; use next paycheck.
	periodEnd := ""
	if idx+1 < len(dates) {
		periodEnd = previousIsoDay(dates[idx+1])
	}
	if periodEnd != "" && d > periodEnd {
		return "", "", false
	}
	return dates[idx], d, true
}

func cardWindowAt(st *cutState, statements []statementSlice, accountID string, d string) (cardWindow, bool) {
	for _, w := range cardWindows(st, statements, accountID) {
		if w.start <= d && d <= w.close {
			return w, true
		}
	}
	return cardWindow{}, false
}

func findSlice(statements []statementSlice, cardID, close string) *statementSlice {
	for i := range statements {
		if statements[i].cardID == cardID && statements[i].close == close {
			return &statements[i]
		}
	}
	return nil
}

// purchaseTimelineEvent builds the extra dated cash debit for a save-over-time
// covered purchase. Cash debits on buy date; card joins that date's statement
// payoff. known=false when the target statement is unpriced.
func purchaseTimelineEvent(funding fundingKind, st *cutState, statements []statementSlice, accountID string, buyDate string, cost float64, dates []string, purchaseID string) (*timelineEvent, bool) {
	if funding == fundingCash {
		return &timelineEvent{date: buyDate, amount: cost, purchaseID: purchaseID}, true
	}
	win, found := cardWindowAt(st, statements, accountID, buyDate)
	if !found {
		return nil, false
	}
	slice := findSlice(statements, accountID, win.close)
	if slice == nil || slice.amount == nil {
		return nil, false
	}
	owner := latestPaycheckOnOrBefore(dates, slice.payoff)
	if owner == "" {
		return nil, false
	}
	return &timelineEvent{date: slice.payoff, amount: cost, purchaseID: purchaseID}, true
}

// evalTimeline replays the base flow plus extra events; ok reports minimum
// projected cash >= 0, known reports no unknown amounts.
func evalTimeline(opening *float64, base cashFlow, extra []timelineEvent, through string) (ok bool, known bool) {
	if opening == nil {
		return false, false
	}
	days := map[string]cashDay{}
	for date, day := range base {
		if day == nil {
			continue
		}
		days[date] = *day
	}
	for _, event := range extra {
		d := days[event.date]
		d.outgoing += event.amount
		days[event.date] = d
	}
	keys := make([]string, 0, len(days))
	for date := range days {
		if date <= through {
			keys = append(keys, date)
		}
	}
	sort.Strings(keys)
	cash := *opening
	minimum := *opening
	known = true
	for _, date := range keys {
		day := days[date]
		if day.incomeUnknown || day.debtUnknown {
			known = false
			continue
		}
		cash += day.income - day.outgoing
		if cash < minimum {
			minimum = cash
		}
	}
	return minimum >= -purchaseMoneyEpsilon, known
}
