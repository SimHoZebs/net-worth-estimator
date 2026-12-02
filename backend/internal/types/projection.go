package types

// Projection output types: transaction events, path rows, public results.

type AccountDelta struct {
	TransactionID string  `json:"transactionId"`
	Delta         float64 `json:"delta"`
}

// TransactionOrigin has the transaction transaction-origin JSON shape.
type TransactionOrigin struct {
	Type          string `json:"type"` // always "transaction"
	TransactionID string `json:"transactionId"`
}

// TransactionFulfillment is the per-event unfulfilled assessment shared by
// public evidence and configured transaction-fulfillment evaluations.
type TransactionFulfillment struct {
	UnfulfilledAmount float64 `json:"unfulfilledAmount"`
}

// FundingGapLedgerEntry is one ordered in-window movement shown by the
// Funding gaps inspector: the signed effect on the funding account with the
// counterparty the inspector renders.
type FundingGapLedgerEntry struct {
	ID            string  `json:"id"`
	TransactionID string  `json:"transactionId"`
	Date          IsoDate `json:"date"`
	Name          string  `json:"name"`
	// Amount is signed relative to the funding account: positive money
	// enters, negative money leaves. Rounded for display.
	Amount float64 `json:"amount"`
	// Flow classifies the movement for the inspector icon:
	// income, expense, or transfer.
	Flow string `json:"flow"`
	// CounterpartAccountName names the non-external counterparty account.
	// Omitted for external income and spending.
	CounterpartAccountName *string `json:"counterpartAccountName,omitempty"`
}

// FundingGapEvidence is the server-owned per-event funding-gap evidence.
// The Funding gaps inspector renders it directly; display callers map it
// without re-deriving balances, ledgers, or sort order.
type FundingGapEvidence struct {
	FundingAccountID   string  `json:"fundingAccountId"`
	FundingAccountName string  `json:"fundingAccountName"`
	OpeningBalance     float64 `json:"openingBalance"`
	RequiredAmount     float64 `json:"requiredAmount"`
	AvailableAmount    float64 `json:"availableAmount"`
	UnfulfilledAmount  float64 `json:"unfulfilledAmount"`
	WindowStartDate    IsoDate `json:"windowStartDate"`
	// Entries are the ordered in-window ledger entries in execution order
	// within each day: every projected movement touching the funding account
	// before the failure plus settled recorded actuals in the window.
	Entries []FundingGapLedgerEntry `json:"entries"`
}

type TransactionEvent struct {
	Date            IsoDate           `json:"date"`
	Sequence        int               `json:"sequence"`
	Origin          TransactionOrigin `json:"origin"`
	RequestedAmount float64           `json:"requestedAmount"`
	RealizedAmount  float64           `json:"realizedAmount"`
	AccountDeltas   []struct {
		AccountID string  `json:"accountId"`
		Delta     float64 `json:"delta"`
	} `json:"accountDeltas"`
	BindingConstraints []JsonValue             `json:"bindingConstraints,omitempty"`
	AvailableAmount    *float64                `json:"availableAmount,omitempty"`
	Fulfillment        *TransactionFulfillment `json:"fulfillment,omitempty"`
	// FundingGap carries the server-owned funding-gap evidence for a
	// reportable unfulfilled event. Omitted otherwise.
	FundingGap *FundingGapEvidence `json:"fundingGap,omitempty"`
	// BalancesBefore carries the simulation's unrounded pre-event balances.
	// The funding assessment reads them instead of reconstructing from rows.
	// Never serialized: execution state, not result data.
	BalancesBefore map[string]float64 `json:"-"`
	// AnnualCapRemaining carries the simulation's unrounded remaining annual
	// cap before this event. Nil means unconstrained. Never serialized.
	AnnualCapRemaining *float64 `json:"-"`
}

type AccountSnapshot struct {
	AccountID string         `json:"accountId"`
	Date      IsoDate        `json:"date"`
	Balance   float64        `json:"balance"`
	Impacts   []AccountDelta `json:"impacts"`
}

type ProjectionRow struct {
	Date                   IsoDate           `json:"date"`
	IsHistorical           bool              `json:"isHistorical"`
	NetWorth               float64           `json:"netWorth"`
	AccountSnapshots       []AccountSnapshot `json:"accountSnapshots"`
	ExternalInflowAmount   float64           `json:"externalInflowAmount"`
	ExternalOutflowAmount  float64           `json:"externalOutflowAmount"`
	InternalTransferAmount float64           `json:"internalTransferAmount"`
}

