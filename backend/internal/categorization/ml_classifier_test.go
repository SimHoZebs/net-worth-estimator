package categorization

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/judgment"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

type stubSession struct {
	judgments []types.AnalysisJudgment
	err       error
	evaluate  func(context.Context, []types.AnalysisJudgmentInput) ([]types.AnalysisJudgment, error)
}

func (s stubSession) Revision() string { return "stub" }

func (s stubSession) Evaluate(ctx context.Context, requests []types.AnalysisJudgmentInput) ([]types.AnalysisJudgment, error) {
	if s.evaluate != nil {
		return s.evaluate(ctx, requests)
	}
	return s.judgments, s.err
}

type stubProvider struct {
	session judgment.Session
	err     error
}

func (p stubProvider) Open(context.Context, judgment.FeedbackSource) (judgment.Session, error) {
	return p.session, p.err
}

func supportedJudgments(requests []types.AnalysisJudgmentInput, decision, strength string) []types.AnalysisJudgment {
	judgments := make([]types.AnalysisJudgment, len(requests))
	for index, request := range requests {
		judgments[index] = types.AnalysisJudgment{RequestID: request.ID, Status: "ready", Decision: decision, Strength: strength}
	}
	return judgments
}

func TestMLClassifierMapsStrongSupportedJudgments(t *testing.T) {
	input := Input{TransactionID: "txn-ml", Name: "SHELL OIL", Direction: "out"}
	requests := CategoryJudgmentRequests(input)
	provider := stubProvider{session: stubSession{judgments: supportedJudgments(requests, "supported", "strong")}}
	results, err := NewMLClassifier(provider).Classify(context.Background(), []Input{input})
	if err != nil {
		t.Fatal(err)
	}
	got, ok := results["txn-ml"]
	// Both the transportation group and its gas leaf are supported; the
	// leaf is preferred over its own group.
	if !ok || got.Category != types.CategoryTransportationGas {
		t.Fatalf("results=%+v", results)
	}
	if got.Producer != "ml-categories-v2" {
		t.Fatalf("producer=%q", got.Producer)
	}
}

func TestMLClassifierIgnoresWeakJudgments(t *testing.T) {
	input := Input{TransactionID: "txn-weak", Name: "SHELL OIL", Direction: "out"}
	requests := CategoryJudgmentRequests(input)
	provider := stubProvider{session: stubSession{judgments: supportedJudgments(requests, "uncertain", "moderate")}}
	results, err := NewMLClassifier(provider).Classify(context.Background(), []Input{input})
	if err != nil {
		t.Fatal(err)
	}
	if got := results["txn-weak"]; got.Outcome != OutcomeEvaluated || got.Category != "" {
		t.Fatalf("weak judgment was not terminal: %+v", results)
	}
}

func TestMLClassifierUnsupportedIsTerminalEvaluated(t *testing.T) {
	input := Input{TransactionID: "txn-unsupported", Name: "SHELL OIL", Direction: "out"}
	requests := CategoryJudgmentRequests(input)
	provider := stubProvider{session: stubSession{judgments: supportedJudgments(requests, "unsupported", "strong")}}
	results, err := NewMLClassifier(provider).Classify(context.Background(), []Input{input})
	if err != nil {
		t.Fatal(err)
	}
	if got := results[input.TransactionID]; got.Outcome != OutcomeEvaluated || got.Category != "" {
		t.Fatalf("unsupported outcome=%+v", got)
	}
}

// judgmentsByKind builds one judgment per request: pending kinds are
// pending, kinds in supported are ready supported strong, and every other
// kind is ready unsupported strong.
func judgmentsByKind(requests []types.AnalysisJudgmentInput, supported, pending map[string]bool) []types.AnalysisJudgment {
	judgments := make([]types.AnalysisJudgment, len(requests))
	for index, request := range requests {
		kind := strings.TrimPrefix(request.Kind, "category:")
		switch {
		case pending[kind]:
			judgments[index] = types.AnalysisJudgment{RequestID: request.ID, Status: "pending"}
		case supported[kind]:
			judgments[index] = types.AnalysisJudgment{RequestID: request.ID, Status: "ready", Decision: "supported", Strength: "strong"}
		default:
			judgments[index] = types.AnalysisJudgment{RequestID: request.ID, Status: "ready", Decision: "unsupported", Strength: "strong"}
		}
	}
	return judgments
}

