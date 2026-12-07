package domain

import (
	"math"

	"github.com/simhozebs/net-worth-estimator/backend/internal/money"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// TransferMatchWindowDays is the product-decided maximum calendar-day gap
// between opposite legs of one transfer (VIS-03).
const TransferMatchWindowDays = 7

// TransferLegFacts is the normalized matching key for one bank leg. Settled is
// supplied by the caller because model pending/void state is separate from the
// preserved bank facts used by incremental analysis.
type TransferLegFacts struct {
	AccountID string
	Currency  string
	Cents     int64
	Day       int64
	Outflow   bool
	Settled   bool
}

// TransferLegKey normalizes the amount and timestamp shared by every transfer
// matching path. It deliberately does not apply pending/void eligibility so a
// cached or deleted fact can still name the legs it used to pair with.
func TransferLegKey(facts types.TransactionFacts) (TransferLegFacts, bool) {
	amount, err := ParseNumericAmount(facts.Amount)
	if err != nil || amount.Value == 0 || math.Abs(amount.Value) > 1e10 {
		return TransferLegFacts{}, false
	}
	stamp := facts.OccurredAt
	if stamp <= 0 {
		stamp = facts.PostedTime
	}
	if stamp <= 0 {
		return TransferLegFacts{}, false
	}
	// The 1e10 bound above keeps the amount inside money.Cents' domain; an
	// ok=false here skips the leg rather than matching on a zeroed key.
	cents, ok := money.Cents(math.Abs(amount.Value))
	if !ok || cents == 0 {
		return TransferLegFacts{}, false
	}
	return TransferLegFacts{
		Currency: facts.Currency,
		Cents:    cents,
		Day:      stamp / 86400,
		Outflow:  amount.Value < 0,
	}, true
}

// TransferMatchProblem identifies the first failed shared leg rule. The store
// maps these values to its existing owner-facing validation errors.
type TransferMatchProblem int

const (
	TransferMatchOK TransferMatchProblem = iota
	TransferMatchAccount
	TransferMatchUnsettled
	TransferMatchCurrency
	TransferMatchCents
	TransferMatchDirection
	TransferMatchWindow
)

// CheckTransferLegPair is the single facts-level predicate for opposite legs:
// settled USD rows, different accounts, exact absolute cents, opposite
// directions, and a posting gap no larger than TransferMatchWindowDays.
func CheckTransferLegPair(first, second TransferLegFacts) TransferMatchProblem {
	switch {
	case first.AccountID == "" || second.AccountID == "" || first.AccountID == second.AccountID:
		return TransferMatchAccount
	case !first.Settled || !second.Settled:
		return TransferMatchUnsettled
	case first.Currency != "USD" || second.Currency != "USD":
		return TransferMatchCurrency
	case first.Cents != second.Cents:
		return TransferMatchCents
	case first.Outflow == second.Outflow:
		return TransferMatchDirection
	}
	gap := first.Day - second.Day
	if gap < -TransferMatchWindowDays || gap > TransferMatchWindowDays {
		return TransferMatchWindow
	}
	return TransferMatchOK
}

func TransferLegsMatch(first, second TransferLegFacts) bool {
	return CheckTransferLegPair(first, second) == TransferMatchOK
}

// ExternalTransferLinkDirections identifies the external outflow and external
// inflow orientation of a confirmed link. Same-route and internal pairs stay
// split because netting them would not remove a duplicate external count.
func ExternalTransferLinkDirections(first, second *types.Transaction) (outflow, inflow *types.Transaction, ok bool) {
	switch {
	case IsExternalOutflow(first) && IsExternalInflow(second):
		return first, second, true
	case IsExternalInflow(first) && IsExternalOutflow(second):
		return second, first, true
	default:
		return nil, nil, false
	}
}

// NettableTransferLink is the shared confirmed-link predicate used by row
// netting, flow-graph netting, and link validation. Amounts are the realized
// sums for the two supplied legs; equality is at the cent (penny-level
// comparison rule): both legs must convert to the same positive integer
// cents. A leg money.Cents cannot represent is not nettable (skip).
func NettableTransferLink(first, second *types.Transaction, firstAmount, secondAmount float64) (outflow, inflow *types.Transaction, amount float64, ok bool) {
	outflow, inflow, ok = ExternalTransferLinkDirections(first, second)
	if !ok {
		return nil, nil, 0, false
	}
	outAmount, inAmount := firstAmount, secondAmount
	if outflow == second {
		outAmount, inAmount = secondAmount, firstAmount
	}
	outCents, outOK := money.Cents(outAmount)
	inCents, inOK := money.Cents(inAmount)
	if !outOK || !inOK || outCents <= 0 || outCents != inCents {
		return nil, nil, 0, false
	}
	return outflow, inflow, MoneyFromCents(outCents), true
}

// TransferNettingPair is one confirmed link eligible for count-once netting:
// an external outflow leg plus an external inflow leg. Amount agreement is
// checked by each consumer against its own realized sums (row date-buckets
// versus window edge records), so the plan carries only identity and route.
type TransferNettingPair struct {
	OutflowID string
	InflowID  string
	// Source is the outflow leg's funding account. Destination is the inflow
	// leg's first destination, or "" when the inflow names none.
	Source      string
	Destination string
}

// PlanTransferNetting derives one netting plan per link set from the shared
// orientation predicate behind NettableTransferLink. Row totals and flow
// aggregation consume the same plan, so a confirmed pair is eligible in both
// places or neither.
func PlanTransferNetting(transactionsByID map[string]*types.Transaction, links []TransferLinkPair) []TransferNettingPair {
	plan := make([]TransferNettingPair, 0, len(links))
	for _, link := range links {
		first, ok := transactionsByID[link.A]
		if !ok {
			continue
		}
		second, ok := transactionsByID[link.B]
		if !ok {
			continue
		}
		outflow, inflow, ok := ExternalTransferLinkDirections(first, second)
		if !ok {
			continue
		}
		outID, inID := link.A, link.B
		if outflow == second {
			outID, inID = link.B, link.A
		}
		source, _ := TransactionSourceAccount(outflow)
		destination := ""
		if len(inflow.Destinations) > 0 {
			destination = inflow.Destinations[0]
		}
		plan = append(plan, TransferNettingPair{
			OutflowID: outID, InflowID: inID,
			Source: source, Destination: destination,
		})
	}
	return plan
}
