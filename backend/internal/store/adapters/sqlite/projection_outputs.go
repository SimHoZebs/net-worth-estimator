package sqlite

import (
	"encoding/json"
	"fmt"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Evaluation outputs are stored as one user-scoped table. The two JSON
// columns hold the final wire payloads the domain already produced, so a
// read serves them without re-encoding. The typed Save*/List* helpers below
// remain for the stochastic snapshot writer; they bridge the same table to
// the legacy typed shape without adding another storage format.

const evaluationOutputColumns = `projection_state_id, kind, instance_id, position, name, status, diagnostics_json, built_revision, deterministic_json, probabilistic_json`

func jsonText(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "{}"
	}
	return string(encoded)
}

func orJSONObject(value string) string {
	if value == "" {
		return "{}"
	}
	return value
}

func orJSONArray(value string) string {
	if value == "" {
		return "[]"
	}
	return value
}

func jsonMap(raw string) map[string]any {
	if raw == "" {
		return nil
	}
	var object map[string]any
	if err := json.Unmarshal([]byte(raw), &object); err != nil {
		return nil
	}
	return object
}

func mapFloat(object map[string]any, key string) *float64 {
	value, ok := object[key].(float64)
	if !ok {
		return nil
	}
	return &value
}

func mapInt(object map[string]any, key string) *int {
	value, ok := object[key].(float64)
	if !ok {
		return nil
	}
	integer := int(value)
	return &integer
}

func mapBool(object map[string]any, key string) *bool {
	value, ok := object[key].(bool)
	if !ok {
		return nil
	}
	return &value
}

func mapString(object map[string]any, key string) *string {
	value, ok := object[key].(string)
	if !ok {
		return nil
	}
	return &value
}

func mapBands(object map[string]any, key string) types.PercentileBands {
	var bands types.PercentileBands
	value, ok := object[key]
	if !ok {
		return bands
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return bands
	}
	_ = json.Unmarshal(encoded, &bands)
	return bands
}

func mapRawJSON(object map[string]any, key string) string {
	value, ok := object[key]
	if !ok {
		return "[]"
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return "[]"
	}
	return string(encoded)
}

func nullableValue[T any](value *T) any {
	if value == nil {
		return nil
	}
	return *value
}

// saveEvaluationOutputs replaces every output for one state and kind with the
// caller's verbatim JSON payloads.
func (s *sqliteStore) SaveEvaluationOutputs(stateID, kind string, outputs []types.EvaluationOutput, builtRevision int64) error {
	return saveEvaluationOutputs(s.db, stateID, kind, outputs, builtRevision)
}

func saveEvaluationOutputs(db projectionExecer, stateID, kind string, outputs []types.EvaluationOutput, builtRevision int64) error {
	if err := clearEvaluationOutputs(db, stateID, kind); err != nil {
		return err
	}
	return insertEvaluationOutputs(db, stateID, kind, outputs, builtRevision)
}

func insertEvaluationOutputs(db projectionExecer, stateID, kind string, outputs []types.EvaluationOutput, builtRevision int64) error {
	for _, output := range outputs {
		if _, err := db.Exec(`INSERT INTO evaluation_outputs (`+evaluationOutputColumns+`, user_id)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, :user_id)`,
			stateID, kind, output.InstanceID, output.Position, output.Name, output.Status,
			orJSONArray(output.DiagnosticsJSON), builtRevision, output.DeterministicJSON, output.ProbabilisticJSON); err != nil {
			return fmt.Errorf("save evaluation output: %w", err)
		}
	}
	return nil
}

// ListEvaluationOutputs returns stored outputs in instance order. Payloads
// are returned exactly as stored.
func (s *sqliteStore) ListEvaluationOutputs(stateID, kind string) ([]types.EvaluationOutput, error) {
	return listEvaluationOutputs(s.db, stateID, kind)
}

