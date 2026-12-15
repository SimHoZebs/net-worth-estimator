package types

// FIPrincipalPolicy and FIExpenseBasis enums.
type (
	FIPrincipalPolicy string
	FIExpenseBasis    string
)

const (
	PrincipalAllowDrawdown   FIPrincipalPolicy = "allow-drawdown"
	PrincipalPreserveNominal FIPrincipalPolicy = "preserve-nominal-principal"
	PrincipalPreserveReal    FIPrincipalPolicy = "preserve-real-principal"

	ExpenseBasisProjectionStart FIExpenseBasis = "projection-start-purchasing-power"
	ExpenseBasisFIDateDollars   FIExpenseBasis = "fi-date-dollars"
)

type FISource struct {
	Type                   string   `json:"type"` // "cashflow" | "asset"
	TransactionID          string   `json:"transactionId,omitempty"`
	AccountID              string   `json:"accountId,omitempty"`
	Included               bool     `json:"included"`
	WithdrawalRateOverride *float64 `json:"withdrawalRateOverride,omitempty"`
}

type FIPlan struct {
	MinimumNetWorth          float64           `json:"minimumNetWorth"`
	AnnualExpenseTarget      float64           `json:"annualExpenseTarget"`
	AnnualExpenseTargetBasis FIExpenseBasis    `json:"annualExpenseTargetBasis"`
	AnnualExpenseGrowthRate  float64           `json:"annualExpenseGrowthRate"`
	WithdrawalRate           float64           `json:"withdrawalRate"`
	EvaluationYears          int               `json:"evaluationYears"`
	RequiredConfidence       float64           `json:"requiredConfidence"`
	Sources                  []FISource        `json:"sources"`
	ContinuingTransactionIDs []string          `json:"continuingTransactionIds"`
	PrincipalPolicy          FIPrincipalPolicy `json:"principalPolicy"`
}

type NetWorthThresholdConfig struct {
	Target float64 `json:"target"`
}

// AccountBalanceConfig targets one account's own balance. It answers a
// different question from a net worth threshold: a household can clear a net
// worth target while holding no liquid reserve, and can hold a full reserve
// while net worth is negative.
type AccountBalanceConfig struct {
	AccountID string  `json:"accountId"`
	Target    float64 `json:"target"`
}

type TransactionFulfillmentConfig struct {
	TransactionIDs []string `json:"transactionIds" nullable:"true"` // nil = null (all)
}

// CycleFulfillmentConfig targets a statement cycle shared across a
// configured account set. It answers whether combined cycle spend stays
// within one total set-aside: the statement window derives from StatementDay
// anchored at the projection start, and spend derives from realized transaction
// amounts across all listed accounts.
type CycleFulfillmentConfig struct {
	AccountIDs   []string `json:"accountIds"`
	StatementDay int      `json:"statementDay"`
	Budget       float64  `json:"budget"`
}

// EvaluationInstance is the generic configured evaluation row.
type EvaluationInstance[T any] struct {
	InstanceID string `json:"instanceId"`
	Name       string `json:"name"`
	Enabled    bool   `json:"enabled"`
	Config     T      `json:"config"`
}

// EvaluationTables carries raw JSON configs keyed by evaluation kind,
// validated lazily by the evaluation runtime / model validators. The wire
// object writes every kind in EvaluationTypeOrder; see evaluation_tables.go
// for the codec and schema.
type EvaluationTables struct {
	Rows map[string][]EvaluationInstance[JsonValue]
}

func EmptyEvaluationTables() EvaluationTables {
	rows := make(map[string][]EvaluationInstance[JsonValue], len(EvaluationTypeOrder))
	for _, kind := range EvaluationTypeOrder {
		rows[kind] = []EvaluationInstance[JsonValue]{}
	}
	return EvaluationTables{Rows: rows}
}

// Table returns the rows stored for one evaluation kind, or nil when the
// kind has none.
func (t EvaluationTables) Table(kind string) []EvaluationInstance[JsonValue] {
	return t.Rows[kind]
}

// SetTable replaces the rows stored for one evaluation kind.
func (t *EvaluationTables) SetTable(kind string, rows []EvaluationInstance[JsonValue]) {
	if t.Rows == nil {
		t.Rows = map[string][]EvaluationInstance[JsonValue]{}
	}
	t.Rows[kind] = rows
}

// Selected restricts the tables to the instances named by ids, keeping each
// kind's table order. A nil ids slice selects every instance; a present but
// empty slice selects none. Ids with no matching instance are ignored.
func (t EvaluationTables) Selected(ids []string) EvaluationTables {
	if ids == nil {
		return t
	}
	allowed := make(map[string]bool, len(ids))
	for _, id := range ids {
		allowed[id] = true
	}
	out := EmptyEvaluationTables()
	for _, kind := range EvaluationTypeOrder {
		for _, instance := range t.Rows[kind] {
			if allowed[instance.InstanceID] {
				out.Rows[kind] = append(out.Rows[kind], instance)
			}
		}
	}
	return out
}

type ProjectionRuntimeSettings struct {
	FallbackProjectionStartDate IsoDate `json:"fallbackProjectionStartDate"`
	HorizonYears                int     `json:"horizonYears"`
	// EvaluationIDs optionally restricts the evaluations to run to the
	// saved instances with these IDs, resolved against the resolved
	// model's evaluations. Absent or null evaluates every saved instance;
	// a present list, including an empty one, evaluates only the matching
	// instances (an empty list evaluates none). Unknown IDs are ignored.
	// Callers that scope a request to a subset, such as Outlook's pinned
	// financial-independence range, send the IDs instead of tables: only
	// IDs travel, never configs.
	EvaluationIDs []string `json:"evaluationIds,omitempty"`
	// AsOfInstant is an optional exact cut (Unix seconds) refining the
	// projection start date: recorded history is applied through this instant and the
	// simulation suppresses start-day occurrences already applied. It must
	// fall on FallbackProjectionStartDate. Omitted means the
	// day-close cut at the end of the start day.
	AsOfInstant *int64 `json:"asOfInstant,omitempty"`
}
