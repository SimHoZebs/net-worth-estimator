package safespending

import (
	"github.com/simhozebs/net-worth-estimator/backend/internal/cardstatements"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// buildPaycheckLedger assigns every priced statement and direct bill to the
// paycheck period that funds it and derives each paycheck's left. A statement
// is paid by the latest paycheck on or before its payoff date; a direct bill
// belongs to the period containing its date. Left is the paycheck minus its
// statements, bills and savings goal, signed, and null when any input is
// unknown. Statements whose payoff predates the ledger stay out of the
// paychecks but still feed the cash check. Every paycheck in the expansion
// is published: upcoming paychecks plus up to 12 months of received history
// for browsing; every received paycheck is marked received.
func buildPaycheckLedger(st *cutState, forecasts []paydayForecast, statements []statementSlice, horizon string) {
	s := st.s
	s.Paychecks = []types.SafeSpendingPaycheck{}
	if len(forecasts) == 0 {
		return
	}
	// The caller passes every scheduled paycheck in expansion order: up to
	// 12 months of received history, the latest received paycheck on or
	// before the cash cut, and upcoming paychecks through the horizon.
	ledger := forecasts
	for i, forecast := range ledger {
		periodEnd := horizon
		if i+1 < len(ledger) {
			periodEnd = previousIsoDay(ledger[i+1].date)
		}
		paycheck := types.SafeSpendingPaycheck{
			Date:           forecast.date,
			PeriodEnd:      periodEnd,
			Received:       forecast.date <= s.CashAsOf,
			Statements:     []types.SafeSpendingPaycheckStatement{},
			Bills:          []types.SafeSpendingBill{},
			SavingsGoal:    *money(st.settings.SavingsTarget),
			Purchases:      []types.PlannedPurchaseDraw{},
			PurchasesTotal: money(0),
		}
		if forecast.income == nil {
			reason(&s.Reasons, ReasonIncomeUnavailable)
		} else {
			paycheck.Amount = money(*forecast.income)
		}
		s.Paychecks = append(s.Paychecks, paycheck)
	}
	assignStatements(st, statements)
	assignBills(st)
	deriveLeft(st)
	published := publishedPayoffs(forecasts, statements, s.CashAsOf)
	kept := make([]types.SafeSpendingPaycheck, 0, len(s.Paychecks))
	for _, paycheck := range s.Paychecks {
		if published[paycheck.Date] {
			kept = append(kept, paycheck)
		}
	}
	// PeriodStart and the cash check stay anchored to the latest received
	// paycheck; published history only widens what can be browsed.
	s.Paychecks = kept
}

// latestPaycheckOnOrBefore maps a payoff date to the latest ledger paycheck
// on or before it, or "" when the payoff predates the ledger. Ledger dates
// arrive in ascending order.
func latestPaycheckOnOrBefore(dates []string, payoff string) string {
	owner := ""
	for _, date := range dates {
		if date <= payoff {
			owner = date
		} else {
			break
		}
	}
	return owner
}

// assignStatements maps each priced statement to the latest ledger paycheck
// on or before its payoff date. A statement whose payoff predates the ledger
// has no funding paycheck: it stays out of the paychecks but still feeds the
// cash check and timeline through the priced slices. Historical paychecks
// are ledger entries too, so a payoff inside a settled period maps to that
// period.
func assignStatements(st *cutState, statements []statementSlice) {
	s := st.s
	if len(s.Paychecks) == 0 {
		return
	}
	dates := make([]string, 0, len(s.Paychecks))
	byDate := make(map[string]int, len(s.Paychecks))
	for i := range s.Paychecks {
		dates = append(dates, s.Paychecks[i].Date)
		byDate[s.Paychecks[i].Date] = i
	}
	for _, slice := range statements {
		owner, ok := byDate[latestPaycheckOnOrBefore(dates, slice.payoff)]
		if !ok {
			continue
		}
		// Two closes can map to the same payoff-day occurrence in short
		// months (e.g. closing the 28th with payoff the 30th: Feb 28 and
		// Mar 28 both pay off Mar 30). Count one statement per card per
		// payoff so a published historical paycheck never double-subtracts
		// the same payoff from left.
		duplicate := false
		for _, existing := range s.Paychecks[owner].Statements {
			if existing.CardAccountID == slice.cardID && existing.PayoffDate == slice.payoff {
				duplicate = true
				break
			}
		}
		if duplicate {
			continue
		}
		s.Paychecks[owner].Statements = append(s.Paychecks[owner].Statements, types.SafeSpendingPaycheckStatement{
			CardAccountID: slice.cardID,
			Start:         slice.start,
			Close:         slice.close,
			PayoffDate:    slice.payoff,
			Amount:        slice.amount,
			Kind:          slice.kind,
			Outstanding:   slice.outstanding,
		})
	}
}

// assignBills totals the direct bills dated inside each paycheck period. A
// period without bills totals zero; a period with any unpriced bill stays
// unknown, nulling the total and both splits. A bill with status paid or
// pending counts as paid, because its money has already left cash or is
// held; any other known bill counts as scheduled. The scope reaches back
// across every published historical period.
func assignBills(st *cutState) {
	s := st.s
	if len(s.Paychecks) == 0 {
		return
	}
	// Bills dated before the earliest published period stay display-only.
	ledgerStart := s.Paychecks[0].Date
	paid := make([]float64, len(s.Paychecks))
	scheduled := make([]float64, len(s.Paychecks))
	unknown := make([]bool, len(s.Paychecks))
	for _, bill := range s.Bills {
		// Bills dated before the earliest published period stay
		// display-only: only in-period occurrences fund a period.
		if bill.Date < ledgerStart {
			continue
		}
		owner := 0
		for i := range s.Paychecks {
			if s.Paychecks[i].Date <= bill.Date {
				owner = i
			} else {
				break
			}
		}
		// Bills are sorted by date, so appending keeps each period's bills
		// in date order. The rows are the ones driving BillsPaid and
		// BillsScheduled below.
		s.Paychecks[owner].Bills = append(s.Paychecks[owner].Bills, bill)
		if bill.Amount == nil || *bill.Amount < 0 {
			unknown[owner] = true
			continue
		}
		if bill.Status == "paid" || bill.Status == "pending" {
			paid[owner] += *bill.Amount
		} else {
			scheduled[owner] += *bill.Amount
		}
	}
	for i := range s.Paychecks {
		if unknown[i] {
			s.Paychecks[i].BillsTotal = nil
			s.Paychecks[i].BillsPaid = nil
			s.Paychecks[i].BillsScheduled = nil
			continue
		}
		s.Paychecks[i].BillsPaid = money(paid[i])
		s.Paychecks[i].BillsScheduled = money(scheduled[i])
		// Total from the rounded parts so paid + scheduled = total to the cent.
		s.Paychecks[i].BillsTotal = money(*s.Paychecks[i].BillsPaid + *s.Paychecks[i].BillsScheduled)
	}
}

// deriveLeft prices each paycheck's left: the paycheck minus its statements,
// bills and savings goal. Any unknown input leaves the dependent left null
// with its reason already recorded, never an invented zero.
func deriveLeft(st *cutState) {
	s := st.s
	for i := range s.Paychecks {
		recomputeLeft(&s.Paychecks[i], st.unknownClosingDay)
	}
}

// recomputeLeft prices one paycheck's left from scratch, subtracting
// planned-purchase draws. Unknown inputs leave left null, never zero. A
// tracked card with no closing day makes no paycheck provably funded, so
// left stays null too.
func recomputeLeft(paycheck *types.SafeSpendingPaycheck, unknownClosingDay bool) {
	if unknownClosingDay {
		paycheck.Left = nil
		return
	}
	if paycheck.Amount == nil || paycheck.BillsTotal == nil {
		paycheck.Left = nil
		return
	}
	total := *paycheck.Amount - *paycheck.BillsTotal - paycheck.SavingsGoal
	for _, statement := range paycheck.Statements {
		if statement.Amount == nil || *statement.Amount < 0 {
			paycheck.Left = nil
			return
		}
		total -= *statement.Amount
	}
	paycheck.PurchasesTotal = money(sumPurchaseDraws(paycheck.Purchases))
	total -= *paycheck.PurchasesTotal
	paycheck.Left = money(total)
}

func sumPurchaseDraws(draws []types.PlannedPurchaseDraw) float64 {
	total := 0.0
	for _, draw := range draws {
		total += draw.Amount
	}
	return total
}

// compactCardRepayments removes the scheduled repayments owned by one tracked
// card from the served bill rows. A card-section payoff already represents
// that movement, so it is neither a direct cash bill nor a bill detail row.
// Card repayments net the statements during pricing, then leave the served
// rows before the ledger, cash check and timeline read direct bills.
func compactCardRepayments(st *cutState) {
	tracked := cardstatements.TrackedCards(cardstatements.Cards(st.model, st.settings))
	cardRepayment := make(map[string]bool, len(st.model.Schedules))
	for i := range st.model.Schedules {
		rule := &st.model.Schedules[i]
		if len(rule.Destinations) == 1 && tracked[rule.Destinations[0]] {
			cardRepayment[rule.ID] = true
		}
	}
	kept := make([]types.SafeSpendingBill, 0, len(st.s.Bills))
	for _, bill := range st.s.Bills {
		if bill.ScheduleID != nil && cardRepayment[*bill.ScheduleID] {
			continue
		}
		kept = append(kept, bill)
	}
	st.s.Bills = kept
}
