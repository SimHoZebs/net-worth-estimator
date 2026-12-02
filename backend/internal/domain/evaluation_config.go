package domain

import (
	"fmt"
	"math"
	"strings"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Evaluation configuration parsing and normalization. Each evaluator has one
// parser that checks the raw shape and extracts the typed value in the same
// pass, so model validation and runtime parsing cannot disagree on diagnostics.

func finiteNonNegative(value, fallback float64) float64 {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return fallback
	}
	return math.Max(0, value)
}

// NormalizeFIPlan normalizes source selection, rates, confidence, and evaluation
// years for financial-independence evaluation.
func NormalizeFIPlan(plan types.FIPlan) types.FIPlan {
	sources := make([]types.FISource, len(plan.Sources))
	for i, source := range plan.Sources {
		if source.Type == "cashflow" {
			sources[i] = source
			continue
		}
		if source.WithdrawalRateOverride != nil {
			clamped := math.Min(1, finiteNonNegative(*source.WithdrawalRateOverride, 0))
			source.WithdrawalRateOverride = &clamped
		}
		sources[i] = source
	}
	spendableIncomeIDs := map[string]bool{}
	for _, source := range sources {
		if source.Type == "cashflow" && source.Included {
			spendableIncomeIDs[source.TransactionID] = true
		}
	}
	basis := types.ExpenseBasisFIDateDollars
	if plan.AnnualExpenseTargetBasis == types.ExpenseBasisProjectionStart {
		basis = types.ExpenseBasisProjectionStart
	}
	evaluationYears := int(math.Floor(finiteNonNegative(float64(plan.EvaluationYears), 1)))
	if evaluationYears < 1 {
		evaluationYears = 1
	}
	requiredConfidence := math.Min(1, math.Max(0.01, finiteNonNegative(plan.RequiredConfidence, 1)))
	continuing := []string{}
	seenContinuing := map[string]bool{}
	for _, id := range plan.ContinuingTransactionIDs {
		if seenContinuing[id] || spendableIncomeIDs[id] {
			continue
		}
		seenContinuing[id] = true
		continuing = append(continuing, id)
	}
	return types.FIPlan{
		MinimumNetWorth:          finiteNonNegative(plan.MinimumNetWorth, 0),
		AnnualExpenseTarget:      finiteNonNegative(plan.AnnualExpenseTarget, 0),
		AnnualExpenseTargetBasis: basis,
		AnnualExpenseGrowthRate:  finiteNonNegative(plan.AnnualExpenseGrowthRate, 0),
		WithdrawalRate:           math.Min(1, finiteNonNegative(plan.WithdrawalRate, 0)),
		EvaluationYears:          evaluationYears,
		RequiredConfidence:       requiredConfidence,
		Sources:                  sources,
		ContinuingTransactionIDs: continuing,
		PrincipalPolicy:          normalizePrincipalPolicy(plan.PrincipalPolicy),
	}
}

func normalizePrincipalPolicy(policy types.FIPrincipalPolicy) types.FIPrincipalPolicy {
	switch policy {
	case types.PrincipalPreserveNominal:
		return types.PrincipalPreserveNominal
	case types.PrincipalPreserveReal:
		return types.PrincipalPreserveReal
	default:
		return types.PrincipalAllowDrawdown
	}
}

// configReader is the single shape reader for untyped evaluation configs.
// Every Parse*Config delegates primitive shape reading to it so the parsers
// cannot disagree on what counts as an object, number, string, or string
// array. Diagnostics stay at the call sites, which own their messages.
type configReader struct {
	obj map[string]any
}

// readConfigObject reports whether config is a JSON object for shape reading.
func readConfigObject(config any) (configReader, bool) {
	obj, ok := config.(map[string]any)
	return configReader{obj: obj}, ok
}

func (r configReader) has(key string) bool {
	_, ok := r.obj[key]
	return ok
}

func (r configReader) len() int {
	return len(r.obj)
}

func (r configReader) number(key string) (float64, bool) {
	value, ok := r.obj[key].(float64)
	if !ok || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, false
	}
	return value, true
}

func (r configReader) str(key string) (string, bool) {
	value, ok := r.obj[key].(string)
	if !ok {
		return "", false
	}
	return value, true
}

