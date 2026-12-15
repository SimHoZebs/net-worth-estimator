package domain

import (
	"reflect"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Net worth threshold evaluation.

// newReachedDateEvaluator builds the Reader plugin: a reader definition
// for evaluations whose outcome is "the first date a measure crossed a
// target". This is the entire plugin contract for this family — type, name,
// config validation, path evaluation, and the deterministic satisfied
// predicate. Reached-date kinds never accumulate stochastically (only
// financial independence does), so they declare no accumulator hooks and
// no probabilistic type; their envelopes carry a null probabilistic
// payload and their status is the deterministic verdict.
func newReachedDateEvaluator(
	evalType, name string,
	parse func(config any) (any, error),
	evaluate func(ctx *ReaderContext, config any) (PathResult, error),
	satisfied func(deterministic PathResult) bool,
) Evaluator {
	return Evaluator{
		Type: evalType,
		Name: name,

		ParseConfig:  parse,
		EvaluatePath: evaluate,

		DeterministicType: reflect.TypeFor[ReachedDatePathResult](),

		Status: func(deterministic PathResult, probabilistic types.JsonValue) types.EvaluationResultStatus {
			if deterministic != nil && satisfied(deterministic) {
				return types.StatusSatisfied
			}
			return types.StatusNotSatisfied
		},
	}
}

func EvaluateNetWorthThresholdTimeline(timeline *types.EvaluationTimeline, target float64) ReachedDatePathResult {
	firstReachedDate := (*string)(nil)
	if timeline == nil {
		return ReachedDatePathResult{Reached: false}
	}
	// Cent comparison: the verdict agrees with the displayed (cent-rounded)
	// row values rather than sub-cent exact internals.
	roundedTarget := roundCurrency(target)
	firstProjectedDate := (*string)(nil)
	for index := range timeline.Rows {
		row := &timeline.Rows[index]
		if row.IsHistorical {
			continue
		}
		date := row.Date
		if firstProjectedDate == nil {
			firstProjectedDate = &date
		}
		if roundCurrency(row.NetWorth) >= roundedTarget {
			firstReachedDate = &date
			break
		}
	}
	return ReachedDatePathResult{
		AlreadyMet:       firstReachedDate != nil && firstProjectedDate != nil && *firstReachedDate == *firstProjectedDate,
		Reached:          firstReachedDate != nil,
		FirstReachedDate: firstReachedDate,
	}
}

var netWorthThresholdDefinition = func() *Evaluator {
	definition := newReachedDateEvaluator(
		types.EvaluationTypeNetWorthThreshold,
		"Net worth threshold",
		typedConfigParser(ParseThresholdConfig),
		func(ctx *ReaderContext, config any) (PathResult, error) {
			typed := config.(types.NetWorthThresholdConfig)
			result := EvaluateNetWorthThresholdTimeline(ctx.GetTimeline(), typed.Target)
			return &result, nil
		},
		func(deterministic PathResult) bool {
			return deterministic.(*ReachedDatePathResult).Reached
		},
	)
	definition.ConfigType = reflect.TypeFor[types.NetWorthThresholdConfig]()
	definition.References = thresholdReferences
	definition.RewriteReferences = rewriteThresholdReferences
	return &definition
}()
