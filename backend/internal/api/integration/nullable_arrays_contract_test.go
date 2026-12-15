package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/analysis"
	"github.com/simhozebs/net-worth-estimator/backend/internal/categorization"
	"github.com/simhozebs/net-worth-estimator/backend/internal/receipts"
	receiptmock "github.com/simhozebs/net-worth-estimator/backend/internal/receipts/adapters/mock"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Nullable-array contract guard (audit finding 044, review D1): the wire
// contract marks arrays non-nullable except the named fields whose null
// carries meaning (destinations = the external counterparty, Safe
// Spending selection lists = automatic selection, fulfillment
// transactionIds = all transactions). Representative empty responses are
// produced through the real handlers and builders, then walked: any
// array-typed field (per the committed snapshot) that encodes null and is
// not on the allowlist fails the test, so a producer that regresses to a
// nil slice is caught here instead of in the generated client types.

type arrayFieldKinds struct {
	nonNullable map[string]bool
	contested   map[string]bool
}

// nullableArrayAllowlists are the only fields whose null is meaningful.
// destinations is nullable on stored rows and write bodies; transactionIds
// is nullable only inside an evaluation config (null = every transaction)
// and non-nullable on evidence rows, so its allowlist is path-scoped.
var nullableArrayFields = map[string]bool{
	"destinations":      true,
	"cardAccountIds":    true,
	"cashAccountIds":    true,
	"incomeScheduleIds": true,
	"billScheduleIds":   true,
}

// snapshotArrayFields classifies every array-typed property name in the
// committed snapshot as non-nullable, nullable-only, or contested (both
// shapes exist under the same name in different schemas).
func snapshotArrayFields(t *testing.T) arrayFieldKinds {
	t.Helper()
	path := filepath.Join("..", "..", "..", "..", "frontend", "openapi.snapshot.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read snapshot %s: %v", path, err)
	}
	var spec any
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	nullable := map[string]bool{}
	nonNullable := map[string]bool{}
	var walk func(node any)
	var classify func(schema map[string]any) (array, isNullable bool)
	classify = func(schema map[string]any) (bool, bool) {
		array, isNullable := false, false
		switch typ := schema["type"].(type) {
		case []any:
			for _, item := range typ {
				switch item {
				case "array":
					array = true
				case "null":
					isNullable = true
				}
			}
		case string:
			array = typ == "array"
			isNullable = typ == "null"
		}
		if schema["nullable"] == true {
			isNullable = true
		}
		for _, key := range []string{"anyOf", "oneOf"} {
			subs, _ := schema[key].([]any)
			for _, sub := range subs {
				subMap, _ := sub.(map[string]any)
				subArray, subNullable := classify(subMap)
				array = array || subArray
				isNullable = isNullable || subNullable
			}
		}
		return array, isNullable
	}
	walk = func(node any) {
		switch value := node.(type) {
		case map[string]any:
			if props, ok := value["properties"].(map[string]any); ok {
				for name, prop := range props {
					propMap, _ := prop.(map[string]any)
					array, isNullable := classify(propMap)
					if !array {
						continue
					}
					if isNullable {
						nullable[name] = true
					} else {
						nonNullable[name] = true
					}
				}
			}
			for _, child := range value {
				walk(child)
			}
		case []any:
			for _, child := range value {
				walk(child)
			}
		}
	}
	walk(spec)
	kinds := arrayFieldKinds{nonNullable: map[string]bool{}, contested: map[string]bool{}}
	for name := range nonNullable {
		if nullable[name] {
			kinds.contested[name] = true
		} else {
			kinds.nonNullable[name] = true
		}
	}
	return kinds
}

