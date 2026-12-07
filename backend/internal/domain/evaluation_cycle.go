package domain

import (
	"fmt"
	"reflect"

	"github.com/simhozebs/net-worth-estimator/backend/internal/money"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Cycle fulfillment evaluation. It asks a forward question of the
// projection: will the configured account set's combined statement-cycle
// spend stay within one total set-aside?
//
// The statement window derives from StatementDay anchored at the projection
// start, matching the frontend cycle view. Spend is realized outflow across
// the account set inside the window clipped to the projection horizon
// ([max(cycleStart, projectionStart), cycleEnd]). Recorded pre-start spend is
// represented in starting balances, not in this verdict; the frontend
// breakdown over recorded transactions remains the place to inspect what
// already happened.

// resolveStatementCycle anchors the statement window at statementDay (1-28)
// around todayIso. It returns the inclusive cycle start and the exclusive
// cycle end (the next anchor), so window tests use half-open intervals.
func resolveStatementCycle(todayIso string, statementDay int) (cycleStart, cycleEndExclusive string) {
	day := statementDay
	if day < 1 {
		day = 1
	}
	if day > 28 {
		day = 28
	}
	year, month, dayOfMonth := splitIsoDate(todayIso)
	startYear, startMonth := year, month
	if dayOfMonth < day {
		startMonth--
		if startMonth < 1 {
			startMonth = 12
			startYear--
		}
	}
	cycleStart = fmt.Sprintf("%04d-%02d-%02d", startYear, startMonth, day)
	return cycleStart, AddMonthsClamped(cycleStart, 1)
}

// cycleOutflow sums realized outflow magnitude for an account set on an
// event: negative account deltas. Payments into an account are positive
// deltas and never count as spend.
func cycleOutflow(event *types.TransactionEvent, accountIDs map[string]bool) float64 {
	spent := 0.0
	for _, delta := range event.AccountDeltas {
		if accountIDs[delta.AccountID] && delta.Delta < 0 {
			spent += -delta.Delta
		}
	}
	return spent
}

// EvaluateCycleFulfillmentTimeline measures realized cycle spend against budget.
//
// Spend has two parts. Recorded spend covers enabled one-time outflows dated
// in [cycleStart, projectionStart]: for a one-time transaction the yearly
// realized bucket holds exactly its single applied occurrence, so the
// bucket is precisely attributable. A start-date occurrence already covered
// by a transaction event (no checkpoint suppression) is skipped to avoid double
// counting. Scheduled spend covers realized outflow in transaction events dated
// in [windowStart, cycleEnd). Recurring history is checkpoint truth baked
// into starting balances, not attributable spend, so it stays out.
func EvaluateCycleFulfillmentTimeline(timeline *types.EvaluationTimeline, config types.CycleFulfillmentConfig) *CycleFulfillmentPathResult {
	if timeline == nil {
		return &CycleFulfillmentPathResult{}
	}
	projectionStart := string(timeline.StartDate)
	cycleStart, cycleEndExclusive := resolveStatementCycle(projectionStart, config.StatementDay)
	windowStart := cycleStart
	if CompareIsoDates(windowStart, projectionStart) < 0 {
		windowStart = projectionStart
	}
	// Inclusive display end is the day before the exclusive anchor.
	cycleEnd := FormatIsoDate(MustParseIsoDate(cycleEndExclusive).AddDate(0, 0, -1))
	accountSet := make(map[string]bool, len(config.AccountIDs))
	for _, id := range config.AccountIDs {
		accountSet[id] = true
	}
	startDateEvents := map[string]bool{}
	for index := range timeline.TransactionEvents {
		event := &timeline.TransactionEvents[index]
		if event.Date == projectionStart {
			startDateEvents[event.Origin.TransactionID] = true
		}
	}
	recorded := 0.0
	for index := range timeline.EffectiveModel.Transactions {
		transaction := &timeline.EffectiveModel.Transactions[index]
		if !transaction.Enabled {
			continue
		}
		sourceAccount, ok := TransactionSourceAccount(transaction)
		if !ok || !accountSet[sourceAccount] {
			continue
		}
		day := transactionDay(transaction)
		if day == "" {
			continue
		}
		if CompareIsoDates(day, cycleStart) < 0 || CompareIsoDates(day, projectionStart) > 0 {
			continue
		}
		if day == projectionStart && startDateEvents[transaction.ID] {
			continue
		}
		if byYear, ok := timeline.ProjectionStartTransactionState.RealizedTransactionAmountsByYear[transaction.ID]; ok {
			recorded += maxFloat(0, byYear[day[:4]])
		}
	}
	scheduled := 0.0
	for index := range timeline.TransactionEvents {
		event := &timeline.TransactionEvents[index]
		if CompareIsoDates(event.Date, windowStart) < 0 || CompareIsoDates(event.Date, cycleEndExclusive) >= 0 {
			continue
		}
		scheduled += cycleOutflow(event, accountSet)
	}
	// Derived amounts come from rounded parts in integer cents, and the
	// within-budget verdict compares at the cent (penny-level comparison
	// rule): spent = recorded + scheduled, remaining = budget − spent,
	// shortfall = spent − budget when over — all in cents, so the displayed
	// identities hold exactly. Out-of-domain magnitudes fall back to
	// rounding each exact sum.
	budget, recordedSpend, scheduledSpend, spent, remaining, shortfall, withinBudget := cycleAmountsCents(config.Budget, recorded, scheduled)
	return &CycleFulfillmentPathResult{
		AccountIDs:     append([]string(nil), config.AccountIDs...),
		StatementDay:   config.StatementDay,
		Budget:         budget,
		CycleStart:     IsoDate(cycleStart),
		CycleEnd:       IsoDate(cycleEnd),
		WindowStart:    IsoDate(windowStart),
		DaysTotal:      DaysBetween(cycleStart, cycleEndExclusive),
		DaysLeft:       maxInt(0, DaysBetween(projectionStart, cycleEndExclusive)),
		RecordedSpend:  recordedSpend,
		ScheduledSpend: scheduledSpend,
		Spent:          spent,
		Remaining:      remaining,
		WithinBudget:   withinBudget,
		Shortfall:      shortfall,
	}
}

// cycleAmountsCents derives the cycle money fields in integer cents from
// the exact sums. The within-budget verdict compares at the cent. Magnitudes
// money.Cents cannot represent fall back to rounding each exact sum.
func cycleAmountsCents(budget, recorded, scheduled float64) (budgetOut, recordedOut, scheduledOut, spentOut, remainingOut, shortfallOut float64, withinBudget bool) {
	budgetCents, budgetOK := money.Cents(budget)
	recordedCents, recordedOK := money.Cents(recorded)
	scheduledCents, scheduledOK := money.Cents(scheduled)
	if budgetOK && recordedOK && scheduledOK {
		spentCents := recordedCents + scheduledCents
		shortfallCents := spentCents - budgetCents
		if shortfallCents < 0 {
			shortfallCents = 0
		}
		return MoneyFromCents(budgetCents), MoneyFromCents(recordedCents), MoneyFromCents(scheduledCents),
			MoneyFromCents(spentCents), MoneyFromCents(budgetCents - spentCents), MoneyFromCents(shortfallCents),
			spentCents <= budgetCents
	}
	roundedBudget := roundCurrency(budget)
	roundedSpent := roundCurrency(recorded + scheduled)
	within := roundedSpent <= roundedBudget
	shortfall := 0.0
	if !within {
		shortfall = roundedSpent - roundedBudget
	}
	return roundedBudget, roundCurrency(recorded), roundCurrency(scheduled), roundedSpent,
		roundCurrency(budget - recorded - scheduled), shortfall, within
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func diagnoseCycleConfigTimeline(timeline *types.EvaluationTimeline, config types.CycleFulfillmentConfig) []types.EvaluationDiagnostic {
	diagnostics := []types.EvaluationDiagnostic{}
	if timeline == nil {
		return diagnostics
	}
	byID := map[string]types.Account{}
	for _, account := range timeline.EffectiveModel.Accounts {
		byID[account.ID] = account
	}
	for _, accountID := range config.AccountIDs {
		account, ok := byID[accountID]
		if !ok {
			diagnostics = append(diagnostics, types.EvaluationDiagnostic{
				Code:              "cycle-fulfillment.account.missing",
				Severity:          "warning",
				Message:           "Account '" + accountID + "' does not exist.",
				RelatedAccountIDs: []string{accountID},
			})
			continue
		}
		if !account.Enabled {
			diagnostics = append(diagnostics, types.EvaluationDiagnostic{
				Code:              "cycle-fulfillment.account.disabled",
				Severity:          "warning",
				Message:           "Account '" + accountID + "' is excluded, so its cycle spend is not tracked.",
				RelatedAccountIDs: []string{accountID},
			})
		}
	}
	return diagnostics
}

var cycleFulfillmentDefinition = &Evaluator{
	Type: types.EvaluationTypeCycleFulfillment,
	Name: "Cycle fulfillment",

	// Reader: answers from the timeline's rows and events only.

	ParseConfig: typedConfigParser(ParseCycleFulfillmentConfig),

	ConfigType:        reflect.TypeFor[types.CycleFulfillmentConfig](),
	DeterministicType: reflect.TypeFor[CycleFulfillmentPathResult](),
	ProbabilisticType: reflect.TypeFor[CycleFulfillmentProbabilisticResult](),

	HasReferences:     true,
	References:        cycleReferences,
	RewriteReferences: rewriteCycleReferences,

	EvaluatePath: func(ctx *ReaderContext, config any) (PathResult, error) {
		typed := config.(types.CycleFulfillmentConfig)
		return EvaluateCycleFulfillmentTimeline(ctx.GetTimeline(), typed), nil
	},
	DiagnoseConfig: func(ctx *ReaderContext, config any) []types.EvaluationDiagnostic {
		return diagnoseCycleConfigTimeline(ctx.GetTimeline(), config.(types.CycleFulfillmentConfig))
	},

	CreateAccumulator: func(config any, deterministic PathResult) (Accumulator, error) {
		return &binaryOutcomeAccumulator{amounts: []float64{}}, nil
	},
	Accumulate: func(accumulator Accumulator, pathResult PathResult) error {
		acc := accumulator.(*binaryOutcomeAccumulator)
		result := pathResult.(*CycleFulfillmentPathResult)
		acc.add(result.WithinBudget, roundCurrency(result.Spent))
		return nil
	},
	Finalize: func(accumulator Accumulator) (types.JsonValue, error) {
		acc := accumulator.(*binaryOutcomeAccumulator)
		return &CycleFulfillmentProbabilisticResult{
			RunCount:                acc.runCount,
			SpentPercentiles:        ComputePercentiles(acc.amounts),
			WithinBudgetProbability: acc.successProbability(),
			WithinBudgetRunCount:    acc.successCount,
		}, nil
	},
	Status: func(deterministic PathResult, probabilistic types.JsonValue) types.EvaluationResultStatus {
		return binaryOutcomeStatus(deterministic, probabilistic, func(value types.JsonValue) (float64, bool) {
			result, ok := value.(*CycleFulfillmentProbabilisticResult)
			if !ok {
				return 0, false
			}
			return result.WithinBudgetProbability, true
		}, func(deterministic PathResult) bool {
			result, ok := deterministic.(*CycleFulfillmentPathResult)
			return ok && result.WithinBudget
		})
	},
}
