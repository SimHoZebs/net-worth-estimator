package domain

import (
	"reflect"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// The shipped registrations declare their wire types, and init hands them
// to the types table codec, so each kind's table property carries that
// kind's config, deterministic and probabilistic schemas.
func TestEvaluationKindSchemasArePerKind(t *testing.T) {
	registry := huma.NewMapRegistry("#/components/schemas/", huma.DefaultSchemaNamer)
	want := map[string][3]string{
		types.EvaluationTypeFinancialIndependence:  {"FIPlan", "FIAnalysisResult", "FIProbabilisticResult"},
		types.EvaluationTypeNetWorthThreshold:      {"NetWorthThresholdConfig", "ReachedDatePathResult", ""},
		types.EvaluationTypeAccountBalance:         {"AccountBalanceConfig", "ReachedDatePathResult", ""},
		types.EvaluationTypeTransactionFulfillment: {"TransactionFulfillmentConfig", "TransactionFulfillmentPathResult", ""},
		types.EvaluationTypeCycleFulfillment:       {"CycleFulfillmentConfig", "CycleFulfillmentPathResult", ""},
	}
	tables := types.EvaluationTables{}.TransformSchema(registry, nil)
	results := types.EvaluationResultTables{}.TransformSchema(registry, nil)
	for kind, names := range want {
		tableItems := tables.Properties[kind].Items
		// Config schemas are inline property descriptions (the parsers
		// stay the runtime validators), so check the declared Go type's
		// component was cloned: properties present, no required list.
		configSchema := tableItems.Properties["config"]
		if tableItems == nil || configSchema.Ref != "" || len(configSchema.Properties) == 0 {
			t.Fatalf("%s config schema = %+v, want inline properties from %s", kind, configSchema, names[0])
		}
		if len(configSchema.Required) != 0 {
			t.Fatalf("%s config schema required = %v, want none (parser defaults apply)", kind, configSchema.Required)
		}
		resultItems := results.Properties[kind].Items
		for prop, wantName := range map[string]string{
			"deterministic": names[1],
			"probabilistic": names[2],
		} {
			schema := resultItems.Properties[prop]
			if wantName == "" {
				// Kinds that never accumulate carry an exactly-null
				// probabilistic payload.
				if schema.Type != huma.TypeNull {
					t.Fatalf("%s %s schema = %+v, want exactly null", kind, prop, schema)
				}
				continue
			}
			if len(schema.AnyOf) != 2 || schema.AnyOf[1].Type != huma.TypeNull ||
				!strings.Contains(schema.AnyOf[0].Ref, wantName) {
				t.Fatalf("%s %s schema = %+v, want nullable ref to %s", kind, prop, schema, wantName)
			}
		}
	}
	if len(registry.Map()) == 0 {
		t.Fatal("registry has no components after schema generation")
	}
}

func validateAgainstSchema(t *testing.T, registry huma.Registry, schema *huma.Schema, value any, label string) {
	t.Helper()
	result := &huma.ValidateResult{}
	huma.Validate(registry, schema, huma.NewPathBuffer([]byte{}, 0), huma.ModeReadFromServer, value, result)
	if len(result.Errors) > 0 {
		t.Fatalf("%s does not validate against its schema: %v", label, result.Errors)
	}
}

// The golden evaluation payloads are real producer output, so they must
// validate against the per-kind result schemas — including the fields
// that marshal as null (no shortfall yet, no reached date yet).
func TestGoldenEvaluationsValidateAgainstKindSchemas(t *testing.T) {
	registry := huma.NewMapRegistry("#/components/schemas/", huma.DefaultSchemaNamer)
	results := types.EvaluationResultTables{}.TransformSchema(registry, nil)
	for _, name := range []string{"deterministic.json", "stochastic.json", "payroll.json"} {
		payload := loadGolden(t, name)
		resultMap, ok := payload["result"].(map[string]any)
		if !ok {
			t.Fatalf("%s: result is %T", name, payload["result"])
		}
		evaluations, ok := resultMap["evaluations"].(map[string]any)
		if !ok {
			t.Fatalf("%s: evaluations is %T", name, resultMap["evaluations"])
		}
		for kind, rows := range evaluations {
			itemSchema := results.Properties[kind].Items
			for index, row := range rows.([]any) {
				validateAgainstSchema(t, registry, itemSchema, row, name+" "+kind+"["+itoa(index)+"]")
			}
		}
	}

	// Summary outcomes absent from the goldens: firstShortfallDate is an
	// explicit null there and omitted on full outcomes, and a withdrawal
	// summary with no shortfall carries a null firstShortfall.
	summarySchema := registry.Schema(reflect.TypeFor[types.FIRunOutcome](), false, "")
	validateAgainstSchema(t, registry, summarySchema, map[string]any{
		"candidateDate": "2030-01-01", "cycleEstablished": false,
		"firstShortfallDate": nil, "initialCoverageMet": true,
		"minimumNetWorthMet": true, "simulationAttempted": false, "status": "summary",
	}, "summary outcome with null firstShortfallDate")
	validateAgainstSchema(t, registry, summarySchema, map[string]any{
		"candidateDate": "2030-01-01", "cycleEstablished": false,
		"expensesFullyCovered": false, "hadWithdrawalShortfall": false,
		"initialCoverageMet": false, "minimumNetWorthMet": false,
		"principalReplenished": false, "startingSelectedAssetBalance": 0.0,
		"endingSelectedAssetBalance": 0.0, "startingRealSelectedAssetBalance": 0.0,
		"endingRealSelectedAssetBalance": 0.0, "status": "ineligible",
		"balanceTrajectory": []any{},
		"withdrawals": map[string]any{
			"firstShortfall": nil, "firstShortfallDate": nil,
			"realizedAmount": 0.0, "requestedAmount": 0.0, "shortfallAmount": 0.0,
		},
	}, "full outcome with null firstShortfall")
	withdrawalSchema := registry.Schema(reflect.TypeFor[types.FIWithdrawalSummary](), false, "")
	validateAgainstSchema(t, registry, withdrawalSchema, map[string]any{
		"firstShortfall": nil, "firstShortfallDate": nil,
		"realizedAmount": 0.0, "requestedAmount": 0.0, "shortfallAmount": 0.0,
	}, "withdrawal summary with null firstShortfall")
}

// Config schemas must never be stricter than the kind parsers: integers
// are numbers (the FI parser truncates fractional years), and no
// required lists, closed objects, enums, or ranges may appear anywhere
// in a config schema tree, nested source objects included.
func TestConfigSchemasNeverStricterThanParsers(t *testing.T) {
	registry := huma.NewMapRegistry("#/components/schemas/", huma.DefaultSchemaNamer)
	tables := types.EvaluationTables{}.TransformSchema(registry, nil)
	var walk func(schema *huma.Schema, path string, active map[string]bool)
	walk = func(schema *huma.Schema, path string, active map[string]bool) {
		if schema == nil {
			return
		}
		if schema.Ref != "" {
			if active[schema.Ref] {
				return
			}
			active[schema.Ref] = true
			walk(registry.SchemaFromRef(schema.Ref), path, active)
			delete(active, schema.Ref)
			return
		}
		if schema.Type == huma.TypeInteger {
			t.Errorf("%s: integer type is stricter than the parsers", path)
		}
		if len(schema.Enum) > 0 || schema.Const != nil {
			t.Errorf("%s: enum/const constraint the parsers own", path)
		}
		if schema.Minimum != nil || schema.Maximum != nil || schema.ExclusiveMinimum != nil ||
			schema.ExclusiveMaximum != nil || schema.MultipleOf != nil {
			t.Errorf("%s: range constraint the parsers own", path)
		}
		if len(schema.Required) > 0 {
			t.Errorf("%s: required %v, parsers supply presence", path, schema.Required)
		}
		if closed, ok := schema.AdditionalProperties.(bool); ok && !closed {
			t.Errorf("%s: additionalProperties is false (closed object)", path)
		}
		if schema.Items != nil {
			walk(schema.Items, path+"[]", active)
		}
		for key, property := range schema.Properties {
			walk(property, path+"."+key, active)
		}
		for _, sub := range append(append([]*huma.Schema{}, schema.AnyOf...), schema.OneOf...) {
			walk(sub, path, active)
		}
		for _, sub := range schema.AllOf {
			walk(sub, path, active)
		}
	}
	for _, kind := range types.EvaluationTypeOrder {
		config := tables.Properties[kind].Items.Properties["config"]
		walk(config, kind+".config", map[string]bool{})
	}
	fiConfig := tables.Properties[types.EvaluationTypeFinancialIndependence].Items.Properties["config"]
	if got := fiConfig.Properties["evaluationYears"].Type; got != huma.TypeNumber {
		t.Fatalf("evaluationYears schema type = %q, want number (parser truncates)", got)
	}
}