// TestMLClassifierPerKindDeferral: deferral is per kind, scoped to the
// group hierarchy. A pending leaf never blocks its ready group and a
// pending group never blocks its ready leaf; a pending kind of an earlier
// group blocks a later group's pick, while a pending kind of a later group
// cannot outrank an earlier pick.
func TestMLClassifierPerKindDeferral(t *testing.T) {
	shell := Input{TransactionID: "txn-shell", Name: "SHELL OIL", Direction: "out"}
	mixed := Input{TransactionID: "txn-mixed", Name: "NETFLIX WHOLE FOODS", Direction: "out"}
	for _, tc := range []struct {
		name      string
		input     Input
		supported map[string]bool
		pending   map[string]bool
		want      string
		outcome   string
	}{
		{"pending leaf does not block ready group", shell, map[string]bool{types.CategoryTransportation: true}, map[string]bool{types.CategoryTransportationGas: true}, types.CategoryTransportation, OutcomeAssigned},
		{"pending group does not block ready leaf", shell, map[string]bool{types.CategoryTransportationGas: true}, map[string]bool{types.CategoryTransportation: true}, types.CategoryTransportationGas, OutcomeAssigned},
		{"pending earlier group blocks later pick", mixed, map[string]bool{types.CategoryFoodAndDrinkGroceries: true}, map[string]bool{types.CategoryEntertainment: true}, "", OutcomeDeferred},
		{"pending leaf of earlier group blocks later pick", mixed, map[string]bool{types.CategoryFoodAndDrinkGroceries: true}, map[string]bool{types.CategoryEntertainmentStreaming: true}, "", OutcomeDeferred},
		{"pending later group does not block earlier pick", mixed, map[string]bool{types.CategoryEntertainmentStreaming: true}, map[string]bool{types.CategoryFoodAndDrink: true}, types.CategoryEntertainmentStreaming, OutcomeAssigned},
		{"all kinds pending defers", shell, nil, map[string]bool{types.CategoryTransportation: true, types.CategoryTransportationGas: true}, "", OutcomeDeferred},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requests := CategoryJudgmentRequests(tc.input)
			judgments := judgmentsByKind(requests, tc.supported, tc.pending)
			results, err := NewMLClassifier(stubProvider{session: stubSession{judgments: judgments}}).Classify(context.Background(), []Input{tc.input})
			if err != nil {
				t.Fatal(err)
			}
			got := results[tc.input.TransactionID]
			if got.Outcome != tc.outcome || got.Category != tc.want {
				t.Fatalf("outcome=%+v want %s/%q", got, tc.outcome, tc.want)
			}
			if tc.outcome == OutcomeDeferred && got.ProblemCode != types.TransactionCategoryProblemProvider {
				t.Fatalf("deferred outcome=%+v", got)
			}
		})
	}
}

// TestCategorySelectionOrderCoversAllKeysOnce: the selection order names
// every supported key exactly once, each leaf before its own group, and
// the groups in CategoryKeys display order. Driven from
// types.AllCategoryKeys so a new key cannot silently miss selection.
func TestCategorySelectionOrderCoversAllKeysOnce(t *testing.T) {
	rank := categorySelectionRank()
	if len(categorySelectionOrder) != len(types.AllCategoryKeys) {
		t.Fatalf("selection order has %d keys, AllCategoryKeys has %d", len(categorySelectionOrder), len(types.AllCategoryKeys))
	}
	seen := map[string]bool{}
	for _, key := range types.AllCategoryKeys {
		if seen[key] {
			t.Fatalf("key %s appears twice in selection order", key)
		}
		seen[key] = true
		index, ok := rank[key]
		if !ok {
			t.Fatalf("key %s missing from selection order", key)
		}
		_ = index
	}
	for key, group := range types.CategoryLeaves {
		if rank[key] >= rank[group] {
			t.Fatalf("leaf %s (rank %d) does not precede its group %s (rank %d)", key, rank[key], group, rank[group])
		}
	}
	previous := -1
	for _, group := range types.CategoryKeys {
		if rank[group] <= previous {
			t.Fatalf("group %s does not follow CategoryKeys order", group)
		}
		previous = rank[group]
	}
}

