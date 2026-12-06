package safespending

import (
	"fmt"
	"slices"
	"sort"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/evidence"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

type amounts struct {
	balances map[string]float64
	observed map[string]types.Checkpoint
	latest   map[string]float64
	dates    map[string]string
	years    map[string]map[string]float64
	terms    map[string]types.PaymentTerms
	refs     *domain.AmountReferenceContext
	// claimedAmounts holds per-schedule claimed actuals in integer cents
	// ordered by occurrence date, precomputed once from the model for
	// schedule-occurrence resolution.
	claimedAmounts map[string][]domain.ClaimedAmount
}

func newAmounts(model *types.FinancialModel, balances map[string]float64, observed map[string]types.Checkpoint) *amounts {
	return &amounts{
		balances:       balances,
		observed:       observed,
		latest:         map[string]float64{},
		dates:          map[string]string{},
		years:          map[string]map[string]float64{},
		terms:          domain.PaymentTermsByAccount(model),
		refs:           &domain.AmountReferenceContext{AccountIDs: map[string]bool{}, TransactionIDs: map[string]bool{}},
		claimedAmounts: domain.ClaimedAmountsBySchedule(model.Transactions),
	}
}

// referenceContext reuses the context allocated in newAmounts but refreshes
// both ID sets from the live evidence maps. Observed balances are dropped when
// an unresolved movement invalidates them and recorded facts accumulate during
// history application, so a context frozen at construction would validate against stale IDs.
func (a *amounts) referenceContext() *domain.AmountReferenceContext {
	clear(a.refs.AccountIDs)
	clear(a.refs.TransactionIDs)
	for id := range a.balances {
		a.refs.AccountIDs[id] = true
	}
	for id := range a.latest {
		a.refs.TransactionIDs[id] = true
	}
	return a.refs
}

func (a *amounts) resolve(o domain.DatedTransactionOccurrence, date string) (float64, error) {
	return a.resolveWith(o, date, a.claimedAmounts)
}

func (a *amounts) resolveWith(o domain.DatedTransactionOccurrence, date string, claimed map[string][]domain.ClaimedAmount) (float64, error) {
	// Validate against evidence identities rather than all configured accounts.
	// Several canonical providers otherwise default missing model values to zero.
	if _, err := domain.ValidateAmountDescriptor(o.Transaction.Amount, a.referenceContext()); err != nil {
		return 0, err
	}
	return domain.ComputeRequestedAmount(o, date, a.latest, a.dates, a.years, a.balances, a.terms, nil, claimed)
}

// Recorded facts cannot borrow a later balance observation to recalculate an
// earlier amount. Static inputs and prior known recorded amounts are evidence;
// account-dependent providers remain available only for conditional bills.
func (a *amounts) resolveFact(tx types.Transaction) (float64, error) {
	factDay := evidence.TransactionDay(tx)
	for _, input := range tx.Amount.Inputs {
		if input.Source == "literal" {
			continue
		}
		id, _ := input.Arguments["id"].(string)
		switch input.Provider {
		case domain.ClaimedAverageProvider:
			// claimed-average carries no external evidence dependency; a
			// recorded row resolves through the shared path (a recorded
			// transaction has no owning rule, so it resolves to fallback).
		case "model-value":
			if _, known := a.latest[id]; !known {
				return 0, fmt.Errorf("recorded amount dependency is unknown")
			}
		default:
			return 0, fmt.Errorf("recorded amount requires contemporaneous provider evidence")
		}
	}
	return a.resolve(domain.DatedTransactionOccurrence{Transaction: &tx}, factDay)
}

// A newer unknown fact supersedes earlier amount evidence even when a balance
// observation already incorporates its movement. A checkpoint proves a balance,
// not that transaction's amount or its claimed schedule's latest amount.
func (a *amounts) invalidateRecorded(tx types.Transaction) {
	ids := []string{tx.ID}
	if tx.Claim != nil {
		ids = append(ids, tx.Claim.ScheduleID)
	}
	for _, id := range ids {
		delete(a.latest, id)
		delete(a.dates, id)
		delete(a.years, id)
	}
}

func (a *amounts) recordID(id, date string, value float64) {
	a.latest[id] = value
	a.dates[id] = date
	if a.years[id] == nil {
		a.years[id] = map[string]float64{}
	}
	a.years[id][date[:4]] += value
}

func (a *amounts) record(tx types.Transaction, value float64) {
	date := evidence.TransactionDay(tx)
	a.recordID(tx.ID, date, value)
	if tx.Claim != nil {
		a.recordID(tx.Claim.ScheduleID, date, value)
	}
}

// receivedPeriodEnd bounds the first ledger period: the day before the second
// ledger paycheck, or the horizon when the ledger holds one paycheck.
func receivedPeriodEnd(second, horizon string) string {
	if second != "" {
		return previousIsoDay(second)
	}
	return horizon
}

// Expand selected schedules first so claims enrich the same occurrence identity
// even when a payment posts outside the period or for a different amount.
// historyStart is the earliest published paycheck period; occurrences inside
// browsable history stay in scope for per-paycheck totals but never widen the
// cash filters anchored at s.PeriodStart.
func buildObligations(st *cutState, model *types.FinancialModel, settings *types.SafeSpendingSettings, end string, historyStart string) {
	s := st.s
	selected := st.selected
	ctx := st.ctx
	claims := st.claims
	periodEnd := st.periodEnd
	// A posted settlement that happens inside the first ledger period bars
	// its exact occurrence even when that occurrence came due in an earlier
	// period. Keeping the row prevents a payment the cash check already
	// knows about from resurfacing as an unpaid bill. An unlinked occurrence
	// from before the earliest published period stays outside the forecast:
	// a missing link says nothing about whether the bill was paid.
	barred := map[types.TransactionClaim]bool{}
	for claim, tx := range claims.byClaim {
		if tx.Pending {
			continue
		}
		day := evidence.PostingDay(*tx)
		if day >= s.PeriodStart && day <= periodEnd && claim.OccurrenceDate < s.PeriodStart {
			barred[claim] = true
		}
	}
	schedules := effectiveBills(model.Schedules, selected, settings.BillScheduleIDs)
	linked := map[string]bool{}
	for _, rule := range schedules {
		linked[rule.ID] = true
	}
	// Occurrences inside browsable history join the list so historical
	// paychecks total their own period's bills; they never move cash
	// anchored at s.PeriodStart.
	occurrenceStart := min(s.PeriodStart, historyStart)
	for claim := range barred {
		occurrenceStart = min(occurrenceStart, claim.OccurrenceDate)
	}
	// Linked evidence counts: an exact posted or pending claim keeps its
	// occurrence in the ledger even when it came due earlier.
	for claim := range claims.byClaim {
		if linked[claim.ScheduleID] && claim.OccurrenceDate < occurrenceStart {
			occurrenceStart = claim.OccurrenceDate
		}
	}
	// Expansion inputs are internally derived closing dates and validated
	// claim dates, so an error is unreachable; fail closed with no bills
	// rather than panicking.
	resolved, err := domain.ResolveOccurrences(schedules, nil, occurrenceStart, end, true)
	if err != nil {
		return
	}
	// The unlinked-occurrence filter keeps anything at or after the earliest
	// published period; only linked or barred rows survive before it.
	unlinkedFloor := min(s.PeriodStart, historyStart)
	for date, occurrences := range resolved.ByDate {
		for _, o := range occurrences {
			claim := types.TransactionClaim{ScheduleID: o.Rule.ID, OccurrenceDate: date}
			if date < unlinkedFloor && !barred[claim] && st.claims.byClaim[claim] == nil {
				continue
			}
			row, hold, cause := billEvidence(o, date, claims.byClaim[claim], selected, ctx)
			if cause != "" {
				reason(&s.Reasons, cause)
			}
			if row.Status == "pending" {
				st.uncovered[row.ID] = hold
			}
			s.Bills = append(s.Bills, *row)
		}
	}
	sortBills(s.Bills)
}

func sortBills(bills []types.SafeSpendingBill) {
	sort.Slice(bills, func(i, j int) bool {
		a, b := bills[i], bills[j]
		if a.Date != b.Date {
			return a.Date < b.Date
		}
		return a.ID < b.ID
	})
}

// billEvidence prices one scheduled occurrence. The returned hold is the
// pending bill's uncovered remainder reserved against cash; it stays an
// internal ledger debit and never enters the wire bill. It is non-nil only
// for a priced pending claim: a pending bill without a priced hold debits
// unknown.
func billEvidence(o domain.DatedTransactionOccurrence, date string, claim *types.Transaction, selected map[string]bool, ctx *amounts) (*types.SafeSpendingBill, *float64, string) {
	rule := o.Rule
	internal := 0
	for _, id := range rule.Destinations {
		if selected[id] {
			internal++
		}
	}
	row := &types.SafeSpendingBill{ID: "schedule:" + rule.ID + ":" + date, ScheduleID: &rule.ID, Date: date, Name: rule.Name, AccountID: *rule.SourceAccountID, Status: "unpaid"}
	// A pending transaction may claim an occurrence without sharing its route.
	// Only a hold on the same cash movement can stand in for the bill in the
	// forecast. The cash baseline independently checks whether it covers that hold.
	if claim != nil && (!claim.Pending || pendingBillRouteMatches(rule, claim)) {
		row.TransactionID = &claim.ID
		if !claim.Pending {
			row.Status = "paid"
			actual := evidence.PostingDay(*claim)
			row.ActualDate = &actual
			if amount, ok := ctx.latest[claim.ID]; ok {
				row.Amount = money(amount)
			}
			return row, nil, ""
		}
		row.Status = "pending"
		expected, err := ctx.resolve(o, date)
		if err == nil && expected >= 0 {
			row.Amount = money(expected)
			// The pending movement is already in starting cash (replayed
			// after the checkpoint or covered by the snapshot), so reserve
			// only the remaining portion; reserve the full bill when the
			// movement is outside starting cash. One movement, one debit.
			if _, observed := ctx.observed[*rule.SourceAccountID]; observed {
				if held, known := ctx.latest[claim.ID]; known && held >= 0 {
					return row, money(max(0, expected-held)), ""
				}
			} else {
				return row, row.Amount, ""
			}
		}
		return row, nil, ""
	}
	if internal > 0 {
		row.Status = "unknown"
		return row, nil, ReasonObligationRoutingUnknown
	}
	amount, err := ctx.resolve(o, date)
	if err != nil {
		row.Status = "unknown"
		return row, nil, ReasonObligationAmountUnavailable
	}
	if amount < 0 {
		row.Status = "unknown"
		return row, nil, ReasonNegativeObligationAmount
	}
	row.Amount = money(amount)
	// Without an exact happening claim the occurrence stays expected, priced and
	// deducted once. A balance observation on its date is not settlement
	// evidence in either direction, so it never turns the bill unknown.
	return row, nil, ""
}

func (st *cutState) billCashDebit(bill types.SafeSpendingBill) (*float64, bool) {
	switch bill.Status {
	case "paid":
		return nil, false
	case "pending":
		return st.uncovered[bill.ID], true
	default:
		return bill.Amount, true
	}
}

func pendingBillRouteMatches(rule *types.Schedule, hold *types.Transaction) bool {
	return hold.SourceAccountID != nil &&
		*hold.SourceAccountID == *rule.SourceAccountID &&
		len(hold.Destinations) <= 1 &&
		slices.Equal(rule.Destinations, hold.Destinations)
}

func (a *amounts) holdAmount(tx types.Transaction) *float64 {
	// A hold has no applied settlement amount. The end-of-cut provider
	// context could contain a fact posted after the authorization.
	for _, input := range tx.Amount.Inputs {
		if input.Source != "literal" {
			return nil
		}
	}
	amount, err := a.resolveFact(tx)
	if err != nil || amount < 0 {
		return nil
	}
	return money(amount)
}
