package types

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
)

// The golden bytes below were captured from the struct-field tables at the
// parent commit. The map representation must marshal byte-identically for a
// representative model built the way EmptyEvaluationTables builds it.

const goldenEvaluationTablesJSON = `{"financialIndependence":[{"instanceId":"fi-1","name":"FI","enabled":true,"config":{"minimumNetWorth":100,"sources":[]}}],"netWorthThreshold":[{"instanceId":"th-1","name":"Threshold","enabled":true,"config":{"target":500}}],"accountBalance":[{"instanceId":"bal-1","name":"Reserve","enabled":false,"config":{"accountId":"checking","target":250}}],"transactionFulfillment":[{"instanceId":"ful-1","name":"Fulfillment","enabled":true,"config":{"transactionIds":["tx-1"]}}],"cycleFulfillment":[{"instanceId":"cyc-1","name":"Cycle","enabled":true,"config":{"accountIds":["card-1"],"budget":800,"statementDay":15}}]}`

const goldenEvaluationResultTablesJSON = `{"financialIndependence":[{"instanceId":"fi-1","name":"FI","status":"satisfied","deterministic":{"reached":true},"probabilistic":null,"diagnostics":[]}],"netWorthThreshold":[],"accountBalance":[],"transactionFulfillment":[],"cycleFulfillment":[]}`

const goldenEmptyTablesJSON = `{"financialIndependence":[],"netWorthThreshold":[],"accountBalance":[],"transactionFulfillment":[],"cycleFulfillment":[]}`

func representativeTables() EvaluationTables {
	tables := EmptyEvaluationTables()
	tables.Rows[EvaluationTypeFinancialIndependence] = []EvaluationInstance[JsonValue]{{
		InstanceID: "fi-1", Name: "FI", Enabled: true,
		Config: map[string]any{"minimumNetWorth": 100.0, "sources": []any{}},
	}}
	tables.Rows[EvaluationTypeNetWorthThreshold] = []EvaluationInstance[JsonValue]{{
		InstanceID: "th-1", Name: "Threshold", Enabled: true,
		Config: map[string]any{"target": 500.0},
	}}
	tables.Rows[EvaluationTypeAccountBalance] = []EvaluationInstance[JsonValue]{{
		InstanceID: "bal-1", Name: "Reserve", Enabled: false,
		Config: map[string]any{"accountId": "checking", "target": 250.0},
	}}
	tables.Rows[EvaluationTypeTransactionFulfillment] = []EvaluationInstance[JsonValue]{{
		InstanceID: "ful-1", Name: "Fulfillment", Enabled: true,
		Config: map[string]any{"transactionIds": []any{"tx-1"}},
	}}
	tables.Rows[EvaluationTypeCycleFulfillment] = []EvaluationInstance[JsonValue]{{
		InstanceID: "cyc-1", Name: "Cycle", Enabled: true,
		Config: map[string]any{"accountIds": []any{"card-1"}, "statementDay": 15.0, "budget": 800.0},
	}}
	return tables
}

func TestEvaluationTablesWireBytesMatchParentCommit(t *testing.T) {
	encoded, err := json.Marshal(representativeTables())
	if err != nil {
		t.Fatal(err)
	}
	if string(encoded) != goldenEvaluationTablesJSON {
		t.Fatalf("tables wire bytes changed:\n got %s\nwant %s", encoded, goldenEvaluationTablesJSON)
	}

	results := EmptyEvaluationResultTables()
	results.Rows[EvaluationTypeFinancialIndependence] = []EvaluationResultEnvelope{{
		InstanceID: "fi-1", Name: "FI", Status: StatusSatisfied,
		Deterministic: map[string]any{"reached": true}, Probabilistic: nil,
		Diagnostics: []EvaluationDiagnostic{},
	}}
	encoded, err = json.Marshal(results)
	if err != nil {
		t.Fatal(err)
	}
	if string(encoded) != goldenEvaluationResultTablesJSON {
		t.Fatalf("result wire bytes changed:\n got %s\nwant %s", encoded, goldenEvaluationResultTablesJSON)
	}

	for name, value := range map[string]any{
		"empty tables":  EmptyEvaluationTables(),
		"empty results": EmptyEvaluationResultTables(),
		"zero tables":   EvaluationTables{},
		"zero results":  EvaluationResultTables{},
	} {
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if string(encoded) != goldenEmptyTablesJSON {
			t.Fatalf("%s wire bytes = %s, want %s (never null)", name, encoded, goldenEmptyTablesJSON)
		}
	}
}