func TestMLClassifierDefersMalformedBatches(t *testing.T) {
	input := Input{TransactionID: "txn-malformed", Name: "NETFLIX WHOLE FOODS", Direction: "out"}
	requests := CategoryJudgmentRequests(input)
	if len(requests) < 2 {
		t.Fatalf("expected competing requests, got %d", len(requests))
	}
	for _, test := range []struct {
		name      string
		judgments []types.AnalysisJudgment
	}{
		{name: "partial cardinality", judgments: supportedJudgments(requests[:len(requests)-1], "supported", "strong")},
		{name: "duplicate IDs", judgments: func() []types.AnalysisJudgment {
			judgments := supportedJudgments(requests, "supported", "strong")
			judgments[1].RequestID = judgments[0].RequestID
			return judgments
		}()},
		{name: "overlong reason", judgments: func() []types.AnalysisJudgment {
			judgments := supportedJudgments(requests, "supported", "strong")
			judgments[0].Reason = strings.Repeat("x", 2001)
			return judgments
		}()},
		{name: "empty strength", judgments: func() []types.AnalysisJudgment {
			judgments := supportedJudgments(requests, "supported", "strong")
			judgments[0].Strength = ""
			return judgments
		}()},
		{name: "unmatched ID", judgments: func() []types.AnalysisJudgment {
			judgments := supportedJudgments(requests, "supported", "strong")
			judgments[0].RequestID = "not-requested"
			return judgments
		}()},
	} {
		t.Run(test.name, func(t *testing.T) {
			results, err := NewMLClassifier(stubProvider{session: stubSession{judgments: test.judgments}}).Classify(context.Background(), []Input{input})
			if err != nil {
				t.Fatal(err)
			}
			if got := results[input.TransactionID]; got.Outcome != OutcomeDeferred || got.ProblemCode != types.TransactionCategoryProblemProvider || got.Category != "" {
				t.Fatalf("malformed batch outcome=%+v", got)
			}
		})
	}
}

func TestMLClassifierPreservesEarlierChunkWhenLaterChunkFails(t *testing.T) {
	inputs := make([]Input, 51)
	for index := range inputs {
		inputs[index] = Input{TransactionID: fmt.Sprintf("txn-%03d", index), Name: "SHELL OIL", Direction: "out"}
	}
	if got := len(CategoryJudgmentRequests(inputs[0])); got != 2 {
		t.Fatalf("test input emitted %d requests, want 2 (group plus gas leaf)", got)
	}
	calls := 0
	session := stubSession{evaluate: func(_ context.Context, requests []types.AnalysisJudgmentInput) ([]types.AnalysisJudgment, error) {
		calls++
		if calls == 1 {
			return supportedJudgments(requests, "supported", "strong"), nil
		}
		return nil, errors.New("later provider failure")
	}}
	results, err := NewMLClassifier(stubProvider{session: session}).Classify(context.Background(), inputs)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("Evaluate calls=%d, want 2", calls)
	}
	if got := results[inputs[0].TransactionID]; got.Outcome != OutcomeAssigned || got.Category != types.CategoryTransportationGas {
		t.Fatalf("earlier successful chunk=%+v", got)
	}
	if got := results[inputs[50].TransactionID]; got.Outcome != OutcomeDeferred || got.ProblemCode != types.TransactionCategoryProblemProvider {
		t.Fatalf("later failed chunk=%+v", got)
	}
}

func TestMLClassifierCancellationDuringEvaluationRemainsAnError(t *testing.T) {
	input := Input{TransactionID: "txn-cancel-evaluate", Name: "SHELL OIL", Direction: "out"}
	ctx, cancel := context.WithCancel(context.Background())
	session := stubSession{evaluate: func(context.Context, []types.AnalysisJudgmentInput) ([]types.AnalysisJudgment, error) {
		cancel()
		return nil, errors.New("provider stopped")
	}}
	if _, err := NewMLClassifier(stubProvider{session: session}).Classify(ctx, []Input{input}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation error=%v", err)
	}
}