func (r configReader) strs(key string) ([]string, bool) {
	raw, ok := r.obj[key]
	if !ok {
		return nil, false
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		s, ok := item.(string)
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

func (r configReader) boolean(key string) (bool, bool) {
	value, ok := r.obj[key].(bool)
	return value, ok
}

func (r configReader) list(key string) ([]any, bool) {
	raw, ok := r.obj[key]
	if !ok {
		return nil, false
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, false
	}
	return list, true
}

func (r configReader) reader(key string) (configReader, bool) {
	raw, ok := r.obj[key]
	if !ok {
		return configReader{}, false
	}
	return readConfigObject(raw)
}

func invalidFIConfig() error { return fmt.Errorf("Financial independence configuration is invalid.") }

// ParseFIPlan validates raw FI config JSON and returns the normalized plan.
// Shape checks and extraction share one pass; the diagnostics are the same
// ones model validation and the evaluation runtime have always reported.
func ParseFIPlan(config any) (types.FIPlan, error) {
	obj, ok := readConfigObject(config)
	if !ok {
		return types.FIPlan{}, invalidFIConfig()
	}
	sourcesRaw, ok := obj.list("sources")
	if !ok {
		return types.FIPlan{}, invalidFIConfig()
	}
	plan := types.FIPlan{}
	for _, sourceRaw := range sourcesRaw {
		source, ok := readConfigObject(sourceRaw)
		if !ok {
			return types.FIPlan{}, invalidFIConfig()
		}
		included, ok := source.boolean("included")
		if !ok {
			return types.FIPlan{}, invalidFIConfig()
		}
		fiSource := types.FISource{Included: included}
		sourceType, _ := source.str("type")
		switch sourceType {
		case "cashflow":
			transactionID, ok := source.str("transactionId")
			if !ok || source.len() > 3 {
				return types.FIPlan{}, invalidFIConfig()
			}
			fiSource.Type = "cashflow"
			fiSource.TransactionID = transactionID
		case "asset":
			accountID, ok := source.str("accountId")
			if !ok {
				return types.FIPlan{}, invalidFIConfig()
			}
			if source.has("withdrawalRateOverride") {
				num, ok := source.number("withdrawalRateOverride")
				if !ok {
					return types.FIPlan{}, invalidFIConfig()
				}
				fiSource.WithdrawalRateOverride = &num
			}
			if source.len() > 4 {
				return types.FIPlan{}, invalidFIConfig()
			}
			fiSource.Type = "asset"
			fiSource.AccountID = accountID
		default:
			return types.FIPlan{}, invalidFIConfig()
		}
		plan.Sources = append(plan.Sources, fiSource)
	}
	ids, ok := obj.strs("continuingTransactionIds")
	if !ok {
		return types.FIPlan{}, invalidFIConfig()
	}
	plan.ContinuingTransactionIDs = ids
	if !obj.has("principalPolicy") {
		return types.FIPlan{}, invalidFIConfig()
	}
	policyString, ok := obj.str("principalPolicy")
	if !ok {
		return types.FIPlan{}, invalidFIConfig()
	}
	switch policyString {
	case string(types.PrincipalPreserveNominal):
		plan.PrincipalPolicy = types.PrincipalPreserveNominal
	case string(types.PrincipalPreserveReal):
		plan.PrincipalPolicy = types.PrincipalPreserveReal
	case string(types.PrincipalAllowDrawdown):
		plan.PrincipalPolicy = types.PrincipalAllowDrawdown
	default:
		return types.FIPlan{}, invalidFIConfig()
	}
	if obj.has("annualExpenseTargetBasis") {
		basis, ok := obj.str("annualExpenseTargetBasis")
		if !ok {
			return types.FIPlan{}, invalidFIConfig()
		}
		switch basis {
		case string(types.ExpenseBasisProjectionStart):
			plan.AnnualExpenseTargetBasis = types.ExpenseBasisProjectionStart
		case string(types.ExpenseBasisFIDateDollars):
			plan.AnnualExpenseTargetBasis = types.ExpenseBasisFIDateDollars
		default:
			return types.FIPlan{}, invalidFIConfig()
		}
	} else {
		plan.AnnualExpenseTargetBasis = types.ExpenseBasisFIDateDollars
	}
	numericKeys := []string{
		"minimumNetWorth",
		"annualExpenseTarget",
		"annualExpenseGrowthRate",
		"withdrawalRate",
		"evaluationYears",
		"requiredConfidence",
	}
	for _, key := range numericKeys {
		if _, ok := obj.number(key); !ok {
			return types.FIPlan{}, fmt.Errorf("Financial independence %s must be a finite number.", key)
		}
	}
	plan.MinimumNetWorth, _ = obj.number("minimumNetWorth")
	plan.AnnualExpenseTarget, _ = obj.number("annualExpenseTarget")
	plan.AnnualExpenseGrowthRate, _ = obj.number("annualExpenseGrowthRate")
	plan.WithdrawalRate, _ = obj.number("withdrawalRate")
	evaluationYears, _ := obj.number("evaluationYears")
	plan.EvaluationYears = int(evaluationYears)
	plan.RequiredConfidence, _ = obj.number("requiredConfidence")
	return NormalizeFIPlan(plan), nil
}

// ParseThresholdConfig validates net worth threshold config JSON and returns
// the typed config.
func ParseThresholdConfig(config any) (types.NetWorthThresholdConfig, error) {
	var parsed types.NetWorthThresholdConfig
	obj, ok := readConfigObject(config)
	if !ok {
		return parsed, fmt.Errorf("Net worth threshold target must be a finite number.")
	}
	target, ok := obj.number("target")
	if !ok {
		return parsed, fmt.Errorf("Net worth threshold target must be a finite number.")
	}
	parsed.Target = target
	return parsed, nil
}

// ParseAccountBalanceConfig validates account balance config JSON and returns
// the typed config. The account reference is checked against the model by the
// model validator; this checks the config's own shape.
func ParseAccountBalanceConfig(config any) (types.AccountBalanceConfig, error) {
	var parsed types.AccountBalanceConfig
	obj, ok := readConfigObject(config)
	if !ok {
		return parsed, fmt.Errorf("Account balance target must be an object.")
	}
	accountID, ok := obj.str("accountId")
	if !ok || accountID == "" {
		return parsed, fmt.Errorf("Account balance evaluation must name an account.")
	}
	target, ok := obj.number("target")
	if !ok {
		return parsed, fmt.Errorf("Account balance target must be a finite number.")
	}
	parsed.AccountID = accountID
	parsed.Target = target
	return parsed, nil
}

// ParseFulfillmentConfig validates transaction fulfillment config JSON and
// returns the typed config, de-duplicating IDs while preserving order. A null
// or absent transactionIds list stays empty rather than becoming a list.
func ParseFulfillmentConfig(config any) (types.TransactionFulfillmentConfig, error) {
	var parsed types.TransactionFulfillmentConfig
	obj, ok := readConfigObject(config)
	if !ok {
		return parsed, fmt.Errorf("Transaction fulfillment configuration must be an object.")
	}
	if !obj.has("transactionIds") || obj.obj["transactionIds"] == nil {
		return parsed, nil
	}
	list, ok := obj.list("transactionIds")
	if !ok {
		return parsed, fmt.Errorf("Transaction fulfillment transactionIds must be null or an array of IDs.")
	}
	seen := map[string]bool{}
	for _, item := range list {
		id, ok := item.(string)
		if !ok || strings.TrimSpace(id) == "" {
			return parsed, fmt.Errorf("Transaction fulfillment transactionIds must be null or an array of IDs.")
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		parsed.TransactionIDs = append(parsed.TransactionIDs, id)
	}
	return parsed, nil
}

// ParseCycleFulfillmentConfig validates card cycle budget config JSON and
// returns the typed config, de-duplicating IDs while preserving order. Account
// references are checked against the model by the model validator.
func ParseCycleFulfillmentConfig(config any) (types.CycleFulfillmentConfig, error) {
	var parsed types.CycleFulfillmentConfig
	obj, ok := readConfigObject(config)
	if !ok {
		return parsed, fmt.Errorf("Cycle fulfillment configuration must be an object.")
	}
	ids, ok := obj.strs("accountIds")
	if !ok || len(ids) == 0 {
		return parsed, fmt.Errorf("Cycle fulfillment must list at least one account.")
	}
	for _, id := range ids {
		if strings.TrimSpace(id) == "" {
			return parsed, fmt.Errorf("Cycle fulfillment must list at least one account.")
		}
	}
	if !obj.has("statementDay") {
		return parsed, fmt.Errorf("Cycle fulfillment statementDay must be an integer between 1 and 28.")
	}
	day, ok := obj.number("statementDay")
	if !ok || day != math.Trunc(day) || day < 1 || day > 28 {
		return parsed, fmt.Errorf("Cycle fulfillment statementDay must be an integer between 1 and 28.")
	}
	budget, ok := obj.number("budget")
	if !ok || budget < 0 {
		return parsed, fmt.Errorf("Cycle fulfillment budget must be a finite number at or above zero.")
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		parsed.AccountIDs = append(parsed.AccountIDs, id)
	}
	parsed.StatementDay = int(day)
	parsed.Budget = budget
	return parsed, nil
}
