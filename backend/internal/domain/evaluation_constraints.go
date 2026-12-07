package domain

import (
	"math"
	"sort"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Transaction constraint reconstruction.

const transactionEpsilon = 1e-9

type accountTransactionConstraint struct {
	Type       string
	AccountID  string   // source-unavailable | source-floor
	AccountIDs []string // destination-ceiling
}

func (c accountTransactionConstraint) toTypes() types.JsonValue {
	switch c.Type {
	case "source-unavailable", "source-floor":
		return map[string]any{"type": c.Type, "accountId": c.AccountID}
	case "destination-ceiling":
		return map[string]any{"type": c.Type, "accountIds": c.AccountIDs}
	default:
		return map[string]any{"type": "action-limit"}
	}
}

type transactionConstraintInput struct {
	SourceAccountID *string
	Destinations    []string
	RequestedAmount float64
	RealizedAmount  float64
	BalancesBefore  map[string]float64
	AccountsByID    map[string]types.Account
	LimitRemaining  *float64
}

func isBinding(limit, realized float64) bool {
	return !math.IsInf(limit, 0) && math.Abs(limit-realized) < transactionEpsilon
}

// ClassifyTransactionConstraints derives binding constraints for an underfulfilled transaction.
func ClassifyTransactionConstraints(input transactionConstraintInput) []accountTransactionConstraint {
	// Same rounded-parts rule as reportableUnfulfilled: no constraints for
	// an event whose rounded-parts shortfall is below one cent, so the
	// constraint display can never disagree with the emitted gap amount.
	// Outside money.Cents' domain the exact residual decides.
	if cents, ok := roundedPartsShortfallCents(input.RequestedAmount, input.RealizedAmount); ok {
		if cents < 1 {
			return nil
		}
	} else if input.RequestedAmount-input.RealizedAmount <= transactionEpsilon {
		return nil
	}
	if input.SourceAccountID != nil && !accountExists(input.AccountsByID, *input.SourceAccountID) {
		return []accountTransactionConstraint{{Type: "source-unavailable", AccountID: *input.SourceAccountID}}
	}
	constraints := []accountTransactionConstraint{}
	if input.SourceAccountID != nil {
		withdrawable := GetWithdrawableAmount(input.BalancesBefore, input.AccountsByID, *input.SourceAccountID)
		if isBinding(withdrawable, input.RealizedAmount) {
			constraints = append(constraints, accountTransactionConstraint{Type: "source-floor", AccountID: *input.SourceAccountID})
		}
	}
	if input.Destinations != nil {
		headroom := GetTotalDestinationHeadroom(input.BalancesBefore, input.AccountsByID, input.Destinations)
		if isBinding(headroom, input.RealizedAmount) {
			constraints = append(constraints, accountTransactionConstraint{Type: "destination-ceiling", AccountIDs: input.Destinations})
		}
	}
	if input.LimitRemaining != nil && isBinding(*input.LimitRemaining, input.RealizedAmount) {
		constraints = append(constraints, accountTransactionConstraint{Type: "action-limit"})
	}
	return constraints
}

// ReconstructBalancesBeforeEventsTimeline rebuilds pre-event balances by sequence.
func ReconstructBalancesBeforeEventsTimeline(timeline *types.EvaluationTimeline) map[int]map[string]float64 {
	if timeline == nil {
		return map[int]map[string]float64{}
	}
	projectedRowsByDate := map[string]*types.ProjectionRow{}
	for index := range timeline.Rows {
		row := &timeline.Rows[index]
		if !row.IsHistorical {
			projectedRowsByDate[row.Date] = row
		}
	}
	eventsByDate := map[string][]*types.TransactionEvent{}
	for index := range timeline.TransactionEvents {
		event := &timeline.TransactionEvents[index]
		eventsByDate[event.Date] = append(eventsByDate[event.Date], event)
	}
	balancesBeforeBySequence := map[int]map[string]float64{}
	dates := make([]string, 0, len(eventsByDate))
	for date := range eventsByDate {
		dates = append(dates, date)
	}
	sort.Strings(dates)
	for _, date := range dates {
		row, ok := projectedRowsByDate[date]
		if !ok {
			continue
		}
		balances := map[string]float64{}
		for _, snapshot := range row.AccountSnapshots {
			balances[snapshot.AccountID] = snapshot.Balance
		}
		events := make([]*types.TransactionEvent, len(eventsByDate[date]))
		copy(events, eventsByDate[date])
		sort.SliceStable(events, func(i, j int) bool { return events[i].Sequence > events[j].Sequence })
		for _, event := range events {
			before := make(map[string]float64, len(balances))
			for id, balance := range balances {
				before[id] = balance
			}
			for _, delta := range event.AccountDeltas {
				before[delta.AccountID] -= delta.Delta
			}
			balancesBeforeBySequence[event.Sequence] = before
			balances = before
		}
	}
	return balancesBeforeBySequence
}