func TestMLClassifierTiebreaksByCategoryOrder(t *testing.T) {
	input := Input{TransactionID: "txn-tie", Name: "NETFLIX WHOLE FOODS", Direction: "out"}
	requests := CategoryJudgmentRequests(input)
	if len(requests) < 2 {
		t.Fatalf("expected competing requests, got %+v", requests)
	}
	provider := stubProvider{session: stubSession{judgments: supportedJudgments(requests, "supported", "strong")}}
	results, err := NewMLClassifier(provider).Classify(context.Background(), []Input{input})
	if err != nil {
		t.Fatal(err)
	}
	// ENTERTAINMENT precedes FOOD_AND_DRINK in CategoryKeys, and within
	// ENTERTAINMENT the streaming leaf precedes its group.
	if results["txn-tie"].Category != types.CategoryEntertainmentStreaming {
		t.Fatalf("results=%+v", results)
	}
}

func TestMLClassifierDefersProviderErrors(t *testing.T) {
	provider := stubProvider{err: errors.New("provider down: PRIVATE DESCRIPTOR")}
	results, err := NewMLClassifier(provider).Classify(context.Background(), []Input{{TransactionID: "txn-err", Name: "SHELL OIL", Direction: "out"}})
	if err != nil {
		t.Fatal(err)
	}
	got := results["txn-err"]
	if got.Outcome != OutcomeDeferred || got.ProblemCode != types.TransactionCategoryProblemProvider || got.Category != "" {
		t.Fatalf("provider failure=%+v", got)
	}
}

func TestMLClassifierNoRequestIsTerminalEvaluated(t *testing.T) {
	input := Input{TransactionID: "txn-empty", Name: "LOCAL SHOP", Direction: "out"}
	if len(CategoryJudgmentRequests(input)) != 0 {
		t.Fatal("test input unexpectedly emitted requests")
	}
	results, err := NewMLClassifier(stubProvider{err: errors.New("provider should not open")}).Classify(context.Background(), []Input{input})
	if err != nil {
		t.Fatal(err)
	}
	if got := results[input.TransactionID]; got.Outcome != OutcomeEvaluated || got.ProblemCode != "" {
		t.Fatalf("no-request outcome=%+v", got)
	}
}

func TestMLClassifierCancellationRemainsAnError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := NewMLClassifier(stubProvider{}).Classify(ctx, []Input{{TransactionID: "txn-cancel", Name: "SHELL OIL", Direction: "out"}}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation error=%v", err)
	}
}

