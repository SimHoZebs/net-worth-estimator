package types

import "github.com/danielgtaylor/huma/v2"

// Typed deterministic and probabilistic evaluation result shapes. Each
// kind marshals these structs directly from their JSON tags; field order
// follows the alphabetical key order the previous hand-built maps produced
// so the wire bytes are unchanged by the serializer switch. The
// kind-keyed tables in evaluation_tables.go expose these types per kind
// in OpenAPI.

// ReachedDatePathResult is the deterministic result shape shared by every
// evaluation whose outcome is the first date a measure crossed a target.
type ReachedDatePathResult struct {
	FirstReachedDate *string `json:"firstReachedDate"`
	Reached          bool    `json:"reached"`
}

// ReachedDateProbabilisticResult aggregates first-reached dates over
// Monte Carlo runs.
type ReachedDateProbabilisticResult struct {
	MedianReachedDate *string `json:"medianReachedDate"`
	P10ReachedDate    *string `json:"p10ReachedDate"`
	P90ReachedDate    *string `json:"p90ReachedDate"`
	Probability       float64 `json:"probability"`
}

// CycleFulfillmentPathResult is the deterministic cycle fulfillment result.
type CycleFulfillmentPathResult struct {
	AccountIDs     []string `json:"accountIds"`
	Budget         float64  `json:"budget"`
	CycleEnd       IsoDate  `json:"cycleEnd"`
	CycleStart     IsoDate  `json:"cycleStart"`
	DaysLeft       int      `json:"daysLeft"`
	DaysTotal      int      `json:"daysTotal"`
	RecordedSpend  float64  `json:"recordedSpend"`
	Remaining      float64  `json:"remaining"`
	ScheduledSpend float64  `json:"scheduledSpend"`
	Shortfall      float64  `json:"shortfall"`
	Spent          float64  `json:"spent"`
	StatementDay   int      `json:"statementDay"`
	WindowStart    IsoDate  `json:"windowStart"`
	WithinBudget   bool     `json:"withinBudget"`
}

// CycleFulfillmentProbabilisticResult aggregates cycle spend over runs.
type CycleFulfillmentProbabilisticResult struct {
	RunCount                int             `json:"runCount"`
	SpentPercentiles        PercentileBands `json:"spentPercentiles"`
	WithinBudgetProbability float64         `json:"withinBudgetProbability"`
	WithinBudgetRunCount    int             `json:"withinBudgetRunCount"`
}

// TransactionFulfillmentPathResult is the deterministic transaction
// fulfillment result.
type TransactionFulfillmentPathResult struct {
	CompletionRate           float64  `json:"completionRate"`
	DestinationLimitedAmount float64  `json:"destinationLimitedAmount"`
	FirstUnderfulfilledDate  *IsoDate `json:"firstUnderfulfilledDate"`
	RealizedAmount           float64  `json:"realizedAmount"`
	RequestedAmount          float64  `json:"requestedAmount"`
	UnfulfilledAmount        float64  `json:"unfulfilledAmount"`
}

// TransactionFulfillmentProbabilisticResult aggregates fulfillment
// shortfall over runs.
type TransactionFulfillmentProbabilisticResult struct {
	FulfilledRunCount            int             `json:"fulfilledRunCount"`
	FullFulfillmentProbability   float64         `json:"fullFulfillmentProbability"`
	RunCount                     int             `json:"runCount"`
	UnfulfilledAmountPercentiles PercentileBands `json:"unfulfilledAmountPercentiles"`
}

// FIFirstShortfall is the first withdrawal shortfall evidence.
type FIFirstShortfall struct {
	Constraints       []string `json:"constraints"`
	Date              IsoDate  `json:"date"`
	RealizedAmount    float64  `json:"realizedAmount"`
	RelatedAccountIDs []string `json:"relatedAccountIds"`
	RequestedAmount   float64  `json:"requestedAmount"`
	ShortfallAmount   float64  `json:"shortfallAmount"`
}

// FIWithdrawalSummary is the wire shape for withdrawal results.
type FIWithdrawalSummary struct {
	FirstShortfall     *FIFirstShortfall `json:"firstShortfall"`
	FirstShortfallDate *IsoDate          `json:"firstShortfallDate"`
	RealizedAmount     float64           `json:"realizedAmount"`
	RequestedAmount    float64           `json:"requestedAmount"`
	ShortfallAmount    float64           `json:"shortfallAmount"`
}

// nullableProperty rewraps a generated property schema so the property
// also accepts null, for fields the typed structs can marshal as null.
// Huma emits a plain $ref (or plain scalar type, for **T) for pointer
// fields, which would type those fields as never-null in clients.
func nullableProperty(schema *huma.Schema) *huma.Schema {
	if schema == nil {
		return &huma.Schema{Type: huma.TypeNull}
	}
	return &huma.Schema{AnyOf: []*huma.Schema{schema, {Type: huma.TypeNull}}}
}

// TransformSchema makes firstShortfall nullable: the field has no
// omitempty, so it is always present, and it marshals as null whenever
// there was no shortfall.
func (FIWithdrawalSummary) TransformSchema(_ huma.Registry, schema *huma.Schema) *huma.Schema {
	if property, ok := schema.Properties["firstShortfall"]; ok {
		schema.Properties["firstShortfall"] = nullableProperty(property)
	}
	return schema
}

