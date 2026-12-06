package store

import (
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// A seventh kind appended to the order flows through the import tables
// generically, with no per-kind edit in the store.
func TestImportEvaluationTablesIncludesAppendedKind(t *testing.T) {
	original := types.EvaluationTypeOrder
	types.EvaluationTypeOrder = append(append([]string{}, original...), "seventhKind")
	defer func() { types.EvaluationTypeOrder = original }()

	model := &types.FinancialModel{Evaluations: types.EmptyEvaluationTables()}
	model.Evaluations.Rows["seventhKind"] = []types.EvaluationInstance[types.JsonValue]{{
		InstanceID: "sev-1", Name: "Seventh", Enabled: true, Config: map[string]any{},
	}}
	found := false
	for _, table := range importEvaluationTables(model) {
		if table.kind == "seventhKind" {
			found = len(table.rows) == 1 && table.rows[0].InstanceID == "sev-1"
		}
	}
	if !found {
		t.Fatal("seventh kind missing from import tables")
	}
}

// Unknown kinds are rejected at the import decode, identically to the
// store write path.
func TestDecodeEvaluationConfigMapRejectsUnknownKind(t *testing.T) {
	if _, err := DecodeEvaluationConfigMap("bogus", map[string]any{"target": 1.0}); err == nil {
		t.Fatal("unknown kind must be rejected at import decode")
	}
	if _, err := DecodeEvaluationConfigMap("bogus", nil); err == nil {
		t.Fatal("unknown kind must be rejected even with a nil config")
	}
	if config, err := DecodeEvaluationConfigMap(types.EvaluationTypeNetWorthThreshold, nil); err != nil || len(config) != 0 {
		t.Fatalf("nil config of a known kind must stay empty, got %v, %v", config, err)
	}
}
