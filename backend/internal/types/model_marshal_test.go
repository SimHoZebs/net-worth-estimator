package types

import (
	"encoding/json"
	"testing"
)

// An empty saved model encodes every list field as [] rather than null:
// the wire contract marks these arrays non-nullable, so a nil slice must
// never surface as a JSON null in a model response.
func TestEmptyFinancialModelMarshalsArraysAsEmpty(t *testing.T) {
	raw, err := json.Marshal(FinancialModel{})
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"accounts", "checkpoints", "transactions", "schedules", "paymentTerms"} {
		value, ok := decoded[field]
		if !ok {
			t.Fatalf("empty model missing %q in %s", field, raw)
		}
		list, ok := value.([]any)
		if !ok || len(list) != 0 {
			t.Fatalf("empty model %q = %v, want []", field, value)
		}
	}
	evaluations, ok := decoded["evaluations"].(map[string]any)
	if !ok {
		t.Fatalf("evaluations = %v, want object", decoded["evaluations"])
	}
	for _, kind := range EvaluationTypeOrder {
		list, ok := evaluations[kind].([]any)
		if !ok || len(list) != 0 {
			t.Fatalf("evaluations.%s = %v, want []", kind, evaluations[kind])
		}
	}
}
