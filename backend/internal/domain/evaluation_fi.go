package domain

import (
	"fmt"
	"math"
	"reflect"
	"sort"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Financial independence evaluation.

const fiEpsilon = FIShortfallTolerance

type withdrawalAttempt struct {
	date               IsoDate
	accountID          *string
	requestedAmount    float64
	realizedAmount     float64
	bindingConstraints []accountTransactionConstraint
}

// fiPtr returns a pointer to a copy of value, for the conditional
// FIRunOutcome evidence fields whose presence marks the outcome status.
func fiPtr[T any](value T) *T { return &value }

// fiShortfallDatePtr boxes a summary outcome's first-shortfall date so the
// key marshals even when the date itself is nil.
func fiShortfallDatePtr(date *IsoDate) **IsoDate { return &date }

// BuildFICandidateDates returns canonical monthly candidate start dates.
func BuildFICandidateDates(projectionStartDate, projectionEndDate IsoDate, evaluationYears int) []IsoDate {
	dates := []IsoDate{}
	for month := 0; ; month++ {
		date := AddMonthsClamped(projectionStartDate, month)
		if AddYearsClamped(date, evaluationYears) > projectionEndDate {
			break
		}
		dates = append(dates, date)
	}
	return dates
}

func selectedAssetRates(plan *types.FIPlan) map[string]float64 {
	rates := map[string]float64{}
	for _, source := range plan.Sources {
		if source.Type != "asset" || !source.Included {
			continue
		}
		rate := plan.WithdrawalRate
		if source.WithdrawalRateOverride != nil {
			rate = *source.WithdrawalRateOverride
		}
		rates[source.AccountID] = rate
	}
	return rates
}

// selectedAssetRateOrder lists selected asset IDs in first-seen plan-source
// order. FI withdrawal allocation and trajectory payloads iterate in this order;
// the remainder is absorbed by the last account, so ordering changes allocation
// pennies.
func selectedAssetRateOrder(plan *types.FIPlan, rates map[string]float64) []string {
	order := make([]string, 0, len(rates))
	seen := map[string]bool{}
	for _, source := range plan.Sources {
		if seen[source.AccountID] {
			continue
		}
		if _, ok := rates[source.AccountID]; !ok {
			continue
		}
		seen[source.AccountID] = true
		order = append(order, source.AccountID)
	}
	return order
}

func selectedCashflowIDs(plan *types.FIPlan) map[string]bool {
	ids := map[string]bool{}
	for _, source := range plan.Sources {
		if source.Type == "cashflow" && source.Included {
			ids[source.TransactionID] = true
		}
	}
	return ids
}

func latestRowAtOrBefore(rows []types.ProjectionRow, date IsoDate) *types.ProjectionRow {
	low, high := 0, len(rows)-1
	var match *types.ProjectionRow
	for low <= high {
		middle := (low + high) / 2
		row := &rows[middle]
		if row.Date <= date {
			match = row
			low = middle + 1
		} else {
			high = middle - 1
		}
	}
	return match
}

func balancesAt(row *types.ProjectionRow, accounts []types.Account) map[string]float64 {
	balances := map[string]float64{}
	for _, account := range accounts {
		balances[account.ID] = 0
	}
	if row != nil {
		for _, snapshot := range row.AccountSnapshots {
			balances[snapshot.AccountID] = snapshot.Balance
		}
	}
	return balances
}

func expenseAt(plan *types.FIPlan, baselineDate, date IsoDate) float64 {
	years := math.Max(0, float64(DaysBetween(baselineDate, date))/365.2425)
	return plan.AnnualExpenseTarget * math.Pow(1+plan.AnnualExpenseGrowthRate, years)
}

func expenseBaselineDate(plan *types.FIPlan, projectionStartDate, candidateDate IsoDate) IsoDate {
	if plan.AnnualExpenseTargetBasis == types.ExpenseBasisProjectionStart {
		return projectionStartDate
	}
	return candidateDate
}

func realizedCashflowBetween(events []types.TransactionEvent, cashflowIDs map[string]bool, startDate, endDate IsoDate) float64 {
	if len(cashflowIDs) == 0 {
		return 0
	}
	total := 0.0
	for index := range events {
		event := &events[index]
		if event.Date <= startDate {
			continue
		}
		if event.Date > endDate {
			break
		}
		if cashflowIDs[event.Origin.TransactionID] {
			total += event.RealizedAmount
		}
	}
	return total
}

func realizedCashflowByMonth(events []types.TransactionEvent, cashflowIDs map[string]bool, candidateDate IsoDate, monthCount int) []float64 {
	amounts := make([]float64, monthCount)
	if len(cashflowIDs) == 0 {
		return amounts
	}
	month := 0
	for index := range events {
		event := &events[index]
		if event.Date <= candidateDate {
			continue
		}
		for month < monthCount && event.Date > AddMonthsClamped(candidateDate, month+1) {
			month++
		}
		if month >= monthCount {
			break
		}
		if cashflowIDs[event.Origin.TransactionID] {
			amounts[month] += event.RealizedAmount
		}
	}
	return amounts
}

func optimisticLaterYearWithdrawalCapacity(balances map[string]float64, assetRateOrder []string, assetRates map[string]float64, accountsByID map[string]types.Account) float64 {
	capacity := 0.0
	for _, accountID := range assetRateOrder {
		rate := assetRates[accountID]
		if rate == 0 {
			continue
		}
		account, ok := accountsByID[accountID]
		if !ok {
			continue
		}
		upperBalance := math.Max(balances[accountID], account.MaxBalanceValue())
		floorCapacity := math.Max(0, upperBalance-account.MinBalanceValue())
		rateCapacity := math.Max(0, upperBalance) * rate
		capacity += math.Min(floorCapacity, rateCapacity)
	}
	return capacity
}

type transactionDisposition int

const (
	dispositionDisabled transactionDisposition = iota
	dispositionObserveBasePath
	dispositionApplyInBranch
)

func classifyTransactionDispositions(path *types.ProjectionPath, cashflowIDs, continuingIDs map[string]bool) map[string]transactionDisposition {
	dispositions := map[string]transactionDisposition{}
	for id := range TransactionIDs(&path.EffectiveModel) {
		switch {
		case cashflowIDs[id]:
			dispositions[id] = dispositionObserveBasePath
		case continuingIDs[id]:
			dispositions[id] = dispositionApplyInBranch
		default:
			dispositions[id] = dispositionDisabled
		}
	}
	return dispositions
}

func initializeBranchSimulationState(balances map[string]float64, events []types.TransactionEvent, candidateDate IsoDate, startState *types.ProjectionPath) SimulationState {
	// Deep-copy the prepared projection-start transaction ledger through the
	// shared cloner (the same copy the purchases candidate rebuilds from),
	// then apply base-path events up to the candidate date. Losses are
	// balance adjustments, not cap consumption: only non-negative
	// realizations accrue against the annual cap.
	state := CloneSimulationState(SimulationState{
		Balances:                         balances,
		LatestRealizedTransactionAmounts: startState.ProjectionStartTransactionState.LatestRealizedTransactionAmounts,
		LatestRealizedTransactionDates:   startState.ProjectionStartTransactionState.LatestRealizedTransactionDates,
		RealizedTransactionAmountsByYear: startState.ProjectionStartTransactionState.RealizedTransactionAmountsByYear,
	})
	latest := state.LatestRealizedTransactionAmounts
	dates := state.LatestRealizedTransactionDates
	byYear := state.RealizedTransactionAmountsByYear
	for index := range events {
		event := &events[index]
		if event.Date > candidateDate {
			break
		}
		transactionID := event.Origin.TransactionID
		latest[transactionID] = event.RealizedAmount
		dates[transactionID] = string(event.Date)
		yearMap, ok := byYear[transactionID]
		if !ok {
			yearMap = map[string]float64{}
			byYear[transactionID] = yearMap
		}
		// Losses are balance adjustments, not cap consumption: only
		// non-negative realizations accrue against the annual cap.
		yearMap[event.Date[:4]] += math.Max(0, event.RealizedAmount)
	}
	return state
}

type branchEventGroup struct {
	date        IsoDate
	occurrences []DatedTransactionOccurrence
}

func applyBranchTransactionEvents(events []branchEventGroup, baseRealizedByDateAndTransaction map[string]float64, dispositions map[string]transactionDisposition, transitions *TransitionRuntime) (float64, error) {
	observedDirectIncome := 0.0
	for _, group := range events {
		sorted := make([]DatedTransactionOccurrence, len(group.occurrences))
		copy(sorted, group.occurrences)
		sortOccurrences(sorted)
		for _, occurrence := range sorted {
			transaction := occurrence.Transaction
			disposition, ok := dispositions[transaction.ID]
			if !ok || disposition == dispositionDisabled {
				continue
			}
			if disposition == dispositionObserveBasePath {
				key := fmt.Sprintf("%s:%s", group.date, transaction.ID)
				realizedAmount := baseRealizedByDateAndTransaction[key]
				transitions.ObserveTransaction(transaction.ID, realizedAmount, group.date)
				observedDirectIncome += realizedAmount
				continue
			}
			if _, err := transitions.ExecuteTransaction(occurrence, group.date, false); err != nil {
				return 0, fmt.Errorf("apply transaction %q on %s: %w", transaction.ID, group.date, err)
			}
		}
	}
	return observedDirectIncome, nil
}

// fiCycleShared holds the candidate-independent inputs for FI branch-cycle
// evaluation. EvaluateFinancialIndependence builds it once per evaluation;
// per-candidate evaluateCycle calls previously rebuilt these maps (O(E))
// for every candidate date (O(M*E) total). Sharing them is read-only and
// bit-identical: branch execution never mutates transactions or dispositions.
type fiCycleShared struct {
	assetRates                       map[string]float64
	assetRateOrder                   []string
	cashflowIDs                      map[string]bool
	accountsByID                     map[string]types.Account
	dispositions                     map[string]transactionDisposition
	branchTransactions               []types.Transaction
	branchRules                      []types.Schedule
	baseRealizedByDateAndTransaction map[string]float64
}

func newFICycleShared(path *types.ProjectionPath, plan *types.FIPlan) *fiCycleShared {
	assetRates := selectedAssetRates(plan)
	assetRateOrder := selectedAssetRateOrder(plan, assetRates)
	cashflowIDs := selectedCashflowIDs(plan)
	accountsByID := make(map[string]types.Account, len(path.EffectiveModel.Accounts))
	for _, account := range path.EffectiveModel.Accounts {
		accountsByID[account.ID] = account
	}
	continuingIDs := map[string]bool{}
	for _, id := range plan.ContinuingTransactionIDs {
		if !cashflowIDs[id] {
			continuingIDs[id] = true
		}
	}
	dispositions := classifyTransactionDispositions(path, cashflowIDs, continuingIDs)
	branchTransactions := []types.Transaction{}
	for index := range path.EffectiveModel.Transactions {
		transaction := &path.EffectiveModel.Transactions[index]
		if transaction.Enabled && dispositions[transaction.ID] != dispositionDisabled {
			branchTransactions = append(branchTransactions, *transaction)
		}
	}
	branchRules := []types.Schedule{}
	for index := range path.EffectiveModel.Schedules {
		rule := &path.EffectiveModel.Schedules[index]
		if rule.Enabled && dispositions[rule.ID] != dispositionDisabled {
			branchRules = append(branchRules, *rule)
		}
	}
	baseRealizedByDateAndTransaction := make(map[string]float64, len(path.TransactionEvents))
	for index := range path.TransactionEvents {
		event := &path.TransactionEvents[index]
		key := event.Date + ":" + event.Origin.TransactionID
		baseRealizedByDateAndTransaction[key] = event.RealizedAmount
	}
	return &fiCycleShared{
		assetRates:                       assetRates,
		assetRateOrder:                   assetRateOrder,
		cashflowIDs:                      cashflowIDs,
		accountsByID:                     accountsByID,
		dispositions:                     dispositions,
		branchTransactions:               branchTransactions,
		branchRules:                      branchRules,
		baseRealizedByDateAndTransaction: baseRealizedByDateAndTransaction,
	}
}

func evaluateCycleWithShared(path *types.ProjectionPath, plan *types.FIPlan, shared *fiCycleShared, candidate *FIRow, monteCarloSample *types.MonteCarloSample, captureBalanceTrajectory, summaryOnly bool) (*FIRunOutcome, error) {
	if !candidate.IsEligible && !captureBalanceTrajectory {
		return &FIRunOutcome{
			CandidateDate:                    candidate.Date,
			Status:                           "ineligible",
			MinimumNetWorthMet:               candidate.MinimumNetWorthMet,
			InitialCoverageMet:               candidate.IsCovered,
			ExpensesFullyCovered:             fiPtr(false),
			HadWithdrawalShortfall:           fiPtr(false),
			StartingSelectedAssetBalance:     fiPtr(candidate.SelectedAssetBalance),
			EndingSelectedAssetBalance:       fiPtr(candidate.SelectedAssetBalance),
			StartingRealSelectedAssetBalance: fiPtr(candidate.SelectedAssetBalance),
			EndingRealSelectedAssetBalance:   fiPtr(candidate.SelectedAssetBalance),
			PrincipalReplenished:             fiPtr(false),
			CycleEstablished:                 false,
			Withdrawals:                      summarizeWithdrawals(nil),
			BalanceTrajectory:                fiPtr([]types.FIBalanceTrajectoryPoint{}),
		}, nil
	}
	candidateRow := latestRowAtOrBefore(path.Rows, candidate.Date)
	assetRates := shared.assetRates
	assetRateOrder := shared.assetRateOrder
	expenseBaseline := expenseBaselineDate(plan, path.ProjectionStartDate, candidate.Date)
	cashflowIDs := shared.cashflowIDs
	accountsByID := shared.accountsByID
	candidateBalances := balancesAt(candidateRow, path.EffectiveModel.Accounts)

	if summaryOnly {
		monthCount := plan.EvaluationYears * 12
		minimumWithdrawals := MinimumAnnualWithdrawals(
			candidate.Date,
			plan.EvaluationYears,
			func(date IsoDate) float64 { return expenseAt(plan, expenseBaseline, date) },
			realizedCashflowByMonth(path.TransactionEvents, cashflowIDs, candidate.Date, monthCount),
		)
		if HasInsufficientOptimisticWithdrawalCapacity(minimumWithdrawals, candidate.AnnualWithdrawalCapacity, optimisticLaterYearWithdrawalCapacity(candidateBalances, assetRateOrder, assetRates, accountsByID)) {
			return &FIRunOutcome{
				CandidateDate:       candidate.Date,
				Status:              "summary",
				SimulationAttempted: fiPtr(false),
				MinimumNetWorthMet:  candidate.MinimumNetWorthMet,
				InitialCoverageMet:  candidate.IsCovered,
				CycleEstablished:    false,
				FirstShortfallDate:  fiShortfallDatePtr(nil),
			}, nil
		}
	}

	startingSelectedAssetBalance := 0.0
	for _, accountID := range assetRateOrder {
		startingSelectedAssetBalance += math.Max(0, candidateBalances[accountID])
	}
	dispositions := shared.dispositions
	branchTransactions := shared.branchTransactions
	branchRules := shared.branchRules
	baseRealizedByDateAndTransaction := shared.baseRealizedByDateAndTransaction
	transitions := CreateTransitionRuntime(types.SimulationInputs{
		Accounts:     path.EffectiveModel.Accounts,
		Transactions: branchTransactions,
		Schedules:    branchRules,
		PaymentTerms: path.EffectiveModel.PaymentTerms,
	}, initializeBranchSimulationState(candidateBalances, path.TransactionEvents, candidate.Date, path), path.ProjectionStartDate, monteCarloSample)
	balances := transitions.State.Balances
	selectedAccountIDs := assetRateOrder
	balanceTrajectoryRow := func(date IsoDate) types.FIBalanceTrajectoryPoint {
		accountsPayload := make([]types.FIBalanceTrajectoryAccount, 0, len(selectedAccountIDs))
		for _, accountID := range selectedAccountIDs {
			accountsPayload = append(accountsPayload, types.FIBalanceTrajectoryAccount{
				AccountID: accountID,
				Balance:   balances[accountID],
			})
		}
		return types.FIBalanceTrajectoryPoint{Accounts: accountsPayload, Date: date}
	}

	cycleEnd := AddYearsClamped(candidate.Date, plan.EvaluationYears)
	eventDates, err := ResolveOccurrences(branchRules, branchTransactions, candidate.Date, cycleEnd, false)
	if err != nil {
		return nil, err
	}
	periods := make([]BehaviorPeriod, plan.EvaluationYears*12)
	for index := range periods {
		periods[index] = BehaviorPeriod{
			Index:     index,
			StartDate: AddMonthsClamped(candidate.Date, index),
			EndDate:   AddMonthsClamped(candidate.Date, index+1),
		}
	}
	eventsByPeriod := make([][]branchEventGroup, len(periods))
	groupDates := make([]string, 0, len(eventDates.ByDate))
	for date := range eventDates.ByDate {
		groupDates = append(groupDates, date)
	}
	sort.Slice(groupDates, func(i, j int) bool { return CompareIsoDates(groupDates[i], groupDates[j]) < 0 })
	periodIndex := 0
	for _, date := range groupDates {
		for periodIndex < len(periods) && date > periods[periodIndex].EndDate {
			periodIndex++
		}
		if periodIndex < len(periods) && date > periods[periodIndex].StartDate {
			eventsByPeriod[periodIndex] = append(eventsByPeriod[periodIndex], branchEventGroup{date: date, occurrences: eventDates.ByDate[date]})
		}
	}

	type branchState struct {
		hadWithdrawalShortfall       bool
		firstShortfallDate           *IsoDate
		withdrawalAttempts           []withdrawalAttempt
		remainingWithdrawalByAccount map[string]float64
		balanceTrajectory            []types.FIBalanceTrajectoryPoint
	}

	// First application/transition error is surfaced after the behavior loop as an
	// evaluation diagnostic.
	var branchErr error

	behavior := ReactiveBehavior[branchState, *FIRunOutcome]{
		Initialize: func() branchState {
			state := branchState{
				remainingWithdrawalByAccount: map[string]float64{},
				balanceTrajectory:            []types.FIBalanceTrajectoryPoint{},
			}
			if captureBalanceTrajectory {
				state.balanceTrajectory = append(state.balanceTrajectory, balanceTrajectoryRow(candidate.Date))
			}
			return state
		},
		Advance: func(state *branchState, period BehaviorPeriod) {
			if period.Index%12 == 0 {
				state.remainingWithdrawalByAccount = map[string]float64{}
				for _, accountID := range assetRateOrder {
					rate := assetRates[accountID]
					state.remainingWithdrawalByAccount[accountID] = math.Max(0, balances[accountID]) * rate
				}
			}
			directIncome, err := applyBranchTransactionEvents(eventsByPeriod[period.Index], baseRealizedByDateAndTransaction, dispositions, transitions)
			if err != nil && branchErr == nil {
				branchErr = err
				return
			}
			if branchErr != nil {
				return
			}
			remainingExpense := maxFloat(0, expenseAt(plan, expenseBaseline, period.StartDate)/12-directIncome)
			type capacityEntry struct {
				accountID   string
				actionLimit float64
				capacity    float64
			}
			capacities := make([]capacityEntry, 0, len(assetRates))
			for _, accountID := range assetRateOrder {
				accountLimit := GetWithdrawableAmount(balances, accountsByID, accountID)
				actionLimit := math.Min(math.Max(0, balances[accountID]), state.remainingWithdrawalByAccount[accountID])
				capacities = append(capacities, capacityEntry{accountID: accountID, actionLimit: actionLimit, capacity: math.Min(accountLimit, actionLimit)})
			}
			totalCapacity := 0.0
			for _, entry := range capacities {
				totalCapacity += entry.capacity
			}
			requestedExpense := remainingExpense
			allocatedRequest := 0.0
			recordWithdrawal := func(sourceAccountID *string, requestedAmount float64, limitRemaining *float64) {
				var balancesBefore map[string]float64
				if !summaryOnly {
					balancesBefore = SnapshotBalances(balances)
				}
				transaction, _ := transitions.ExecuteGeneratedTransaction(AccountTransactionAction{
					SourceAccountID: sourceAccountID,
					Destinations:    nil,
					RequestedAmount: requestedAmount,
					LimitRemaining:  limitRemaining,
				})
				if balancesBefore != nil {
					constraints := ClassifyTransactionConstraints(transactionConstraintInput{
						SourceAccountID: sourceAccountID,
						Destinations:    nil,
						RequestedAmount: requestedAmount,
						RealizedAmount:  transaction.Result.RealizedAmount,
						BalancesBefore:  balancesBefore,
						AccountsByID:    accountsByID,
						LimitRemaining:  limitRemaining,
					})
					state.withdrawalAttempts = append(state.withdrawalAttempts, withdrawalAttempt{
						date:               period.StartDate,
						accountID:          sourceAccountID,
						requestedAmount:    requestedAmount,
						realizedAmount:     transaction.Result.RealizedAmount,
						bindingConstraints: constraints,
					})
				}
				if sourceAccountID != nil {
					state.remainingWithdrawalByAccount[*sourceAccountID] = math.Max(0, state.remainingWithdrawalByAccount[*sourceAccountID]-transaction.Result.RealizedAmount)
				}
				remainingExpense -= transaction.Result.RealizedAmount
			}
			for index, entry := range capacities {
				var requestedAmount float64
				if index == len(capacities)-1 {
					requestedAmount = requestedExpense - allocatedRequest
				} else if totalCapacity > 0 {
					requestedAmount = requestedExpense * (entry.capacity / totalCapacity)
				} else {
					requestedAmount = requestedExpense / float64(len(capacities))
				}
				allocatedRequest += requestedAmount
				actionLimitCopy := entry.actionLimit
				recordWithdrawal(&entry.accountID, requestedAmount, &actionLimitCopy)
			}
			// Shortfall gates compare rounded amounts, matching the
			// rounded-parts classification in summarizeWithdrawals: a
			// sub-cent remainder that rounds to the tolerance is not a
			// shortfall.
			if len(capacities) == 0 && roundCurrency(requestedExpense) > fiEpsilon {
				zeroLimit := 0.0
				recordWithdrawal(nil, requestedExpense, &zeroLimit)
			}
			if roundCurrency(remainingExpense) > fiEpsilon {
				state.hadWithdrawalShortfall = true
				if state.firstShortfallDate == nil {
					date := period.StartDate
					state.firstShortfallDate = &date
				}
			}
			if captureBalanceTrajectory {
				state.balanceTrajectory = append(state.balanceTrajectory, balanceTrajectoryRow(period.EndDate))
			}
		},
		ShouldStop: func(state *branchState, period BehaviorPeriod) bool {
			return branchErr != nil || (summaryOnly && state.hadWithdrawalShortfall)
		},
		Finish: func(state *branchState) *FIRunOutcome {
			if summaryOnly && state.hadWithdrawalShortfall {
				return &FIRunOutcome{
					CandidateDate:       candidate.Date,
					Status:              "summary",
					SimulationAttempted: fiPtr(true),
					MinimumNetWorthMet:  true,
					InitialCoverageMet:  true,
					CycleEstablished:    false,
					FirstShortfallDate:  fiShortfallDatePtr(state.firstShortfallDate),
				}
			}
			endingSelectedAssetBalance := 0.0
			for _, accountID := range selectedAccountIDs {
				endingSelectedAssetBalance += math.Max(0, balances[accountID])
			}
			inflationFactor := math.Pow(1+plan.AnnualExpenseGrowthRate, float64(plan.EvaluationYears))
			endingRealSelectedAssetBalance := endingSelectedAssetBalance / inflationFactor
			principalReplenished := false
			switch plan.PrincipalPolicy {
			case types.PrincipalAllowDrawdown:
				principalReplenished = true
			case types.PrincipalPreserveNominal:
				principalReplenished = endingSelectedAssetBalance+fiEpsilon >= startingSelectedAssetBalance
			case types.PrincipalPreserveReal:
				principalReplenished = endingRealSelectedAssetBalance+fiEpsilon >= startingSelectedAssetBalance
			}
			cycleEstablished := candidate.IsEligible && !state.hadWithdrawalShortfall && principalReplenished
			if summaryOnly {
				return &FIRunOutcome{
					CandidateDate:       candidate.Date,
					Status:              "summary",
					SimulationAttempted: fiPtr(true),
					MinimumNetWorthMet:  true,
					InitialCoverageMet:  true,
					CycleEstablished:    cycleEstablished,
					FirstShortfallDate:  fiShortfallDatePtr(nil),
				}
			}
			status := "ineligible"
			if candidate.IsEligible {
				status = "evaluated"
			}
			return &FIRunOutcome{
				CandidateDate:                    candidate.Date,
				Status:                           status,
				MinimumNetWorthMet:               candidate.MinimumNetWorthMet,
				InitialCoverageMet:               candidate.IsCovered,
				ExpensesFullyCovered:             fiPtr(!state.hadWithdrawalShortfall),
				HadWithdrawalShortfall:           fiPtr(state.hadWithdrawalShortfall),
				StartingSelectedAssetBalance:     fiPtr(startingSelectedAssetBalance),
				EndingSelectedAssetBalance:       fiPtr(endingSelectedAssetBalance),
				StartingRealSelectedAssetBalance: fiPtr(startingSelectedAssetBalance),
				EndingRealSelectedAssetBalance:   fiPtr(endingRealSelectedAssetBalance),
				PrincipalReplenished:             fiPtr(principalReplenished),
				CycleEstablished:                 cycleEstablished,
				Withdrawals:                      summarizeWithdrawals(state.withdrawalAttempts),
				BalanceTrajectory:                fiPtr(state.balanceTrajectory),
			}
		},
	}
	outcome := RunReactiveBehavior(periods, behavior)
	if branchErr != nil {
		return nil, branchErr
	}
	return outcome, nil
}

// EvaluateFinancialIndependence runs the deterministic FI analysis.
func EvaluateFinancialIndependence(path *types.ProjectionPath, plan *types.FIPlan, monteCarloSample *types.MonteCarloSample, detailLevel string) (*FIAnalysisResult, error) {
	assetRates := selectedAssetRates(plan)
	assetRateOrder := selectedAssetRateOrder(plan, assetRates)
	cashflowIDs := selectedCashflowIDs(plan)
	requestedDates := BuildFICandidateDates(path.ProjectionStartDate, path.ProjectionEndDate, plan.EvaluationYears)
	unique := map[IsoDate]bool{}
	filtered := []IsoDate{}
	for _, date := range requestedDates {
		if unique[date] {
			continue
		}
		unique[date] = true
		if date >= path.ProjectionStartDate && AddYearsClamped(date, plan.EvaluationYears) <= path.ProjectionEndDate {
			filtered = append(filtered, date)
		}
	}
	sort.Slice(filtered, func(i, j int) bool { return CompareIsoDates(filtered[i], filtered[j]) < 0 })

	result := &FIAnalysisResult{
		Rows:        []FIRow{},
		RunOutcomes: []*FIRunOutcome{},
	}
	for _, date := range filtered {
		row := latestRowAtOrBefore(path.Rows, date)
		annualDirectIncome := realizedCashflowBetween(path.TransactionEvents, cashflowIDs, date, AddYearsClamped(date, 1))
		analysisRow := FIRow{Date: date, AssetContributions: []FIAssetContribution{}}
		analysisRow.MinimumNetWorth = plan.MinimumNetWorth
		// One balance map per candidate (O(A)) instead of one snapshot scan
		// per selected asset (O(S*A)). balancesAt zero-fills missing
		// accounts, matching balanceAt's missing-as-zero semantics here.
		rowBalances := balancesAt(row, path.EffectiveModel.Accounts)
		for _, accountID := range assetRateOrder {
			rate := assetRates[accountID]
			balance := math.Max(0, rowBalances[accountID])
			analysisRow.AssetContributions = append(analysisRow.AssetContributions, FIAssetContribution{
				AccountID:                accountID,
				Balance:                  balance,
				WithdrawalRate:           rate,
				AnnualWithdrawalCapacity: balance * rate,
			})
		}
		selectedAssetBalance := 0.0
		annualWithdrawalCapacity := 0.0
		for _, contribution := range analysisRow.AssetContributions {
			selectedAssetBalance += contribution.Balance
			annualWithdrawalCapacity += contribution.AnnualWithdrawalCapacity
		}
		analysisRow.SelectedAssetBalance = selectedAssetBalance
		analysisRow.AnnualWithdrawalCapacity = annualWithdrawalCapacity
		analysisRow.AnnualDirectIncome = annualDirectIncome
		analysisRow.AnnualExpenseTarget = expenseAt(plan, expenseBaselineDate(plan, path.ProjectionStartDate, date), date)
		analysisRow.TotalAnnualCapacity = annualDirectIncome + annualWithdrawalCapacity
		if analysisRow.AnnualExpenseTarget > 0 {
			analysisRow.CoverageRatio = analysisRow.TotalAnnualCapacity / analysisRow.AnnualExpenseTarget
		}
		netWorth := 0.0
		if row != nil {
			netWorth = row.NetWorth
		}
		analysisRow.NetWorth = netWorth
		analysisRow.MinimumNetWorthMet = netWorth >= plan.MinimumNetWorth
		analysisRow.IsCovered = analysisRow.AnnualExpenseTarget > 0 && analysisRow.CoverageRatio >= 1
		analysisRow.IsEligible = analysisRow.MinimumNetWorthMet && analysisRow.IsCovered
		result.Rows = append(result.Rows, analysisRow)
	}

	shared := newFICycleShared(path, plan)
	for index := range result.Rows {
		candidate := &result.Rows[index]
		outcome, err := evaluateCycleWithShared(path, plan, shared, candidate, monteCarloSample, false, true)
		if err != nil {
			return nil, fmt.Errorf("fi.cycle.summary: %w", err)
		}
		result.RunOutcomes = append(result.RunOutcomes, outcome)
		if outcome.CycleEstablished {
			break
		}
	}
	if detailLevel != "summary" {
		selectedIndex := SelectFIOutcomeIndex(result.RunOutcomes)
		if selectedIndex >= 0 && selectedIndex < len(result.Rows) {
			candidate := &result.Rows[selectedIndex]
			outcome, err := evaluateCycleWithShared(path, plan, shared, candidate, monteCarloSample, monteCarloSample == nil, false)
			if err != nil {
				return nil, fmt.Errorf("fi.cycle.detailed: %w", err)
			}
			result.RunOutcomes[selectedIndex] = outcome
		}
	}

	for index := range result.Rows {
		row := &result.Rows[index]
		if row.IsCovered {
			date := row.Date
			result.Milestones.FirstCoverageDate = &date
			break
		}
	}
	for _, outcome := range result.RunOutcomes {
		if outcome.CycleEstablished {
			date := outcome.CandidateDate
			result.Milestones.FirstSelfSustainingDate = &date
			break
		}
	}
	roundFIResultMoney(result)
	return result, nil
}

// roundFIResultMoney rounds every money field of the finished FI result to
// cents at the wire boundary; candidate selection and coverage verdicts above
// ran on exact values. Derived fields come from rounded parts: a row's
// selected balance and withdrawal capacity are sums of its rounded
// contributions, total capacity adds the rounded direct income, outcome
// starting balances mirror the rounded row balance, and a detailed outcome's
// ending selected balance sums its rounded trajectory endpoint. Withdrawal
// summaries were already cent-rounded by their builder.
func roundFIResultMoney(result *FIAnalysisResult) {
	if result == nil {
		return
	}
	for index := range result.Rows {
		row := &result.Rows[index]
		selected := 0.0
		capacity := 0.0
		for contributionIndex := range row.AssetContributions {
			contribution := &row.AssetContributions[contributionIndex]
			contribution.Balance = roundCurrency(contribution.Balance)
			contribution.AnnualWithdrawalCapacity = roundCurrency(contribution.AnnualWithdrawalCapacity)
			selected += contribution.Balance
			capacity += contribution.AnnualWithdrawalCapacity
		}
		row.SelectedAssetBalance = roundCurrency(selected)
		row.AnnualWithdrawalCapacity = roundCurrency(capacity)
		row.NetWorth = roundCurrency(row.NetWorth)
		row.MinimumNetWorth = roundCurrency(row.MinimumNetWorth)
		row.AnnualDirectIncome = roundCurrency(row.AnnualDirectIncome)
		row.AnnualExpenseTarget = roundCurrency(row.AnnualExpenseTarget)
		row.TotalAnnualCapacity = roundCurrency(row.AnnualDirectIncome + row.AnnualWithdrawalCapacity)
	}
	roundFIPtr := func(value *float64) *float64 {
		if value == nil {
			return nil
		}
		rounded := roundCurrency(*value)
		return &rounded
	}
	for index, outcome := range result.RunOutcomes {
		if outcome == nil {
			continue
		}
		if index < len(result.Rows) {
			starting := result.Rows[index].SelectedAssetBalance
			if outcome.StartingSelectedAssetBalance != nil {
				outcome.StartingSelectedAssetBalance = &starting
			}
			if outcome.StartingRealSelectedAssetBalance != nil {
				outcome.StartingRealSelectedAssetBalance = &starting
			}
		} else {
			outcome.StartingSelectedAssetBalance = roundFIPtr(outcome.StartingSelectedAssetBalance)
			outcome.StartingRealSelectedAssetBalance = roundFIPtr(outcome.StartingRealSelectedAssetBalance)
		}
		outcome.EndingSelectedAssetBalance = roundFIPtr(outcome.EndingSelectedAssetBalance)
		outcome.EndingRealSelectedAssetBalance = roundFIPtr(outcome.EndingRealSelectedAssetBalance)
		if outcome.BalanceTrajectory != nil {
			points := *outcome.BalanceTrajectory
			for pointIndex := range points {
				for accountIndex := range points[pointIndex].Accounts {
					points[pointIndex].Accounts[accountIndex].Balance = roundCurrency(points[pointIndex].Accounts[accountIndex].Balance)
				}
			}
			if len(points) > 0 && outcome.EndingSelectedAssetBalance != nil {
				ending := 0.0
				for _, account := range points[len(points)-1].Accounts {
					if account.Balance > 0 {
						ending += account.Balance
					}
				}
				rounded := roundCurrency(ending)
				outcome.EndingSelectedAssetBalance = &rounded
			}
		}
	}
}

// AvailableFIPlan filters sources to existing accounts/transactions.
func AvailableFIPlan(path *types.ProjectionPath, config *types.FIPlan) *types.FIPlan {
	accountIDs := map[string]bool{}
	for _, account := range path.EffectiveModel.Accounts {
		accountIDs[account.ID] = true
	}
	transactionIDs := TransactionIDs(&path.EffectiveModel)
	filtered := *config
	filtered.Sources = []types.FISource{}
	for _, source := range config.Sources {
		if source.Type == "asset" {
			if accountIDs[source.AccountID] {
				filtered.Sources = append(filtered.Sources, source)
			}
		} else if transactionIDs[source.TransactionID] {
			filtered.Sources = append(filtered.Sources, source)
		}
	}
	filtered.ContinuingTransactionIDs = []string{}
	for _, id := range config.ContinuingTransactionIDs {
		if transactionIDs[id] {
			filtered.ContinuingTransactionIDs = append(filtered.ContinuingTransactionIDs, id)
		}
	}
	return &filtered
}

type fiAccumulator struct {
	candidateDates     []IsoDate
	cycleSuccessCounts []int
	requiredConfidence float64
	successfulRunCount int
	runCount           int
}

var financialIndependenceDefinition = &Evaluator{NeedsPath: true,
	Type: types.EvaluationTypeFinancialIndependence,
	Name: "Financial independence",

	// NeedsPath: FI receives the projection path and Monte Carlo sample.
	// It applies continuing transactions in branch transitions against
	// the shared base path. Branch state only; it never prepares a
	// fresh simulation.

	ParseConfig: typedConfigParser(ParseFIPlan),

	ConfigType:        reflect.TypeFor[types.FIPlan](),
	DeterministicType: reflect.TypeFor[FIAnalysisResult](),
	ProbabilisticType: reflect.TypeFor[FIProbabilisticResult](),

	HasReferences:     true,
	References:        financialIndependenceReferences,
	RewriteReferences: rewriteFinancialIndependenceReferences,

	DiagnoseConfig: func(ctx *ReaderContext, config any) []types.EvaluationDiagnostic {
		typed := config.(types.FIPlan)
		timeline := ctx.GetTimeline()
		if timeline == nil {
			return nil
		}
		accountIDs := map[string]bool{}
		for _, account := range timeline.EffectiveModel.Accounts {
			accountIDs[account.ID] = true
		}
		transactionIDs := TransactionIDs(&timeline.EffectiveModel)
		diagnostics := []types.EvaluationDiagnostic{}
		for _, source := range typed.Sources {
			if !source.Included {
				continue
			}
			var missing bool
			if source.Type == "asset" {
				missing = !accountIDs[source.AccountID]
			} else {
				missing = !transactionIDs[source.TransactionID]
			}
			if !missing {
				continue
			}
			diagnostic := types.EvaluationDiagnostic{
				Code:     "missing-financial-independence-source",
				Severity: "warning",
				Message:  "An enabled FI source is unavailable and was ignored.",
			}
			if source.Type == "asset" {
				diagnostic.RelatedAccountIDs = []string{source.AccountID}
			} else {
				diagnostic.RelatedTransactionIDs = []string{source.TransactionID}
			}
			diagnostics = append(diagnostics, diagnostic)
		}
		return diagnostics
	},

	EvaluateWithPath: func(ctx *PathContext, config any) (PathResult, error) {
		typed := config.(types.FIPlan)
		available := AvailableFIPlan(ctx.Path, &typed)
		return EvaluateFinancialIndependence(ctx.Path, available, ctx.MonteCarloSample, ctx.DetailLevel)
	},

	CreateAccumulator: func(config any, deterministic PathResult) (Accumulator, error) {
		typed := config.(types.FIPlan)
		analysis := deterministic.(*FIAnalysisResult)
		acc := &fiAccumulator{
			candidateDates:     make([]IsoDate, len(analysis.Rows)),
			cycleSuccessCounts: make([]int, len(analysis.Rows)),
			requiredConfidence: typed.RequiredConfidence,
		}
		for index, row := range analysis.Rows {
			acc.candidateDates[index] = row.Date
		}
		return acc, nil
	},
	Accumulate: func(accumulator Accumulator, pathResult PathResult) error {
		acc := accumulator.(*fiAccumulator)
		analysis := pathResult.(*FIAnalysisResult)
		if len(analysis.Rows) != len(acc.candidateDates) {
			return fmt.Errorf("FI evaluation returned an inconsistent candidate count.")
		}
		for index, row := range analysis.Rows {
			if row.Date != acc.candidateDates[index] {
				return fmt.Errorf("FI evaluation returned an inconsistent candidate schedule.")
			}
		}
		firstSuccessIndex := -1
		for index, outcome := range analysis.RunOutcomes {
			if outcome.CycleEstablished {
				firstSuccessIndex = index
				break
			}
		}
		if firstSuccessIndex >= 0 {
			for index := firstSuccessIndex; index < len(acc.cycleSuccessCounts); index++ {
				acc.cycleSuccessCounts[index]++
			}
			acc.successfulRunCount++
		}
		acc.runCount++
		return nil
	},
	Finalize: func(accumulator Accumulator) (types.JsonValue, error) {
		acc := accumulator.(*fiAccumulator)
		var selfSustainingDate *IsoDate
		var selfSustainingProbability *float64
		for index := 0; index < len(acc.candidateDates); index++ {
			probability := 0.0
			if acc.runCount > 0 {
				probability = float64(acc.cycleSuccessCounts[index]) / float64(acc.runCount)
			}
			if selfSustainingDate == nil && probability >= acc.requiredConfidence {
				date := acc.candidateDates[index]
				selfSustainingDate = &date
				selfSustainingProbability = &probability
			}
		}
		fiProbability := 0.0
		if acc.runCount > 0 {
			fiProbability = float64(acc.successfulRunCount) / float64(acc.runCount)
		}
		return &FIProbabilisticResult{
			FiCycleSuccessProbability: fiProbability,
			SelfSustainingDate:        selfSustainingDate,
			SelfSustainingProbability: selfSustainingProbability,
		}, nil
	},
	Status: func(deterministic PathResult, probabilistic types.JsonValue) types.EvaluationResultStatus {
		if probabilistic != nil {
			result, ok := probabilistic.(*FIProbabilisticResult)
			if !ok {
				return types.StatusNotSatisfied
			}
			if result.SelfSustainingDate != nil {
				return types.StatusSatisfied
			}
			return types.StatusNotSatisfied
		}
		if deterministic != nil {
			analysis, ok := deterministic.(*FIAnalysisResult)
			if !ok {
				return types.StatusNotSatisfied
			}
			if analysis.Milestones.FirstSelfSustainingDate != nil {
				return types.StatusSatisfied
			}
		}
		return types.StatusNotSatisfied
	},
}
