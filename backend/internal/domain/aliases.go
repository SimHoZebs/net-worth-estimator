package domain

import "github.com/simhozebs/net-worth-estimator/backend/internal/types"

// IsoDate is an alias for types.IsoDate.
type IsoDate = types.IsoDate

// Evaluation result wire shapes live in types so the OpenAPI table codec
// can reference them per kind; domain code keeps using the short names.
type (
	ReachedDatePathResult                     = types.ReachedDatePathResult
	ReachedDateProbabilisticResult            = types.ReachedDateProbabilisticResult
	CycleFulfillmentPathResult                = types.CycleFulfillmentPathResult
	CycleFulfillmentProbabilisticResult       = types.CycleFulfillmentProbabilisticResult
	TransactionFulfillmentPathResult          = types.TransactionFulfillmentPathResult
	TransactionFulfillmentProbabilisticResult = types.TransactionFulfillmentProbabilisticResult
	FIRow                                     = types.FIRow
	FIAssetContribution                       = types.FIAssetContribution
	FIMilestones                              = types.FIMilestones
	FIRunOutcome                              = types.FIRunOutcome
	FIWithdrawalSummary                       = types.FIWithdrawalSummary
	FIAnalysisResult                          = types.FIAnalysisResult
	FIProbabilisticResult                     = types.FIProbabilisticResult
)