func assertNoArrayNulls(t *testing.T, kinds arrayFieldKinds, label string, raw []byte) {
	t.Helper()
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("%s: decode response: %v", label, err)
	}
	var walk func(node any, path string)
	walk = func(node any, path string) {
		switch value := node.(type) {
		case map[string]any:
			for key, child := range value {
				childPath := path + "." + key
				if child == nil {
					if kinds.nonNullable[key] {
						t.Errorf("%s: %s encodes null but is a non-nullable array", label, childPath)
					} else if kinds.contested[key] && !arrayNullAllowed(key, childPath) {
						t.Errorf("%s: %s encodes null and is not an allowed nullable array", label, childPath)
					}
					continue
				}
				walk(child, childPath)
			}
		case []any:
			for i, child := range value {
				walk(child, path+"["+itoa(i)+"]")
			}
		}
	}
	walk(decoded, label)
}

func arrayNullAllowed(field, path string) bool {
	if nullableArrayFields[field] {
		return true
	}
	if field == "transactionIds" && strings.Contains(path, ".config.") {
		return true
	}
	return false
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	digits := ""
	for i > 0 {
		digits = string(rune('0'+i%10)) + digits
		i /= 10
	}
	return digits
}

// itemlessExtractor returns a valid extraction with no items and no
// diagnostics, the legacy shape whose lists decode as nil.
type itemlessExtractor struct{}

func (itemlessExtractor) Extract(ctx context.Context, _ receipts.ExtractionInput) (receipts.ExtractionResult, error) {
	if err := ctx.Err(); err != nil {
		return receipts.ExtractionResult{}, err
	}
	total := int64(1234)
	return receipts.ExtractionResult{Details: types.ReceiptDetails{Merchant: "Corner Store", Date: "2026-10-20", Currency: "USD", TotalCents: &total}}, nil
}

