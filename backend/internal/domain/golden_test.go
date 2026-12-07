package domain

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Golden fixture tests load fixture pairs from goldenDir and verify them here.
// Every float comparison uses the scaled floatTolerance. Regenerate the
// result sections deliberately with: go test ./internal/domain -run Golden -update
var updateGolden = flag.Bool("update", false, "regenerate golden result sections")

// mergeGoldenValues overwrites leaf values of old with values from fresh at
// the same paths. Golden fixtures pin a subset of the wire shape (extra
// response keys are tolerated by compareValues), so regeneration must keep
// exactly the pinned paths and never drop or invent keys.
func mergeGoldenValues(old, fresh any) any {
	switch oldNode := old.(type) {
	case map[string]any:
		freshMap, ok := fresh.(map[string]any)
		if !ok {
			return fresh
		}
		for key, sub := range oldNode {
			if freshSub, present := freshMap[key]; present {
				oldNode[key] = mergeGoldenValues(sub, freshSub)
			}
		}
		return oldNode
	case []any:
		freshList, ok := fresh.([]any)
		if !ok || len(freshList) != len(oldNode) {
			return fresh
		}
		for index := range oldNode {
			oldNode[index] = mergeGoldenValues(oldNode[index], freshList[index])
		}
		return oldNode
	default:
		return fresh
	}
}

// writeGoldenResult rewrites one fixture with the freshly computed payload
// sections merged onto the pinned subset, preserving model/settings/
// overrides and every pinned path.
func writeGoldenResult(t *testing.T, name string, payload map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(payload); err != nil {
		t.Fatalf("encode golden %s: %v", name, err)
	}
	if err := os.WriteFile(filepath.Join(goldenDir, name), buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write golden %s: %v", name, err)
	}
}

const goldenDir = "../../testdata/golden"

const (
	exactEpsilon   = 0.0
	floatTolerance = 1e-9
)

func loadGolden(t *testing.T, name string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(goldenDir, name))
	if err != nil {
		t.Fatalf("read golden %s: %v", name, err)
	}
	var payload map[string]any
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatalf("parse golden %s: %v", name, err)
	}
	return payload
}

func decodeModel(t *testing.T, raw any) *types.FinancialModel {
	t.Helper()
	data, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	var model types.FinancialModel
	if err := json.Unmarshal(data, &model); err != nil {
		t.Fatalf("decode model: %v", err)
	}
	return &model
}

func decodeSettings(t *testing.T, raw any) *types.ProjectionRuntimeSettings {
	t.Helper()
	data, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	var settings types.ProjectionRuntimeSettings
	if err := json.Unmarshal(data, &settings); err != nil {
		t.Fatalf("decode settings: %v", err)
	}
	return &settings
}

func decodeOverrides(t *testing.T, raw any) types.ModelOverrides {
	t.Helper()
	data, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	var overrides types.ModelOverrides
	if err := json.Unmarshal(data, &overrides); err != nil {
		t.Fatalf("decode overrides: %v", err)
	}
	return overrides
}

func toAny(t *testing.T, value any) any {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var payload any
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatal(err)
	}
	return payload
}

func toMap(t *testing.T, value any) map[string]any {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var payload map[string]any
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatal(err)
	}
	return payload
}

// compareValues asserts deep equality with float tolerance.
func compareValues(t *testing.T, path string, expected, actual any) {
	t.Helper()
	switch expectedValue := expected.(type) {
	case nil:
		if actual != nil {
			t.Errorf("%s: expected null, got %v", path, actual)
		}
	case float64:
		actualNumber, ok := actual.(float64)
		if !ok {
			t.Errorf("%s: expected number %v, got %T %v", path, expectedValue, actual, actual)
			return
		}
		diff := math.Abs(expectedValue - actualNumber)
		scale := math.Max(math.Abs(expectedValue), math.Abs(actualNumber))
		tolerance := floatTolerance * math.Max(scale, 1)
		if diff > tolerance && diff > exactEpsilon {
			t.Errorf("%s: expected %v, got %v (diff %v)", path, expectedValue, actualNumber, diff)
		}
	case string:
		if actual != expectedValue {
			t.Errorf("%s: expected %q, got %v", path, expectedValue, actual)
		}
	case bool:
		if actual != expectedValue {
			t.Errorf("%s: expected %v, got %v", path, expectedValue, actual)
		}
	case []any:
		actualList, ok := actual.([]any)
		if !ok {
			t.Errorf("%s: expected array of %d, got %T", path, len(expectedValue), actual)
			return
		}
		if len(actualList) != len(expectedValue) {
			t.Errorf("%s: expected array length %d, got %d", path, len(expectedValue), len(actualList))
			return
		}
		for index := range expectedValue {
			compareValues(t, sprintfPath(path, index), expectedValue[index], actualList[index])
		}
	case map[string]any:
		actualMap, ok := actual.(map[string]any)
		if !ok {
			t.Errorf("%s: expected object, got %T", path, actual)
			return
		}
		for key, subExpected := range expectedValue {
			subActual, present := actualMap[key]
			if !present {
				t.Errorf("%s.%s: missing key", path, key)
				continue
			}
			compareValues(t, path+"."+key, subExpected, subActual)
		}
	default:
		t.Errorf("%s: unsupported expected type %T", path, expected)
	}
}

