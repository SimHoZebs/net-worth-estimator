package safespending

import (
	"math"
	"slices"

	"github.com/simhozebs/net-worth-estimator/backend/internal/cardstatements"
	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// buildPaycheckLedger assigns every priced statement and direct bill to the
// paycheck period that funds it and derives each paycheck's left. A statement
// is paid by the latest paycheck on or before its payoff date; a direct bill
// belongs to the period containing its date. Left is the paycheck minus its
// statements, bills and savings goal, signed, and null when any input is
// unknown. Statements whose payoff predates the ledger stay out of the
// paychecks but still feed the cash check. The caller passes the served
// paychecks only: from the anchor (the latest received paycheck, or the
// first upcoming one) through the horizon; every received paycheck is
// marked received.
func buildPaycheckLedger(st *cutState, forecasts []paydayForecast, statements []statementSlice, horizon string) {
	s := st.s
	s.Paychecks = []types.SafeSpendingPaycheck{}
	if len(forecasts) == 0 {
		return
	}
	ledger := forecasts
	shares := monthlySavingsShares(st, ledger)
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
			SavingsGoal:    shares[forecast.date],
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
}

// monthlySavingsShares splits the profile's monthly savings goal across the
// paychecks dated in each calendar month. Every paycheck dated in a month
// gets an equal share of that month's goal, computed in cents; remainder
// cents go to the earliest paychecks in the month so the month's shares sum
// to the goal exactly. The count is over the full calendar month from a
// fresh schedule expansion — the ledger window (the anchor at the latest
// received paycheck, horizon end) and the published-paycheck filter truncate the month, so
// counting from the published list would overstate each visible share. A
// paycheck is a distinct date: several selected income schedules paying on
// one date merge into one paycheck, as in the forecast grouping. A goal of
// zero leaves every share zero.
func monthlySavingsShares(st *cutState, forecasts []paydayForecast) map[string]float64 {
	shares := make(map[string]float64, len(forecasts))
	goalCents := int64(math.Round(st.monthlySavingsGoal() * 100))
	if goalCents <= 0 || len(forecasts) == 0 {
		return shares
	}
	months := paycheckDatesByMonth(st, forecasts)
	for _, forecast := range forecasts {
		dates := months[forecast.date[:7]]
		n := int64(len(dates))
		if n == 0 {
			continue
		}
		rank := int64(slices.Index(dates, forecast.date))
		if rank < 0 {
			continue
		}
		cents := goalCents / n
		if rank < goalCents%n {
			cents++
		}
		shares[forecast.date] = *money(float64(cents) / 100)
	}
	return shares
}

// paycheckDatesByMonth lists the distinct selected-income paycheck dates in
// each calendar month touched by forecasts, expanding the schedules over
// the full months those forecasts span. Dates outside the ledger window
// still count, so a truncated month keeps its true share denominator and
// its remainder cents land on its true earliest paychecks.
func paycheckDatesByMonth(st *cutState, forecasts []paydayForecast) map[string][]string {
	byMonth := forecastDatesByMonth(forecasts)
	if len(forecasts) == 0 {
		return byMonth
	}
	first, last := forecasts[0].date, forecasts[len(forecasts)-1].date
	for _, forecast := range forecasts {
		if forecast.date < first {
			first = forecast.date
		}
		if forecast.date > last {
			last = forecast.date
		}
	}
	windowStart := first[:7] + "-01"
	windowEnd := domain.FormatIsoDate(domain.MustParseIsoDate(last[:7]+"-01").AddDate(0, 1, -1))
	occurrences, err := domain.ResolveOccurrences(incomeRules(st), nil, windowStart, windowEnd, true)
	if err != nil {
		return byMonth
	}
	expanded := make(map[string][]string, len(byMonth))
	for date := range occurrences.ByDate {
		month := date[:7]
		expanded[month] = append(expanded[month], date)
	}
	for month := range expanded {
		slices.Sort(expanded[month])
	}
	// A month the expansion cannot see (for example a rule the expansion
	// rejects) keeps its forecast dates rather than losing its goal.
	for month, dates := range byMonth {
		if len(expanded[month]) == 0 {
			expanded[month] = dates
		}
	}
	return expanded
}

func forecastDatesByMonth(forecasts []paydayForecast) map[string][]string {
	byMonth := map[string][]string{}
	for _, forecast := range forecasts {
		month := forecast.date[:7]
		if !slices.Contains(byMonth[month], forecast.date) {
			byMonth[month] = append(byMonth[month], forecast.date)
		}
	}
	for month := range byMonth {
		slices.Sort(byMonth[month])
	}
	return byMonth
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
// cash check and timeline through the priced slices.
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
		// payoff so a paycheck never double-subtracts the same payoff
		// from left, merged by kind so left matches what the cash check
		// and timeline debit across the shared payoff: a closed latest
		// close is cumulative, so it alone is the amount; an open or
		// scheduled latest close carries only its own period's charges,
		// so the duplicate closes' amounts aggregate. Outstanding always
		// aggregates, because payments settle the duplicate closes
		// oldest first and the cash surfaces sum every slice. When the
		// duplicate set contains an open slice, the merged statement
		// keeps that slice's kind, start, and close for display, so the
		// paycheck stays visible as an open cycle on the card, in the
		// served shown paychecks, and in the spending review's open
		// statement window.
		duplicate := -1
		for i, existing := range s.Paychecks[owner].Statements {
			if existing.CardAccountID == slice.cardID && existing.PayoffDate == slice.payoff {
				duplicate = i
				break
			}
		}
		if duplicate >= 0 {
			existing := &s.Paychecks[owner].Statements[duplicate]
			if slice.close == existing.Close {
				continue
			}
			outstanding := sumMoneyPtr(existing.Outstanding, slice.outstanding)
			if slice.close > existing.Close {
				amount := existing.Amount
				if slice.kind == "closed" {
					amount = slice.amount
				} else {
					amount = sumMoneyPtr(existing.Amount, slice.amount)
				}
				kind, start, close := slice.kind, slice.start, slice.close
				if existing.Kind == "open" {
					kind, start, close = existing.Kind, existing.Start, existing.Close
				}
				*existing = types.SafeSpendingPaycheckStatement{
					CardAccountID: slice.cardID,
					Start:         start,
					Close:         close,
					PayoffDate:    slice.payoff,
					Amount:        amount,
					Kind:          kind,
					Outstanding:   outstanding,
				}
			} else {
				if existing.Kind != "closed" {
					existing.Amount = sumMoneyPtr(existing.Amount, slice.amount)
				}
				existing.Outstanding = outstanding
				if slice.kind == "open" {
					existing.Kind, existing.Start, existing.Close = slice.kind, slice.start, slice.close
				}
			}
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

// sumMoneyPtr adds two known amounts in cents; either unknown leaves the
// merged amount unknown.
func sumMoneyPtr(a, b *float64) *float64 {
	if a == nil || b == nil {
		return nil
	}
	return money(*a + *b)
}

// assignBills totals the direct bills dated inside each paycheck period. A
// period without bills totals zero; a period with any unpriced bill stays
// unknown, nulling the total and both splits. A bill with status paid or
// pending counts as paid, because its money has already left cash or is
// held; any other known bill counts as scheduled.
func assignBills(st *cutState) {
	s := st.s
	if len(s.Paychecks) == 0 {
		return
	}
	// Bills dated before the anchor period stay display-only.
	ledgerStart := s.Paychecks[0].Date
	paid := make([]float64, len(s.Paychecks))
	scheduled := make([]float64, len(s.Paychecks))
	unknown := make([]bool, len(s.Paychecks))
	for _, bill := range s.Bills {
		// Bills dated before the anchor period stay display-only:
		// only in-period occurrences fund a period.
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
