package domain

import (
	"math"
	"reflect"

	"github.com/simhozebs/net-worth-estimator/backend/internal/money"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Transaction fulfillment evaluation.

// EvaluateTransactionFulfillmentTimeline evaluates fulfillment over the selected transactions.
func EvaluateTransactionFulfillmentTimeline(timeline *types.EvaluationTimeline, config types.TransactionFulfillmentConfig) *TransactionFulfillmentPathResult {
	if timeline == nil {
		return &TransactionFulfillmentPathResult{}
	}
	var selectedIDs map[string]bool
	if config.TransactionIDs != nil {
		selectedIDs = map[string]bool{}
		for _, id := range config.TransactionIDs {
			selectedIDs[id] = true
		}
	}
	evaluatedEvents := evaluateTransactionEventsTimeline(timeline)
	result := &TransactionFulfillmentPathResult{}
	var requestedAmount, realizedAmount, destinationLimitedAmount, unfulfilledAmount float64
	// Wire amounts accumulate in integer cents from per-event rounded parts,
	// so Requested = Realized + Unfulfilled + DestinationLimited holds to
	// the cent on the wire. Exact sums still drive the completion rate.
	var requestedCents, realizedCents, destinationLimitedCents, unfulfilledCents int64
	centsOK := true
	var firstUnderfulfilledDate *IsoDate

	for _, evaluated := range evaluatedEvents {
		event := evaluated.event
		if selectedIDs != nil && !selectedIDs[event.Origin.TransactionID] {
			continue
		}
		requestedAmount += event.RequestedAmount
		realizedAmount += event.RealizedAmount
		destinationLimitedAmount += evaluated.destinationLimited
		unfulfilledAmount += evaluated.unfulfilled
		eventRequestedCents, requestedEventOK := money.Cents(event.RequestedAmount)
		eventRealizedCents, realizedEventOK := money.Cents(event.RealizedAmount)
		if !requestedEventOK || !realizedEventOK {
			centsOK = false
		} else {
			requestedCents += eventRequestedCents
			realizedCents += eventRealizedCents
			eventUnfulfilledCents := eventRequestedCents - eventRealizedCents
			if eventUnfulfilledCents < 0 {
				eventUnfulfilledCents = 0
			}
			if evaluated.unfulfilled > 0 {
				unfulfilledCents += eventUnfulfilledCents
			}
			if evaluated.destinationLimited > 0 {
				destinationLimitedCents += eventUnfulfilledCents
			}
		}
		if firstUnderfulfilledDate == nil && evaluated.unfulfilled > 0 {
			date := event.Date
			firstUnderfulfilledDate = &date
		}
	}

	// The completion rate derives from the same rounded parts as the
	// displayed amounts when cents are available, so the rate always
	// matches the served requested/unfulfilled pair.
	completionRate := 1.0
	if centsOK && requestedCents > 0 {
		completionRate = math.Max(0, 1-float64(unfulfilledCents)/float64(requestedCents))
	} else if requestedAmount > 0 {
		completionRate = math.Max(0, 1-unfulfilledAmount/requestedAmount)
	}
	if centsOK {
		result.RequestedAmount = MoneyFromCents(requestedCents)
		result.RealizedAmount = MoneyFromCents(realizedCents)
		result.DestinationLimitedAmount = MoneyFromCents(destinationLimitedCents)
		result.UnfulfilledAmount = MoneyFromCents(unfulfilledCents)
	} else {
		result.RequestedAmount = roundCurrency(requestedAmount)
		result.RealizedAmount = roundCurrency(realizedAmount)
		result.DestinationLimitedAmount = roundCurrency(destinationLimitedAmount)
		result.UnfulfilledAmount = roundCurrency(unfulfilledAmount)
	}
	result.CompletionRate = completionRate
	result.FirstUnderfulfilledDate = firstUnderfulfilledDate
	return result
}

func diagnoseFulfillmentConfigTimeline(timeline *types.EvaluationTimeline, config types.TransactionFulfillmentConfig) []types.EvaluationDiagnostic {
	if config.TransactionIDs == nil {
		return nil
	}
	if timeline == nil {
		return nil
	}
	transactionIDs := TransactionIDs(&timeline.EffectiveModel)
	diagnostics := []types.EvaluationDiagnostic{}
	for _, transactionID := range config.TransactionIDs {
		if !transactionIDs[transactionID] {
			diagnostics = append(diagnostics, types.EvaluationDiagnostic{
				Code:                  "transaction-fulfillment.transaction.missing",
				Severity:              "warning",
				Message:               "A selected transaction no longer exists.",
				RelatedTransactionIDs: []string{transactionID},
			})
		}
	}
	return diagnostics
}

var transactionFulfillmentDefinition = &Evaluator{
	Type: types.EvaluationTypeTransactionFulfillment,
	Name: "Transaction fulfillment",

	// Reader: answers from the timeline's transaction events only.

	ParseConfig: typedConfigParser(ParseFulfillmentConfig),

	ConfigType:        reflect.TypeFor[types.TransactionFulfillmentConfig](),
	DeterministicType: reflect.TypeFor[TransactionFulfillmentPathResult](),

	HasReferences:     true,
	References:        fulfillmentReferences,
	RewriteReferences: rewriteFulfillmentReferences,

	EvaluatePath: func(ctx *ReaderContext, config any) (PathResult, error) {
		typed := config.(types.TransactionFulfillmentConfig)
		// Scalar fulfillment evidence only. Full per-event evidence travels
		// once on the public transactionEvents timeline.
		return EvaluateTransactionFulfillmentTimeline(ctx.GetTimeline(), typed), nil
	},
	DiagnoseConfig: func(ctx *ReaderContext, config any) []types.EvaluationDiagnostic {
		return diagnoseFulfillmentConfigTimeline(ctx.GetTimeline(), config.(types.TransactionFulfillmentConfig))
	},

	// No accumulator hooks: this kind never accumulates stochastically,
	// so its envelope probabilistic payload stays null and its status is
	// the deterministic verdict.
	Status: func(deterministic PathResult, probabilistic types.JsonValue) types.EvaluationResultStatus {
		result, ok := deterministic.(*TransactionFulfillmentPathResult)
		if ok && result.FirstUnderfulfilledDate == nil {
			return types.StatusSatisfied
		}
		return types.StatusNotSatisfied
	},
}
