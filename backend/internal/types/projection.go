package types

// Projection output types: transaction events, path rows, public results.

// TransactionOrigin has the transaction transaction-origin JSON shape.
type TransactionOrigin struct {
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
	// IconKind is the inspector icon kind: derived from the transaction's
	// category group (income, housing, groceries, repair, transfer, tax)
	// and falling back to Flow when the category group has no icon kind.
	IconKind string `json:"iconKind" enum:"income,housing,groceries,repair,transfer,tax,other"`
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

// TransactionAccountDelta is one exact internal account delta.
type TransactionAccountDelta struct {
	AccountID string  `json:"accountId"`
	Delta     float64 `json:"delta"`
}

type TransactionEvent struct {
	Date               IsoDate                   `json:"date"`
	Sequence           int                       `json:"sequence"`
	Origin             TransactionOrigin         `json:"origin"`
	RequestedAmount    float64                   `json:"requestedAmount"`
	RealizedAmount     float64                   `json:"realizedAmount"`
	AccountDeltas      []TransactionAccountDelta `json:"accountDeltas"`
	BindingConstraints []JsonValue               `json:"bindingConstraints,omitempty"`
	AvailableAmount    *float64                  `json:"availableAmount,omitempty"`
	Fulfillment        *TransactionFulfillment   `json:"fulfillment,omitempty"`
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
	AccountID string  `json:"accountId"`
	Balance   float64 `json:"balance"`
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
		Rows []ProjectionRowWire `json:"rows"`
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
		// ChangeSinceFirstSync matches the current-position statistic at
		// the projection start cut; absent when no bank-sync checkpoint
		// exists at or before it.
		ChangeSinceFirstSync *NetWorthChangeSinceFirstSync `json:"changeSinceFirstSync,omitempty" doc:"Net worth change since the first bank-sync checkpoint instant; absent when none exists at or before the projection start"`
	} `json:"summary"`
	Evaluations       EvaluationResultTables `json:"evaluations"`
	TransactionEvents []TransactionEventWire `json:"transactionEvents,omitempty"`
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
	// FirstSyncCapture carries the recorded balances at the first
	// bank-sync checkpoint instant from the preparation replay, for the
	// summary statistic. Never serialized: execution state, not result data.
	FirstSyncInstant  int64              `json:"-"`
	FirstSyncBalances map[string]float64 `json:"-"`
}

// EvaluationTimeline is the data deterministic evaluation readers consume:
// dated rows, transaction events, the effective model and the starting
// transaction state for one date range. Readers depend only on this data,
// not on how the timeline was built.
type EvaluationTimeline struct {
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

// TimelineFromPath views a ProjectionPath as an EvaluationTimeline.
func TimelineFromPath(p *ProjectionPath) *EvaluationTimeline {
	if p == nil {
		return nil
	}
	return &EvaluationTimeline{
		Rows:                            p.Rows,
		TransactionEvents:               p.TransactionEvents,
		EffectiveModel:                  p.EffectiveModel,
		ProjectionStartTransactionState: p.ProjectionStartTransactionState,
		StartDate:                       p.ProjectionStartDate,
		EndDate:                         p.ProjectionEndDate,
	}
}

type StochasticProjectionResult struct {
	Config      StochasticConfig       `json:"config"`
	Evaluations EvaluationResultTables `json:"evaluations"`
}