// FIBalanceTrajectoryAccount is one asset balance in a trajectory point.
type FIBalanceTrajectoryAccount struct {
	AccountID string  `json:"accountId"`
	Balance   float64 `json:"balance"`
}

// FIBalanceTrajectoryPoint is one dated snapshot of branch balances.
type FIBalanceTrajectoryPoint struct {
	Accounts []FIBalanceTrajectoryAccount `json:"accounts"`
	Date     IsoDate                      `json:"date"`
}

// FIRunOutcome is one candidate-date branch outcome. Summary outcomes
// carry simulationAttempted and firstShortfallDate; the other statuses
// carry the full evidence fields. The conditional fields are pointers
// with omitempty so each status marshals exactly its own keys, including
// an explicit null firstShortfallDate and an empty balanceTrajectory.
type FIRunOutcome struct {
	BalanceTrajectory                *[]FIBalanceTrajectoryPoint `json:"balanceTrajectory,omitempty"`
	CandidateDate                    IsoDate                     `json:"candidateDate"`
	CycleEstablished                 bool                        `json:"cycleEstablished"`
	EndingRealSelectedAssetBalance   *float64                    `json:"endingRealSelectedAssetBalance,omitempty"`
	EndingSelectedAssetBalance       *float64                    `json:"endingSelectedAssetBalance,omitempty"`
	ExpensesFullyCovered             *bool                       `json:"expensesFullyCovered,omitempty"`
	FirstShortfallDate               **IsoDate                   `json:"firstShortfallDate,omitempty"`
	HadWithdrawalShortfall           *bool                       `json:"hadWithdrawalShortfall,omitempty"`
	InitialCoverageMet               bool                        `json:"initialCoverageMet"`
	MinimumNetWorthMet               bool                        `json:"minimumNetWorthMet"`
	PrincipalReplenished             *bool                       `json:"principalReplenished,omitempty"`
	SimulationAttempted              *bool                       `json:"simulationAttempted,omitempty"`
	StartingRealSelectedAssetBalance *float64                    `json:"startingRealSelectedAssetBalance,omitempty"`
	StartingSelectedAssetBalance     *float64                    `json:"startingSelectedAssetBalance,omitempty"`
	Status                           string                      `json:"status"`
	Withdrawals                      *FIWithdrawalSummary        `json:"withdrawals,omitempty"`
}

// TransformSchema makes the two FIRunOutcome fields that can marshal as
// null nullable while keeping them optional: firstShortfallDate is a
// **IsoDate that summary outcomes emit as explicit null when there is no
// shortfall date, and balanceTrajectory is a *[] that marshals null for a
// nil slice. The other conditional pointer fields marshal a scalar value
// whenever present, and withdrawals is omitted rather than null when
// absent, so their generated schemas already match the bytes.
func (FIRunOutcome) TransformSchema(_ huma.Registry, schema *huma.Schema) *huma.Schema {
	for _, key := range []string{"firstShortfallDate", "balanceTrajectory"} {
		if property, ok := schema.Properties[key]; ok {
			schema.Properties[key] = nullableProperty(property)
		}
	}
	return schema
}

// FIMilestones are the first coverage and self-sustaining dates.
type FIMilestones struct {
	FirstCoverageDate       *IsoDate `json:"firstCoverageDate"`
	FirstSelfSustainingDate *IsoDate `json:"firstSelfSustainingDate"`
}

// FIAssetContribution is per-asset withdrawal capacity.
type FIAssetContribution struct {
	AccountID                string  `json:"accountId"`
	AnnualWithdrawalCapacity float64 `json:"annualWithdrawalCapacity"`
	Balance                  float64 `json:"balance"`
	WithdrawalRate           float64 `json:"withdrawalRate"`
}

// FIRow is one candidate-date analysis row.
type FIRow struct {
	AnnualDirectIncome       float64               `json:"annualDirectIncome"`
	AnnualExpenseTarget      float64               `json:"annualExpenseTarget"`
	AnnualWithdrawalCapacity float64               `json:"annualWithdrawalCapacity"`
	AssetContributions       []FIAssetContribution `json:"assetContributions"`
	CoverageRatio            float64               `json:"coverageRatio"`
	Date                     IsoDate               `json:"date"`
	IsCovered                bool                  `json:"isCovered"`
	IsEligible               bool                  `json:"isEligible"`
	MinimumNetWorth          float64               `json:"minimumNetWorth"`
	MinimumNetWorthMet       bool                  `json:"minimumNetWorthMet"`
	NetWorth                 float64               `json:"netWorth"`
	SelectedAssetBalance     float64               `json:"selectedAssetBalance"`
	TotalAnnualCapacity      float64               `json:"totalAnnualCapacity"`
}

// FIAnalysisResult is the full deterministic FI result.
type FIAnalysisResult struct {
	Milestones  FIMilestones    `json:"milestones"`
	Rows        []FIRow         `json:"rows"`
	RunOutcomes []*FIRunOutcome `json:"runOutcomes"`
}

// FIProbabilisticResult aggregates FI success over Monte Carlo runs.
type FIProbabilisticResult struct {
	FiCycleSuccessProbability float64  `json:"fiCycleSuccessProbability"`
	SelfSustainingDate        *IsoDate `json:"selfSustainingDate"`
	SelfSustainingProbability *float64 `json:"selfSustainingProbability"`
}