func sprintfPath(path string, index int) string {
	return path + "[" + itoa(index) + "]"
}

func itoa(value int) string {
	digits := "0123456789"
	if value == 0 {
		return "0"
	}
	out := ""
	negative := value < 0
	if negative {
		value = -value
	}
	for value > 0 {
		out = string(digits[value%10]) + out
		value /= 10
	}
	if negative {
		return "-" + out
	}
	return out
}

func TestGoldenDeterministic(t *testing.T) {
	payload := loadGolden(t, "deterministic.json")
	model := decodeModel(t, payload["model"])
	settings := decodeSettings(t, payload["settings"])
	overrides := decodeOverrides(t, payload["overrides"])
	expectedResult := payload["result"].(map[string]any)

	result, err := ProjectFinancialModel(model, settings, overrides, nil)
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	if *updateGolden {
		payload["result"] = mergeGoldenValues(payload["result"], toAny(t, result))
		writeGoldenResult(t, "deterministic.json", payload)
		return
	}
	compareValues(t, "result", expectedResult, toAny(t, result))
}

func TestGoldenCheckpoints(t *testing.T) {
	payload := loadGolden(t, "checkpoints.json")
	model := decodeModel(t, payload["model"])
	settings := decodeSettings(t, payload["settings"])
	overrides := decodeOverrides(t, payload["overrides"])

	path, result, err := ProjectRawFinancialModel(model, settings, overrides, nil)
	if err != nil {
		t.Fatalf("project raw: %v", err)
	}
	if *updateGolden {
		payload["result"] = mergeGoldenValues(payload["result"], toAny(t, result))
		payload["path"] = mergeGoldenValues(payload["path"], map[string]any{
			"rows":              toAny(t, path.Rows),
			"transactionEvents": toAny(t, path.TransactionEvents),
		})
		writeGoldenResult(t, "checkpoints.json", payload)
		return
	}
	compareValues(t, "result", payload["result"], toAny(t, result))

	// Path-specific checks: recorded-history rows and transaction events.
	expectedPath := payload["path"].(map[string]any)
	compareValues(t, "path.transactionEvents", expectedPath["transactionEvents"], toAny(t, path.TransactionEvents))
	compareValues(t, "path.rows", expectedPath["rows"], toAny(t, path.Rows))
}

func TestGoldenPayroll(t *testing.T) {
	payload := loadGolden(t, "payroll.json")
	model := decodeModel(t, payload["model"])
	settings := decodeSettings(t, payload["settings"])
	overrides := decodeOverrides(t, payload["overrides"])
	result, err := ProjectFinancialModel(model, settings, overrides, nil)
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	if *updateGolden {
		payload["result"] = mergeGoldenValues(payload["result"], toAny(t, result))
		writeGoldenResult(t, "payroll.json", payload)
		return
	}
	compareValues(t, "result", payload["result"], toAny(t, result))
}

func TestGoldenStochasticSeeded(t *testing.T) {
	payload := loadGolden(t, "stochastic.json")
	model := decodeModel(t, payload["model"])
	settings := decodeSettings(t, payload["settings"])
	overrides := decodeOverrides(t, payload["overrides"])
	configRaw := payload["config"].(map[string]any)
	seed := int64(configRaw["seed"].(float64))
	config := types.StochasticConfig{RunCount: int(configRaw["runCount"].(float64)), Seed: &seed}

	result, err := StochasticProjection(context.Background(), model, settings, overrides, config, nil)
	if err != nil {
		t.Fatalf("stochastic: %v", err)
	}
	if *updateGolden {
		payload["result"] = mergeGoldenValues(payload["result"], toAny(t, result))
		writeGoldenResult(t, "stochastic.json", payload)
		return
	}
	compareValues(t, "result.bands", payload["result"].(map[string]any)["bands"], toAny(t, result.Bands))
	compareValues(t, "result.milestones", payload["result"].(map[string]any)["milestones"], toAny(t, result.Milestones))
	compareValues(t, "result.evaluations", payload["result"].(map[string]any)["evaluations"], toAny(t, result.Evaluations))
}
