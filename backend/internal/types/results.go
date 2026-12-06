package types

// Evaluation result types shared by deterministic and stochastic flows.

type EvaluationResultStatus string

const (
	StatusSatisfied     EvaluationResultStatus = "satisfied"
	StatusNotSatisfied  EvaluationResultStatus = "not-satisfied"
	StatusWarning       EvaluationResultStatus = "warning"
	StatusIndeterminate EvaluationResultStatus = "indeterminate"
)

type EvaluationDiagnostic struct {
	Code                  string   `json:"code"`
	Severity              string   `json:"severity" enum:"info,warning,error"`
	Message               string   `json:"message"`
	Date                  *IsoDate `json:"date,omitempty"`
	RelatedAccountIDs     []string `json:"relatedAccountIds,omitempty"`
	RelatedTransactionIDs []string `json:"relatedTransactionIds,omitempty"`
}

type EvaluationResultEnvelope struct {
	InstanceID    string                 `json:"instanceId"`
	Name          string                 `json:"name"`
	Status        EvaluationResultStatus `json:"status" enum:"satisfied,not-satisfied,warning,indeterminate"`
	Deterministic JsonValue              `json:"deterministic"`
	Probabilistic JsonValue              `json:"probabilistic"`
	Diagnostics   []EvaluationDiagnostic `json:"diagnostics"`
}

// EvaluationResultTables carries result envelopes keyed by evaluation kind.
// The wire object writes every kind in EvaluationTypeOrder; see
// evaluation_tables.go for the codec and schema.
type EvaluationResultTables struct {
	Rows map[string][]EvaluationResultEnvelope
}

func EmptyEvaluationResultTables() EvaluationResultTables {
	rows := make(map[string][]EvaluationResultEnvelope, len(EvaluationTypeOrder))
	for _, kind := range EvaluationTypeOrder {
		rows[kind] = []EvaluationResultEnvelope{}
	}
	return EvaluationResultTables{Rows: rows}
}

// Table returns the result rows stored for one evaluation kind, or nil when
// the kind has none.
func (t EvaluationResultTables) Table(kind string) []EvaluationResultEnvelope {
	return t.Rows[kind]
}

// SetTable replaces the result rows stored for one evaluation kind.
func (t *EvaluationResultTables) SetTable(kind string, rows []EvaluationResultEnvelope) {
	if t.Rows == nil {
		t.Rows = map[string][]EvaluationResultEnvelope{}
	}
	t.Rows[kind] = rows
}

type EvaluationResultCollection struct {
	Evaluations EvaluationResultTables `json:"evaluations"`
}

// Model validation diagnostics.

type ValidationSeverity string

const (
	SeverityError   ValidationSeverity = "error"
	SeverityWarning ValidationSeverity = "warning"
)

type ModelValidationIssue struct {
	Severity ValidationSeverity `json:"severity"`
	Code     string             `json:"code"`
	Message  string             `json:"message"`
	Path     []any              `json:"path"`
}