func TestMLClassifierProviderTimeoutIsDeferred(t *testing.T) {
	provider := stubProvider{err: fmt.Errorf("provider timeout: %w", context.DeadlineExceeded)}
	results, err := NewMLClassifier(provider).Classify(context.Background(), []Input{{TransactionID: "txn-timeout", Name: "SHELL OIL", Direction: "out"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := results["txn-timeout"]; got.Outcome != OutcomeDeferred || got.ProblemCode != types.TransactionCategoryProblemProvider {
		t.Fatalf("provider timeout=%+v", got)
	}
}

func TestCompositeClassifierFallsBackOnMLError(t *testing.T) {
	composite := CompositeClassifier{
		ML:      NewMLClassifier(stubProvider{err: errors.New("provider down")}),
		Keyword: KeywordClassifier{},
	}
	if composite.Version() != "composite/ml-categories-v2+keyword-v5" {
		t.Fatalf("version=%q", composite.Version())
	}
	results, err := composite.Classify(context.Background(), []Input{{TransactionID: "txn-kw", Name: "SHELL OIL", Direction: "out"}})
	if err != nil {
		t.Fatal(err)
	}
	got, ok := results["txn-kw"]
	if !ok || got.Category != types.CategoryTransportationGas || got.Producer != "keyword-v5" {
		t.Fatalf("results=%+v", results)
	}
}

func TestCompositeClassifierCancellationRemainsAnError(t *testing.T) {
	composite := CompositeClassifier{
		ML:      NewMLClassifier(stubProvider{}),
		Keyword: KeywordClassifier{},
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := composite.Classify(ctx, []Input{{TransactionID: "txn-ml", Name: "QFC #5881", Direction: "out"}}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation error=%v", err)
	}
}

func TestCompositeClassifierDefinesEveryOutcomeOnMLError(t *testing.T) {
	composite := CompositeClassifier{
		ML:      NewMLClassifier(stubProvider{err: errors.New("provider down")}),
		Keyword: KeywordClassifier{},
	}
	inputs := []Input{
		{TransactionID: "txn-kw", Name: "SHELL OIL", Direction: "out"},
		{TransactionID: "txn-ml", Name: "CHICKEN PLACE", Direction: "out"},
		{TransactionID: "txn-empty", Name: "LOCAL SHOP", Direction: "out"},
	}
	results, err := composite.Classify(context.Background(), inputs)
	if err != nil {
		t.Fatal(err)
	}
	if got := results["txn-kw"]; got.Outcome != OutcomeAssigned || got.Category != types.CategoryTransportationGas {
		t.Fatalf("keyword answer=%+v", got)
	}
	if got := results["txn-ml"]; got.Outcome != OutcomeDeferred || got.ProblemCode != types.TransactionCategoryProblemProvider {
		t.Fatalf("provider failure=%+v", got)
	}
	if got := results["txn-empty"]; got.Outcome != OutcomeEvaluated {
		t.Fatalf("no-request outcome=%+v", got)
	}
}

func TestCompositeClassifierBackfillsSkippedTransactions(t *testing.T) {
	inputs := []Input{
		{TransactionID: "txn-kw", Name: "SHELL OIL", Direction: "out"},
		{TransactionID: "txn-ml", Name: "CHICKEN PLACE", Direction: "out"},
	}
	requests := CategoryJudgmentRequests(inputs[1])
	var judgments []types.AnalysisJudgment
	for _, request := range requests {
		judgments = append(judgments, types.AnalysisJudgment{RequestID: request.ID, Status: "ready", Decision: "supported", Strength: "strong"})
	}
	composite := CompositeClassifier{
		ML:      NewMLClassifier(stubProvider{session: stubSession{judgments: judgments}}),
		Keyword: KeywordClassifier{},
	}
	results, err := composite.Classify(context.Background(), inputs)
	if err != nil {
		t.Fatal(err)
	}
	if got := results["txn-kw"]; got.Category != types.CategoryTransportationGas || got.Producer != "keyword-v5" {
		t.Fatalf("keyword answer=%+v", results)
	}
	if got := results["txn-ml"]; got.Category != types.CategoryFoodAndDrinkDiningOut || got.Producer != "ml-categories-v2" {
		t.Fatalf("ml backfill=%+v", results)
	}
}

func TestCompositeClassifierNeverReplacesKeywordAnswers(t *testing.T) {
	// NETFLIX WHOLE FOODS is claimed by both sides with different answers:
	// keywords match WHOLE FOODS before the entertainment branch, while the
	// learner with all-supported judgments picks ENTERTAINMENT first in
	// CategoryKeys order. Only keyword-first keeps the groceries leaf here; the
	// old ML-first order returns ENTERTAINMENT and fails this test.
	input := Input{TransactionID: "txn-both", Name: "NETFLIX WHOLE FOODS", Direction: "out"}
	var judgments []types.AnalysisJudgment
	for _, request := range CategoryJudgmentRequests(input) {
		judgments = append(judgments, types.AnalysisJudgment{RequestID: request.ID, Status: "ready", Decision: "supported", Strength: "strong"})
	}
	composite := CompositeClassifier{
		ML:      NewMLClassifier(stubProvider{session: stubSession{judgments: judgments}}),
		Keyword: KeywordClassifier{},
	}
	results, err := composite.Classify(context.Background(), []Input{input})
	if err != nil {
		t.Fatal(err)
	}
	if got := results["txn-both"]; got.Category != types.CategoryFoodAndDrinkGroceries || got.Producer != "keyword-v5" {
		t.Fatalf("keyword answer replaced=%+v", results)
	}
}