type ProjectionAccountSummary struct {
	AccountID       string  `json:"accountId"`
	Name            string  `json:"name"`
	Color           *string `json:"color"`
	Enabled         bool    `json:"enabled"`
	StartingBalance float64 `json:"startingBalance"`
	EndingBalance   float64 `json:"endingBalance"`
}

type ProjectionResult struct {
	Timeline struct {
		Rows []ProjectionRow `json:"rows"`
	} `json:"timeline"`
	AccountSummaries []ProjectionAccountSummary `json:"accountSummaries"`
	Totals           struct {
		ExternalInflowAmount   float64 `json:"externalInflowAmount"`
		ExternalOutflowAmount  float64 `json:"externalOutflowAmount"`
		InternalTransferAmount float64 `json:"internalTransferAmount"`
	} `json:"totals"`
	Milestones struct {
		LatestHistoricalDate *IsoDate `json:"latestHistoricalDate"`
		ProjectionStartDate  IsoDate  `json:"projectionStartDate"`
	} `json:"milestones"`
	Summary struct {
		CurrentNetWorth float64 `json:"currentNetWorth"`
		FinalNetWorth   float64 `json:"finalNetWorth"`
	} `json:"summary"`
	Evaluations       EvaluationResultTables `json:"evaluations"`
	TransactionEvents []TransactionEvent     `json:"transactionEvents,omitempty"`
}

// ProjectionPath is the evaluator-facing immutable timeline.
type ProjectionPath struct {
	Rows                            []ProjectionRow    `json:"rows"`
	TransactionEvents               []TransactionEvent `json:"transactionEvents"`
	EffectiveModel                  FinancialModel     `json:"effectiveModel"`
	ProjectionStartTransactionState struct {
		LatestRealizedTransactionAmounts map[string]float64            `json:"latestRealizedTransactionAmounts"`
		LatestRealizedTransactionDates   map[string]string             `json:"latestRealizedTransactionDates,omitempty"`
		RealizedTransactionAmountsByYear map[string]map[string]float64 `json:"realizedTransactionAmountsByYear"`
	} `json:"projectionStartTransactionState"`
	ProjectionStartDate IsoDate `json:"projectionStartDate"`
	ProjectionEndDate   IsoDate `json:"projectionEndDate"`
	// HistoryCutInstant carries the as-of cut for branch simulations so a
	// continuation never repeats occurrences already applied. Never
	// serialized: it is an execution guard, not result data.
	HistoryCutInstant int64 `json:"-"`
}

// TimelineSource records which data backs an EvaluationTimeline. Deterministic
// readers do not need to know the source; only stochastic paths diverge.
type TimelineSource string

const (
	TimelineProjected  TimelineSource = "projected"
	TimelineHistorical TimelineSource = "historical"
)

// EvaluationTimeline is a source-agnostic view over rows for deterministic
// readers. ProjectionPath can be viewed as a Timeline with Source=projected;
// a historical timeline can be built from checkpoints without a projection.
type EvaluationTimeline struct {
	Source                          TimelineSource     `json:"source"`
	Rows                            []ProjectionRow    `json:"rows"`
	TransactionEvents               []TransactionEvent `json:"transactionEvents"`
	EffectiveModel                  FinancialModel     `json:"effectiveModel"`
	ProjectionStartTransactionState struct {
		LatestRealizedTransactionAmounts map[string]float64            `json:"latestRealizedTransactionAmounts"`
		LatestRealizedTransactionDates   map[string]string             `json:"latestRealizedTransactionDates,omitempty"`
		RealizedTransactionAmountsByYear map[string]map[string]float64 `json:"realizedTransactionAmountsByYear"`
	} `json:"projectionStartTransactionState"`
	StartDate IsoDate `json:"startDate"`
	EndDate   IsoDate `json:"endDate"`
}

// TimelineFromPath views a projected path as a source-agnostic timeline.
func TimelineFromPath(p *ProjectionPath) *EvaluationTimeline {
	if p == nil {
		return nil
	}
	return &EvaluationTimeline{
		Source:                          TimelineProjected,
		Rows:                            p.Rows,
		TransactionEvents:               p.TransactionEvents,
		EffectiveModel:                  p.EffectiveModel,
		ProjectionStartTransactionState: p.ProjectionStartTransactionState,
		StartDate:                       p.ProjectionStartDate,
		EndDate:                         p.ProjectionEndDate,
	}
}

type StochasticProjectionResult struct {
	Config     StochasticConfig    `json:"config"`
	Bands      []StochasticBandRow `json:"bands"`
	Milestones struct {
		FinalNetWorthPercentiles PercentileBands `json:"finalNetWorthPercentiles"`
	} `json:"milestones"`
	Evaluations EvaluationResultTables `json:"evaluations"`
}
