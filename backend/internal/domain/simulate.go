package domain

import (
	"math"
	"sort"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Pure deterministic kernel. Go is the owner.

func maxFloat(a, b float64) float64 {
	if a > b || math.IsNaN(b) {
		return a
	}
	return b
}

func inf() float64 { return math.Inf(1) }

// Simulate runs the pure kernel over a prepared request.
func Simulate(request types.SimulationRequest) (types.SimulationRun, error) {
	return simulateScheduled(request, nil, nil)
}

// simulateScheduled executes established payments and accepted purchases.
// Only the purchase evaluation supplies purchases and candidate dates.
func simulateScheduled(request types.SimulationRequest, purchases []scheduledPurchase, candidateDates []string) (types.SimulationRun, error) {
	if err := requireResimulationAllowed("simulateScheduled"); err != nil {
		return types.SimulationRun{}, err
	}
	transitions := CreateTransitionRuntime(
		request.Model,
		request.InitialState,
		request.StartDate,
		request.MonteCarloSample,
	)
	transactionAttempts := []types.TransactionEvent{}
	snapshots := []types.SimulationSnapshot{}
	transactionSequence := 0

	resolved, err := ResolveOccurrences(request.Model.Schedules, request.Model.Transactions, request.StartDate, request.EndDate, request.IncludeStartDateEvents)
	if err != nil {
		return types.SimulationRun{}, err
	}
	eventDates := resolved.ByDate
	for _, date := range candidateDates {
		if _, exists := eventDates[date]; !exists {
			eventDates[date] = nil
		}
	}
	if err := appendScheduledPurchases(eventDates, purchases); err != nil {
		return types.SimulationRun{}, err
	}

	dates := make([]string, 0, len(eventDates))
	for date := range eventDates {
		dates = append(dates, date)
	}
	sort.Slice(dates, func(i, j int) bool { return CompareIsoDates(dates[i], dates[j]) < 0 })

	// The history cut skips occurrences already applied; purchases are exempt.
	cut := request.HistoryCutInstant
	for _, date := range dates {
		occurrences := eventDates[date]
		sorted := make([]DatedTransactionOccurrence, len(occurrences))
		copy(sorted, occurrences)
		sortOccurrences(sorted)
		allSuppressed := len(sorted) > 0
		for _, occurrence := range sorted {
			if cut > 0 && occurrence.Purchase == nil {
				instant, err := EffectiveOccurrenceInstant(occurrence, date)
				if err != nil {
					return types.SimulationRun{}, err
				}
				if instant <= cut {
					continue
				}
			}
			allSuppressed = false
			before := SnapshotBalances(transitions.State.Balances)
			transition, prepared, err := transitions.ExecuteTransactionWithPrepared(occurrence, date, false)
			if err != nil {
				return types.SimulationRun{}, err
			}
			event := types.TransactionEvent{
				Date:            date,
				Sequence:        transactionSequence,
				Origin:          types.TransactionOrigin{Type: "transaction", TransactionID: transition.TransactionID},
				RequestedAmount: transition.Result.RequestedAmount,
				RealizedAmount:  transition.Result.RealizedAmount,
			}
			event.BalancesBefore = before
			if !math.IsInf(prepared.AnnualCapRemaining, 0) {
				remaining := prepared.AnnualCapRemaining
				event.AnnualCapRemaining = &remaining
			}
			for _, delta := range transition.AccountDeltas {
				event.AccountDeltas = append(event.AccountDeltas, struct {
					AccountID string  `json:"accountId"`
					Delta     float64 `json:"delta"`
				}{AccountID: delta.AccountID, Delta: delta.Delta})
			}
			transactionAttempts = append(transactionAttempts, event)
			transactionSequence++
		}
		// History already owns this date; a second snapshot would duplicate
		// the boundary row without applying a movement.
		if allSuppressed {
			continue
		}
		balances := SnapshotBalances(transitions.State.Balances)
		snapshots = append(snapshots, types.SimulationSnapshot{Date: date, Balances: balances})
	}

	run := types.SimulationRun{}
	run.Request.Model = request.Model
	run.Request.StartDate = request.StartDate
	run.Request.EndDate = request.EndDate
	run.Request.IncludeStartDateEvents = request.IncludeStartDateEvents
	run.InitialState = CloneSimulationState(request.InitialState)
	run.FinalState = CloneSimulationState(transitions.State)
	run.Snapshots = snapshots
	run.TransactionAttempts = transactionAttempts
	run.MonteCarloSample = request.MonteCarloSample
	return run, nil
}
