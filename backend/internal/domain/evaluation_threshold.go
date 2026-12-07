package domain

import (
	"math"
	"reflect"
	"sort"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Net worth threshold evaluation.

type thresholdAccumulator struct {
	reachedDates []string
	totalRuns    int
}

// NewReachedDateReader builds the Reader plugin: a reader definition
// for evaluations whose outcome is "the first date a measure crossed a
// target". This is the entire plugin contract for this family — type, name,
// config validation, path evaluation, and the deterministic satisfied
// predicate. Accumulation, finalization, and stochastic status come from
// the shared wiring.

func NewReachedDateReader(
	evalType, name string,
	parse func(config any) (any, error),
	evaluate func(ctx *ReaderContext, config any) (PathResult, error),
	satisfied func(deterministic PathResult) bool,
) *Evaluator {
	definition := newReachedDateEvaluator(evalType, name, parse, evaluate, satisfied)
	return &definition
}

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
		ProbabilisticType: reflect.TypeFor[ReachedDateProbabilisticResult](),

		CreateAccumulator: func(config any, deterministic PathResult) (Accumulator, error) {
			return &thresholdAccumulator{reachedDates: []string{}}, nil
		},
		Accumulate: accumulateReachedDate,
		Finalize: func(accumulator Accumulator) (types.JsonValue, error) {
			return finalizeReachedDates(accumulator.(*thresholdAccumulator)), nil
		},
		Status: func(deterministic PathResult, probabilistic types.JsonValue) types.EvaluationResultStatus {
			if probabilistic != nil {
				result, ok := probabilistic.(*ReachedDateProbabilisticResult)
				if !ok {
					return types.StatusNotSatisfied
				}
				if result.Probability >= 0.5 {
					return types.StatusSatisfied
				}
				return types.StatusNotSatisfied
			}
			if deterministic != nil && satisfied(deterministic) {
				return types.StatusSatisfied
			}
			return types.StatusNotSatisfied
		},
	}
}

// accumulateReachedDate folds one run's result into the shared accumulator.
func accumulateReachedDate(accumulator Accumulator, pathResult PathResult) error {
	acc := accumulator.(*thresholdAccumulator)
	acc.totalRuns++
	if reached, ok := pathResult.(*ReachedDatePathResult); ok && reached.FirstReachedDate != nil {
		acc.reachedDates = append(acc.reachedDates, *reached.FirstReachedDate)
	}
	return nil
}

// finalizeReachedDates aggregates accumulated reached dates into the shared
// probabilistic result shape.
func finalizeReachedDates(acc *thresholdAccumulator) types.JsonValue {
	dates := make([]string, len(acc.reachedDates))
	copy(dates, acc.reachedDates)
	sort.Strings(dates)
	probability := 0.0
	if acc.totalRuns > 0 {
		probability = float64(len(dates)) / float64(acc.totalRuns)
	}
	return &ReachedDateProbabilisticResult{
		MedianReachedDate: datePercentile(dates, 0.5),
		P10ReachedDate:    datePercentile(dates, 0.1),
		P90ReachedDate:    datePercentile(dates, 0.9),
		Probability:       probability,
	}
}

// EvaluateNetWorthThresholdTimeline finds the first projected date at/above target.
func EvaluateNetWorthThresholdTimeline(timeline *types.EvaluationTimeline, target float64) ReachedDatePathResult {
	firstReachedDate := (*string)(nil)
	if timeline == nil {
		return ReachedDatePathResult{Reached: false}
	}
	// Cent comparison: the verdict agrees with the displayed (cent-rounded)
	// row values rather than sub-cent exact internals.
	roundedTarget := roundCurrency(target)
	for index := range timeline.Rows {
		row := &timeline.Rows[index]
		if !row.IsHistorical && roundCurrency(row.NetWorth) >= roundedTarget {
			date := row.Date
			firstReachedDate = &date
			break
		}
	}
	return ReachedDatePathResult{
		Reached:          firstReachedDate != nil,
		FirstReachedDate: firstReachedDate,
	}
}

func datePercentile(sortedDates []string, percentile float64) *string {
	if len(sortedDates) == 0 {
		return nil
	}
	index := int(math.Round(float64(len(sortedDates)-1) * percentile))
	if index < 0 || index >= len(sortedDates) {
		return nil
	}
	return &sortedDates[index]
}

var netWorthThresholdDefinition = func() *Evaluator {
	definition := NewReachedDateReader(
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
	return definition
}()
