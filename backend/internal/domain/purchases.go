package domain

import (
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Planned purchases are standalone model data; they play no part in
// projection. These helpers remain for what-if candidate simulation over
// established payments only.

// purchasesCandidateRequest rebuilds the candidate simulation request from
// the prepared base path. Recorded history is already applied through the
// cut instant, so candidates always include start-day events and rely on
// the shared HistoryCutInstant to skip occurrences already applied.
func purchasesCandidateRequest(path *types.ProjectionPath, sample *types.MonteCarloSample) types.SimulationRequest {
	model := path.EffectiveModel
	var latestHistorical *types.ProjectionRow
	for index := range path.Rows {
		row := &path.Rows[index]
		if !row.IsHistorical {
			break
		}
		latestHistorical = row
	}
	includeStartDateEvents := true
	return types.SimulationRequest{
		Model: types.SimulationInputs{
			Accounts:     model.Accounts,
			Transactions: model.Transactions,
			Schedules:    model.Schedules,
			PaymentTerms: model.PaymentTerms,
		},
		InitialState: CloneSimulationState(SimulationState{
			Balances:                         balancesAt(latestHistorical, model.Accounts),
			LatestRealizedTransactionAmounts: path.ProjectionStartTransactionState.LatestRealizedTransactionAmounts,
			LatestRealizedTransactionDates:   path.ProjectionStartTransactionState.LatestRealizedTransactionDates,
			RealizedTransactionAmountsByYear: path.ProjectionStartTransactionState.RealizedTransactionAmountsByYear,
		}),
		StartDate:              path.ProjectionStartDate,
		EndDate:                path.ProjectionEndDate,
		IncludeStartDateEvents: includeStartDateEvents,
		MonteCarloSample:       sample,
		HistoryCutInstant:      path.HistoryCutInstant,
	}
}

func simulationPath(run *types.SimulationRun) *types.ProjectionPath {
	return BuildStochasticSamplePath(&types.PreparedProjection{
		EffectiveModel: types.FinancialModel{
			Accounts:     run.Request.Model.Accounts,
			Transactions: run.Request.Model.Transactions,
			Schedules:    run.Request.Model.Schedules,
			PaymentTerms: run.Request.Model.PaymentTerms,
		},
	}, run)
}