func TestNoArrayValuedNullsInEmptyResponses(t *testing.T) {
	kinds := snapshotArrayFields(t)

	t.Run("statement read and payment suggestion", func(t *testing.T) {
		database := openAPIStore(t)
		handler := New(database, Config{})
		checking := createStatementTestAccount(t, handler, "Checking", "cash")
		card := createDerivedCard(t, handler, 31, -100.30, "2026-01-31")
		saveDueTerms(t, handler, card, 20)
		payment := createStatementTestRecord(t, handler, `{"name":"Card payoff","sourceAccountId":"`+checking+`","destinations":["`+card+`"],"amount":{"resolver":"expression","config":{"expression":"60.20"},"inputs":{}},"date":"2026-01-31","enabled":true}`)

		reads := doRowRequest(t, handler, http.MethodGet, "/v1/card-statements?accountId="+card, "")
		if reads.Code != http.StatusOK {
			t.Fatalf("statements status = %d: %s", reads.Code, reads.Body.String())
		}
		assertNoArrayNulls(t, kinds, "statements", reads.Body.Bytes())
		if !strings.Contains(reads.Body.String(), `"allocations":[]`) {
			t.Fatalf("statement allocations must encode [] not null: %s", reads.Body.String())
		}

		suggestions := doRowRequest(t, handler, http.MethodGet, "/v1/transactions/"+payment+"/statement-payment-suggestions", "")
		if suggestions.Code != http.StatusOK {
			t.Fatalf("suggestions status = %d: %s", suggestions.Code, suggestions.Body.String())
		}
		assertNoArrayNulls(t, kinds, "suggestions", suggestions.Body.Bytes())
	})

	t.Run("income finding judgment input", func(t *testing.T) {
		day := func(year int, month time.Month, d int) int64 {
			return time.Date(year, month, d, 12, 0, 0, 0, time.UTC).Unix()
		}
		tx := func(id, description string, stamp int64) types.AnalysisTransaction {
			return types.AnalysisTransaction{
				TransactionID:  id,
				AccountID:      "bank",
				SourceProvider: "simplefin",
				Facts: types.TransactionFacts{
					Description: description, Amount: "2000.00", Currency: "USD",
					PostedTime: stamp, OccurredAt: stamp, Metadata: map[string]string{},
				},
			}
		}
		detections, err := (analysis.PaymentPatterns{}).Analyze(context.Background(), types.AnalysisSnapshot{
			UserID: "u1",
			Transactions: []types.AnalysisTransaction{
				tx("a", "ACME PAYROLL", day(2026, 1, 2)),
				tx("b", "ACME PAYROLL DEPT", day(2026, 1, 16)),
				tx("c", "ACME PAYROLL", day(2026, 1, 30)),
				tx("d", "ACME PAYROLL", day(2026, 2, 13)),
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(detections) == 0 || detections[0].JudgmentInput == nil {
			t.Fatalf("income detections = %+v, want judgment input", detections)
		}
		raw, err := json.Marshal(detections)
		if err != nil {
			t.Fatal(err)
		}
		assertNoArrayNulls(t, kinds, "income findings", raw)
		if !strings.Contains(string(raw), `"excludeSignals":[]`) {
			t.Fatalf("income excludeSignals must encode [] not null: %s", raw)
		}

		requests := categorization.CategoryJudgmentRequests(categorization.Input{
			TransactionID: "tx-rent",
			Name:          "RENT PAYMENT",
			Direction:     "out",
			Facts: &types.TransactionFacts{
				Description: "RENT PAYMENT", Amount: "-1200.00", Currency: "USD",
				PostedTime: day(2026, 1, 15), OccurredAt: day(2026, 1, 15),
				Metadata: map[string]string{},
			},
		})
		if len(requests) == 0 {
			t.Fatal("category requests empty, want rent requests")
		}
		rawRequests, err := json.Marshal(requests)
		if err != nil {
			t.Fatal(err)
		}
		assertNoArrayNulls(t, kinds, "category requests", rawRequests)
	})

	t.Run("itemless receipt view", func(t *testing.T) {
		source, err := receipts.NewSource(types.ReceiptProvenance{Producer: "guard", Version: "1"}, itemlessExtractor{})
		if err != nil {
			t.Fatal(err)
		}
		db := receiptAPIStore(t)
		handler := New(db, Config{ReceiptSource: source})
		uploaded := decodeReceipt(t, receiptUpload(t, handler, receiptmock.SampleImage))
		extracted := receiptRequest(handler, "POST", "/v1/receipts/"+uploaded.ID+"/extract", nil)
		if extracted.Code != http.StatusOK {
			t.Fatalf("extract status = %d: %s", extracted.Code, extracted.Body.String())
		}
		assertNoArrayNulls(t, kinds, "extract response", extracted.Body.Bytes())
		view := receiptRequest(handler, "GET", "/v1/receipts/"+uploaded.ID, nil)
		if view.Code != http.StatusOK {
			t.Fatalf("get status = %d: %s", view.Code, view.Body.String())
		}
		assertNoArrayNulls(t, kinds, "receipt view", view.Body.Bytes())
		if !strings.Contains(view.Body.String(), `"items":[]`) {
			t.Fatalf("receipt items must encode [] not null: %s", view.Body.String())
		}
	})

	t.Run("empty saved model", func(t *testing.T) {
		handler := New(openAPIStore(t), Config{})
		response := doRowRequest(t, handler, http.MethodGet, "/v1/financial-model", "")
		if response.Code != http.StatusOK {
			t.Fatalf("model status = %d: %s", response.Code, response.Body.String())
		}
		assertNoArrayNulls(t, kinds, "empty model", response.Body.Bytes())
	})

	t.Run("empty projection result", func(t *testing.T) {
		handler := New(openAPIStore(t), Config{})
		model := stochasticTestModel()
		model.Schedules[0].Amount.Inputs = map[string]types.AmountInputBinding{}
		body, err := json.Marshal(projectionRequestBody{
			Model:    model,
			Settings: types.ProjectionRuntimeSettings{FallbackProjectionStartDate: "2026-06-01", HorizonYears: 1},
			Range:    fullSpanRange(),
		})
		if err != nil {
			t.Fatal(err)
		}
		response := doRowRequest(t, handler, http.MethodPost, "/v1/projections/deterministic", string(body))
		if response.Code != http.StatusOK {
			t.Fatalf("projection status = %d: %s", response.Code, response.Body.String())
		}
		assertNoArrayNulls(t, kinds, "empty projection", response.Body.Bytes())
	})
}