func listEvaluationOutputs(db projectionQueryer, stateID, kind string) ([]types.EvaluationOutput, error) {
	out := []types.EvaluationOutput{}
	rows, err := db.Query(`SELECT `+evaluationOutputColumns+` FROM evaluation_outputs WHERE projection_state_id = ? AND kind = ? AND user_id = :user_id ORDER BY position, instance_id`, stateID, kind)
	if err != nil {
		return nil, fmt.Errorf("list evaluation outputs: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var output types.EvaluationOutput
		if err := rows.Scan(&output.StateID, &output.Kind, &output.InstanceID, &output.Position, &output.Name,
			&output.Status, &output.DiagnosticsJSON, &output.BuiltRevision, &output.DeterministicJSON, &output.ProbabilisticJSON); err != nil {
			return nil, fmt.Errorf("scan evaluation output: %w", err)
		}
		out = append(out, output)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate evaluation outputs: %w", err)
	}
	return out, nil
}

func outputBase(output types.EvaluationOutput) types.EvaluationOutputBase {
	return types.EvaluationOutputBase{
		StateID: output.StateID, Kind: output.Kind, InstanceID: output.InstanceID,
		Name: output.Name, Position: output.Position, Status: output.Status,
		DiagnosticsJSON: orJSONArray(output.DiagnosticsJSON), BuiltRevision: output.BuiltRevision,
		HasDeterministic: output.DeterministicJSON != "", HasProbabilistic: output.ProbabilisticJSON != "",
		DeterministicJSON: output.DeterministicJSON, ProbabilisticJSON: output.ProbabilisticJSON,
	}
}

func storedOutput(base types.EvaluationOutputBase, deterministicJSON, probabilisticJSON string) types.EvaluationOutput {
	return types.EvaluationOutput{
		StateID: base.StateID, Kind: base.Kind, InstanceID: base.InstanceID,
		Position: base.Position, Name: base.Name, Status: base.Status,
		DiagnosticsJSON: orJSONArray(base.DiagnosticsJSON), BuiltRevision: base.BuiltRevision,
		DeterministicJSON: deterministicJSON, ProbabilisticJSON: probabilisticJSON,
	}
}

func reachedDatePayload(base types.EvaluationOutputBase, reached *bool, first *string) string {
	if base.DeterministicJSON != "" {
		return base.DeterministicJSON
	}
	if !base.HasDeterministic {
		return ""
	}
	return jsonText(map[string]any{
		"reached":          nullableValue(reached),
		"firstReachedDate": nullableValue(first),
	})
}

func probabilityPayload(base types.EvaluationOutputBase, probability *float64, p10, median, p90 *string) string {
	if base.ProbabilisticJSON != "" {
		return base.ProbabilisticJSON
	}
	if !base.HasProbabilistic {
		return ""
	}
	return jsonText(map[string]any{
		"probability":       nullableValue(probability),
		"p10ReachedDate":    nullableValue(p10),
		"medianReachedDate": nullableValue(median),
		"p90ReachedDate":    nullableValue(p90),
	})
}

func fillReachedDate(output *types.EvaluationOutputBase, deterministic bool) (reached *bool, first *string) {
	if deterministic {
		object := jsonMap(output.DeterministicJSON)
		reached = mapBool(object, "reached")
		first = mapString(object, "firstReachedDate")
	}
	return reached, first
}

func fillProbability(output *types.EvaluationOutputBase) (*float64, *string, *string, *string) {
	object := jsonMap(output.ProbabilisticJSON)
	return mapFloat(object, "probability"), mapString(object, "p10ReachedDate"),
		mapString(object, "medianReachedDate"), mapString(object, "p90ReachedDate")
}

// The typed helpers below keep the legacy StochasticEvaluationOutputs bridge
// writing into the same single table. They never define another format.

func saveReachedOutputs(db projectionExecer, stateID, kind string, outputs []types.EvaluationOutputBase,
	reached func(int) *bool, first func(int) *string, probability func(int) *float64,
	p10, median, p90 func(int) *string, builtRevision int64) error {
	stored := make([]types.EvaluationOutput, 0, len(outputs))
	for index, base := range outputs {
		stored = append(stored, storedOutput(base,
			reachedDatePayload(base, reached(index), first(index)),
			probabilityPayload(base, probability(index), p10(index), median(index), p90(index))))
	}
	return insertEvaluationOutputs(db, stateID, kind, stored, builtRevision)
}

func saveNetWorthThresholdOutputs(db projectionExecer, stateID, kind string, outputs []types.NetWorthThresholdOutput, builtRevision int64) error {
	bases := make([]types.EvaluationOutputBase, len(outputs))
	for index, output := range outputs {
		bases[index] = output.EvaluationOutputBase
	}
	return saveReachedOutputs(db, stateID, kind, bases,
		func(i int) *bool { return outputs[i].Reached },
		func(i int) *string { return outputs[i].FirstReachedDate },
		func(i int) *float64 { return outputs[i].ProbProbability },
		func(i int) *string { return outputs[i].ProbP10Date },
		func(i int) *string { return outputs[i].ProbMedianDate },
		func(i int) *string { return outputs[i].ProbP90Date }, builtRevision)
}

func listNetWorthThresholdOutputs(db projectionQueryer, stateID, kind string) ([]types.NetWorthThresholdOutput, error) {
	rows, err := listEvaluationOutputs(db, stateID, kind)
	if err != nil {
		return nil, err
	}
	out := make([]types.NetWorthThresholdOutput, 0, len(rows))
	for _, row := range rows {
		base := outputBase(row)
		var output types.NetWorthThresholdOutput
		output.EvaluationOutputBase = base
		output.Reached, output.FirstReachedDate = fillReachedDate(&base, base.HasDeterministic)
		output.ProbProbability, output.ProbP10Date, output.ProbMedianDate, output.ProbP90Date = fillProbability(&base)
		out = append(out, output)
	}
	return out, nil
}

func saveAccountBalanceOutputs(db projectionExecer, stateID, kind string, outputs []types.AccountBalanceOutput, builtRevision int64) error {
	bases := make([]types.EvaluationOutputBase, len(outputs))
	for index, output := range outputs {
		bases[index] = output.EvaluationOutputBase
	}
	return saveReachedOutputs(db, stateID, kind, bases,
		func(i int) *bool { return outputs[i].Reached },
		func(i int) *string { return outputs[i].FirstReachedDate },
		func(i int) *float64 { return outputs[i].ProbProbability },
		func(i int) *string { return outputs[i].ProbP10Date },
		func(i int) *string { return outputs[i].ProbMedianDate },
		func(i int) *string { return outputs[i].ProbP90Date }, builtRevision)
}

func listAccountBalanceOutputs(db projectionQueryer, stateID, kind string) ([]types.AccountBalanceOutput, error) {
	rows, err := listEvaluationOutputs(db, stateID, kind)
	if err != nil {
		return nil, err
	}
	out := make([]types.AccountBalanceOutput, 0, len(rows))
	for _, row := range rows {
		base := outputBase(row)
		var output types.AccountBalanceOutput
		output.EvaluationOutputBase = base
		output.Reached, output.FirstReachedDate = fillReachedDate(&base, base.HasDeterministic)
		output.ProbProbability, output.ProbP10Date, output.ProbMedianDate, output.ProbP90Date = fillProbability(&base)
		out = append(out, output)
	}
	return out, nil
}

func saveTransactionFulfillmentOutputs(db projectionExecer, stateID, kind string, outputs []types.TransactionFulfillmentOutput, builtRevision int64) error {
	stored := make([]types.EvaluationOutput, 0, len(outputs))
	for _, output := range outputs {
		base := output.EvaluationOutputBase
		deterministic := base.DeterministicJSON
		if deterministic == "" && base.HasDeterministic {
			deterministic = jsonText(map[string]any{
				"requestedAmount":          nullableValue(output.RequestedAmount),
				"realizedAmount":           nullableValue(output.RealizedAmount),
				"destinationLimitedAmount": 0.0,
				"unfulfilledAmount":        nullableValue(output.UnfulfilledAmount),
				"completionRate":           nullableValue(output.CompletionRate),
				"firstUnderfulfilledDate":  nullableValue(output.FirstUnderfulfilledDate),
			})
		}
		probabilistic := base.ProbabilisticJSON
		if probabilistic == "" && base.HasProbabilistic {
			probabilistic = jsonText(map[string]any{
				"runCount":                   nullableValue(output.ProbRunCount),
				"fulfilledRunCount":          nullableValue(output.ProbFulfilledCount),
				"fullFulfillmentProbability": nullableValue(output.ProbFullProbability),
				"unfulfilledAmountPercentiles": types.PercentileBands{
					P10: nullableFloat(output.ProbUnfulfilledP10), P25: nullableFloat(output.ProbUnfulfilledP25),
					P50: nullableFloat(output.ProbUnfulfilledP50), P75: nullableFloat(output.ProbUnfulfilledP75),
					P90: nullableFloat(output.ProbUnfulfilledP90),
				},
			})
		}
		stored = append(stored, storedOutput(base, deterministic, probabilistic))
	}
	return insertEvaluationOutputs(db, stateID, kind, stored, builtRevision)
}

func nullableFloat(value *float64) float64 {
	if value == nil {
		return 0
	}
	return *value
}

func listTransactionFulfillmentOutputs(db projectionQueryer, stateID, kind string) ([]types.TransactionFulfillmentOutput, error) {
	rows, err := listEvaluationOutputs(db, stateID, kind)
	if err != nil {
		return nil, err
	}
	out := make([]types.TransactionFulfillmentOutput, 0, len(rows))
	for _, row := range rows {
		base := outputBase(row)
		var output types.TransactionFulfillmentOutput
		output.EvaluationOutputBase = base
		if base.HasDeterministic {
			object := jsonMap(base.DeterministicJSON)
			output.RequestedAmount = mapFloat(object, "requestedAmount")
			output.RealizedAmount = mapFloat(object, "realizedAmount")
			output.UnfulfilledAmount = mapFloat(object, "unfulfilledAmount")
			output.CompletionRate = mapFloat(object, "completionRate")
			output.FirstUnderfulfilledDate = mapString(object, "firstUnderfulfilledDate")
		}
		if base.HasProbabilistic {
			object := jsonMap(base.ProbabilisticJSON)
			output.ProbRunCount = mapInt(object, "runCount")
			output.ProbFulfilledCount = mapInt(object, "fulfilledRunCount")
			output.ProbFullProbability = mapFloat(object, "fullFulfillmentProbability")
			bands := mapBands(object, "unfulfilledAmountPercentiles")
			output.ProbUnfulfilledP10 = &bands.P10
			output.ProbUnfulfilledP25 = &bands.P25
			output.ProbUnfulfilledP50 = &bands.P50
			output.ProbUnfulfilledP75 = &bands.P75
			output.ProbUnfulfilledP90 = &bands.P90
		}
		out = append(out, output)
	}
	return out, nil
}

func saveCycleFulfillmentOutputs(db projectionExecer, stateID, kind string, outputs []types.CycleFulfillmentOutput, builtRevision int64) error {
	stored := make([]types.EvaluationOutput, 0, len(outputs))
	for _, output := range outputs {
		base := output.EvaluationOutputBase
		deterministic := base.DeterministicJSON
		if deterministic == "" && base.HasDeterministic {
			deterministic = jsonText(map[string]any{
				"accountIds":   json.RawMessage(orJSONArray(output.AccountIDsJSON)),
				"statementDay": nullableValue(output.StatementDay), "budget": nullableValue(output.Budget),
				"cycleStart": nullableValue(output.CycleStart), "cycleEnd": nullableValue(output.CycleEnd),
				"windowStart": nullableValue(output.WindowStart), "daysTotal": nullableValue(output.DaysTotal),
				"daysLeft": nullableValue(output.DaysLeft), "recordedSpend": nullableValue(output.RecordedSpend),
				"scheduledSpend": nullableValue(output.ScheduledSpend), "spent": nullableValue(output.Spent),
				"remaining": nullableValue(output.Remaining), "withinBudget": nullableValue(output.WithinBudget),
				"shortfall": nullableValue(output.Shortfall),
			})
		}
		probabilistic := base.ProbabilisticJSON
		if probabilistic == "" && base.HasProbabilistic {
			probabilistic = jsonText(map[string]any{
				"runCount":                nullableValue(output.ProbRunCount),
				"withinBudgetRunCount":    nullableValue(output.ProbWithinCount),
				"withinBudgetProbability": nullableValue(output.ProbWithinProbability),
				"spentPercentiles": types.PercentileBands{
					P10: nullableFloat(output.ProbSpentP10), P25: nullableFloat(output.ProbSpentP25),
					P50: nullableFloat(output.ProbSpentP50), P75: nullableFloat(output.ProbSpentP75),
					P90: nullableFloat(output.ProbSpentP90),
				},
			})
		}
		stored = append(stored, storedOutput(base, deterministic, probabilistic))
	}
	return insertEvaluationOutputs(db, stateID, kind, stored, builtRevision)
}

func listCycleFulfillmentOutputs(db projectionQueryer, stateID, kind string) ([]types.CycleFulfillmentOutput, error) {
	rows, err := listEvaluationOutputs(db, stateID, kind)
	if err != nil {
		return nil, err
	}
	out := make([]types.CycleFulfillmentOutput, 0, len(rows))
	for _, row := range rows {
		base := outputBase(row)
		var output types.CycleFulfillmentOutput
		output.EvaluationOutputBase = base
		if base.HasDeterministic {
			object := jsonMap(base.DeterministicJSON)
			output.AccountIDsJSON = mapRawJSON(object, "accountIds")
			output.StatementDay = mapInt(object, "statementDay")
			output.Budget = mapFloat(object, "budget")
			output.CycleStart = mapString(object, "cycleStart")
			output.CycleEnd = mapString(object, "cycleEnd")
			output.WindowStart = mapString(object, "windowStart")
			output.DaysTotal = mapInt(object, "daysTotal")
			output.DaysLeft = mapInt(object, "daysLeft")
			output.RecordedSpend = mapFloat(object, "recordedSpend")
			output.ScheduledSpend = mapFloat(object, "scheduledSpend")
			output.Spent = mapFloat(object, "spent")
			output.Remaining = mapFloat(object, "remaining")
			output.WithinBudget = mapBool(object, "withinBudget")
			output.Shortfall = mapFloat(object, "shortfall")
		}
		if base.HasProbabilistic {
			object := jsonMap(base.ProbabilisticJSON)
			output.ProbRunCount = mapInt(object, "runCount")
			output.ProbWithinCount = mapInt(object, "withinBudgetRunCount")
			output.ProbWithinProbability = mapFloat(object, "withinBudgetProbability")
			bands := mapBands(object, "spentPercentiles")
			output.ProbSpentP10 = &bands.P10
			output.ProbSpentP25 = &bands.P25
			output.ProbSpentP50 = &bands.P50
			output.ProbSpentP75 = &bands.P75
			output.ProbSpentP90 = &bands.P90
		}
		out = append(out, output)
	}
	return out, nil
}

func savePlannedPurchasesOutputs(db projectionExecer, stateID, kind string, outputs []types.PlannedPurchasesOutput, builtRevision int64) error {
	stored := make([]types.EvaluationOutput, 0, len(outputs))
	for _, output := range outputs {
		base := output.EvaluationOutputBase
		deterministic := base.DeterministicJSON
		if deterministic == "" && base.HasDeterministic {
			deterministic = jsonText(map[string]any{
				"purchases": json.RawMessage(orJSONArray(output.PurchasesJSON)),
				"allFunded": nullableValue(output.AllFunded), "firstReachedDate": nullableValue(output.FirstReachedDate),
			})
		}
		stored = append(stored, storedOutput(base, deterministic,
			probabilityPayload(base, output.ProbProbability, output.ProbP10Date, output.ProbMedianDate, output.ProbP90Date)))
	}
	return insertEvaluationOutputs(db, stateID, kind, stored, builtRevision)
}

func listPlannedPurchasesOutputs(db projectionQueryer, stateID, kind string) ([]types.PlannedPurchasesOutput, error) {
	rows, err := listEvaluationOutputs(db, stateID, kind)
	if err != nil {
		return nil, err
	}
	out := make([]types.PlannedPurchasesOutput, 0, len(rows))
	for _, row := range rows {
		base := outputBase(row)
		var output types.PlannedPurchasesOutput
		output.EvaluationOutputBase = base
		if base.HasDeterministic {
			object := jsonMap(base.DeterministicJSON)
			output.AllFunded = mapBool(object, "allFunded")
			output.FirstReachedDate = mapString(object, "firstReachedDate")
			output.PurchasesJSON = mapRawJSON(object, "purchases")
		}
		output.ProbProbability, output.ProbP10Date, output.ProbMedianDate, output.ProbP90Date = fillProbability(&base)
		out = append(out, output)
	}
	return out, nil
}

func saveFinancialIndependenceOutputs(db projectionExecer, stateID, kind string, outputs []types.FinancialIndependenceOutput, builtRevision int64) error {
	stored := make([]types.EvaluationOutput, 0, len(outputs))
	for _, output := range outputs {
		base := output.EvaluationOutputBase
		deterministic := base.DeterministicJSON
		if deterministic == "" && base.HasDeterministic {
			deterministic = orJSONObject(output.DetailJSON)
		}
		probabilistic := base.ProbabilisticJSON
		if probabilistic == "" && base.HasProbabilistic {
			probabilistic = jsonText(map[string]any{
				"fiCycleSuccessProbability": nullableValue(output.ProbSuccess),
				"medianCoverageDate":        nullableValue(output.ProbMedianDate),
				"selfSustainingDate":        nullableValue(output.ProbSelfSustainingDate),
				"selfSustainingProbability": nullableValue(output.ProbSelfSustainingProb),
			})
		}
		stored = append(stored, storedOutput(base, deterministic, probabilistic))
	}
	return insertEvaluationOutputs(db, stateID, kind, stored, builtRevision)
}

func listFinancialIndependenceOutputs(db projectionQueryer, stateID, kind string) ([]types.FinancialIndependenceOutput, error) {
	rows, err := listEvaluationOutputs(db, stateID, kind)
	if err != nil {
		return nil, err
	}
	out := make([]types.FinancialIndependenceOutput, 0, len(rows))
	for _, row := range rows {
		base := outputBase(row)
		var output types.FinancialIndependenceOutput
		output.EvaluationOutputBase = base
		if base.HasDeterministic {
			object := jsonMap(base.DeterministicJSON)
			output.FirstCoverageDate = mapString(object, "firstCoverageDate")
			output.FirstSelfSustainingDate = mapString(object, "firstSelfSustainingDate")
			output.DetailJSON = base.DeterministicJSON
		}
		if base.HasProbabilistic {
			object := jsonMap(base.ProbabilisticJSON)
			output.ProbSuccess = mapFloat(object, "fiCycleSuccessProbability")
			output.ProbMedianDate = mapString(object, "medianCoverageDate")
			output.ProbSelfSustainingDate = mapString(object, "selfSustainingDate")
			output.ProbSelfSustainingProb = mapFloat(object, "selfSustainingProbability")
		}
		out = append(out, output)
	}
	return out, nil
}

func saveWhatIfOutputs(db projectionExecer, stateID, kind string, outputs []types.WhatIfOutput, builtRevision int64) error {
	stored := make([]types.EvaluationOutput, 0, len(outputs))
	for _, output := range outputs {
		base := output.EvaluationOutputBase
		deterministic := base.DeterministicJSON
		if deterministic == "" && base.HasDeterministic {
			deterministic = jsonText(map[string]any{
				"finalNetWorth":        nullableValue(output.FinalNetWorth),
				"transactionCount":     nullableValue(output.TransactionCount),
				"firstUnfulfilledDate": nullableValue(output.FirstUnfulfilledDate),
				"allFunded":            nullableValue(output.AllFunded),
			})
		}
		probabilistic := base.ProbabilisticJSON
		if probabilistic == "" && base.HasProbabilistic {
			probabilistic = jsonText(map[string]any{
				"fullFundingProbability": nullableValue(output.ProbFullProbability),
				"sampleCount":            nullableValue(output.ProbSampleCount),
			})
		}
		stored = append(stored, storedOutput(base, deterministic, probabilistic))
	}
	return insertEvaluationOutputs(db, stateID, kind, stored, builtRevision)
}

func listWhatIfOutputs(db projectionQueryer, stateID, kind string) ([]types.WhatIfOutput, error) {
	rows, err := listEvaluationOutputs(db, stateID, kind)
	if err != nil {
		return nil, err
	}
	out := make([]types.WhatIfOutput, 0, len(rows))
	for _, row := range rows {
		base := outputBase(row)
		var output types.WhatIfOutput
		output.EvaluationOutputBase = base
		if base.HasDeterministic {
			object := jsonMap(base.DeterministicJSON)
			output.FinalNetWorth = mapFloat(object, "finalNetWorth")
			output.TransactionCount = mapInt(object, "transactionCount")
			output.FirstUnfulfilledDate = mapString(object, "firstUnfulfilledDate")
			output.AllFunded = mapBool(object, "allFunded")
		}
		if base.HasProbabilistic {
			object := jsonMap(base.ProbabilisticJSON)
			output.ProbFullProbability = mapFloat(object, "fullFundingProbability")
			output.ProbSampleCount = mapInt(object, "sampleCount")
		}
		out = append(out, output)
	}
	return out, nil
}