// Null and missing tables decode as empty: the frontend sends null for a
// table it has not filled, and stored model JSON predates newer kinds.
// Unknown keys are rejected.
func TestEvaluationTablesUnmarshalAcceptsNullAndMissingRejectsUnknown(t *testing.T) {
	var tables EvaluationTables
	if err := json.Unmarshal([]byte(`{"cycleFulfillment":null,"accountBalance":[{"instanceId":"b","name":"B","enabled":true,"config":{"accountId":"checking","target":1}}]}`), &tables); err != nil {
		t.Fatalf("null/missing must decode: %v", err)
	}
	for _, kind := range EvaluationTypeOrder {
		rows, ok := tables.Rows[kind]
		if !ok || rows == nil {
			t.Fatalf("kind %q missing after decode: %+v", kind, tables.Rows)
		}
	}
	if len(tables.Rows[EvaluationTypeAccountBalance]) != 1 {
		t.Fatalf("accountBalance rows lost: %+v", tables.Rows)
	}
	if len(tables.Rows[EvaluationTypeCycleFulfillment]) != 0 {
		t.Fatalf("null cycle table must decode empty: %+v", tables.Rows)
	}

	var fromNull EvaluationTables
	if err := json.Unmarshal([]byte("null"), &fromNull); err != nil {
		t.Fatalf("top-level null must decode: %v", err)
	}
	if len(fromNull.Rows) != len(EvaluationTypeOrder) {
		t.Fatalf("top-level null must fill every kind: %+v", fromNull.Rows)
	}

	var unknown EvaluationTables
	if err := json.Unmarshal([]byte(`{"bogus":[]}`), &unknown); err == nil || !strings.Contains(err.Error(), "bogus") {
		t.Fatalf("unknown table key must be rejected, got %v", err)
	}

	var results EvaluationResultTables
	if err := json.Unmarshal([]byte(`{"financialIndependence":[]}`), &results); err != nil {
		t.Fatalf("missing result tables must decode: %v", err)
	}
	if len(results.Rows) != len(EvaluationTypeOrder) {
		t.Fatalf("missing result tables must fill every kind: %+v", results.Rows)
	}
	var unknownResults EvaluationResultTables
	if err := json.Unmarshal([]byte(`{"bogus":[]}`), &unknownResults); err == nil {
		t.Fatalf("unknown result table key must be rejected, got %v", err)
	}
}

func TestEvaluationTablesRoundTrip(t *testing.T) {
	encoded, err := json.Marshal(representativeTables())
	if err != nil {
		t.Fatal(err)
	}
	var decoded EvaluationTables
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	reencoded, err := json.Marshal(decoded)
	if err != nil {
		t.Fatal(err)
	}
	if string(reencoded) != goldenEvaluationTablesJSON {
		t.Fatalf("round trip changed bytes:\n got %s\nwant %s", reencoded, goldenEvaluationTablesJSON)
	}
}

// A seventh kind appended to the order flows through the codec with no
// other edits.
func TestEvaluationTablesSeventhKindFlowsThroughCodec(t *testing.T) {
	original := EvaluationTypeOrder
	EvaluationTypeOrder = append(append([]string{}, original...), "seventhKind")
	defer func() { EvaluationTypeOrder = original }()

	tables := EmptyEvaluationTables()
	tables.Rows["seventhKind"] = []EvaluationInstance[JsonValue]{{
		InstanceID: "sev-1", Name: "Seventh", Enabled: true, Config: map[string]any{},
	}}
	encoded, err := json.Marshal(tables)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), `"seventhKind":[{"instanceId":"sev-1"`) {
		t.Fatalf("seventh kind missing from wire: %s", encoded)
	}
	var decoded EvaluationTables
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("seventh kind must decode: %v", err)
	}
	if got := decoded.Rows["seventhKind"]; len(got) != 1 || got[0].InstanceID != "sev-1" {
		t.Fatalf("seventh kind rows lost: %+v", decoded.Rows)
	}
	var unknown EvaluationTables
	if err := json.Unmarshal([]byte(`{"eighthKind":[]}`), &unknown); err == nil {
		t.Fatal("still-unknown kind must be rejected")
	}
}

// The schema keeps the pre-map property set and required list exactly.
func TestEvaluationTablesSchemaKeepsParentProperties(t *testing.T) {
	registry := huma.NewMapRegistry("#/components/schemas/", func(t reflect.Type, hint string) string {
		if hint != "" {
			return hint
		}
		return t.Name()
	})
	for name, schema := range map[string]*huma.Schema{
		"tables":  EvaluationTables{}.TransformSchema(registry, nil),
		"results": EvaluationResultTables{}.TransformSchema(registry, nil),
	} {
		if schema.Type != huma.TypeObject {
			t.Fatalf("%s schema type = %q", name, schema.Type)
		}
		if schema.AdditionalProperties != false {
			t.Fatalf("%s schema additionalProperties = %v", name, schema.AdditionalProperties)
		}
		if !reflect.DeepEqual(schema.Required, EvaluationTypeOrder) {
			t.Fatalf("%s required = %v, want %v", name, schema.Required, EvaluationTypeOrder)
		}
		if len(schema.Properties) != len(EvaluationTypeOrder) {
			t.Fatalf("%s properties = %v", name, schema.Properties)
		}
		for _, kind := range EvaluationTypeOrder {
			property, ok := schema.Properties[kind]
			if !ok || property.Type != huma.TypeArray || !property.Nullable || property.Items == nil {
				t.Fatalf("%s property %q = %+v", name, kind, property)
			}
		}
	}
}
