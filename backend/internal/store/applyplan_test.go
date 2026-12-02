package store

import (
	"reflect"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// TestMergeStoredLifecyclePreservesServerOwnedFields pins the lifecycle-merge
// half of the shared apply rules: authorship, settlement state, and execution
// order survive a reviewed import.
func TestMergeStoredLifecyclePreservesServerOwnedFields(t *testing.T) {
	source := "checking"
	candidate := &types.FinancialModel{
		Transactions: []types.Transaction{{ID: "t", Name: "Edited", SourceAccountID: &source, Pending: false, Void: false, ExecutionOrder: 0}},
		Checkpoints:  []types.Checkpoint{{AccountID: "checking", Balance: 1, ObservedAt: 5, Source: "user"}},
	}
	current := &types.FinancialModel{
		Transactions: []types.Transaction{{ID: "t", Name: "Stored", SourceAccountID: &source, Pending: true, Void: true, ExecutionOrder: 7, Source: "banksync"}},
		Checkpoints:  []types.Checkpoint{{AccountID: "checking", Balance: 2, ObservedAt: 5, Source: "banksync"}},
	}
	MergeStoredLifecycle(candidate, current)
	got := candidate.Transactions[0]
	if got.Name != "Edited" || got.Source != "banksync" || !got.Pending || !got.Void || got.ExecutionOrder != 7 {
		t.Fatalf("transaction lifecycle = %+v, want authored name with stored lifecycle", got)
	}
	if candidate.Checkpoints[0].Source != "banksync" || candidate.Checkpoints[0].Balance != 1 {
		t.Fatalf("checkpoint = %+v, want authored balance with stored source", candidate.Checkpoints[0])
	}
	MergeStoredLifecycle(candidate, nil)
}

// TestCheckpointMergeKeyIsStable pins the merge-key contract both import
// lifecycle-merge and sync remerge rely on: account plus exact instant,
// with a separator that cannot occur in either part.
func TestCheckpointMergeKeyIsStable(t *testing.T) {
	if got := CheckpointMergeKey("checking", 5); got != "checking\x005" {
		t.Fatalf("CheckpointMergeKey = %q, want stable account+instant form", got)
	}
}

// TestRestoreDocumentOrderAnchorsFromTheEnd pins the order-restoration half
// of the shared apply rules: each move anchors before its successor.
func TestRestoreDocumentOrderAnchorsFromTheEnd(t *testing.T) {
	var moves [][2]string
	err := RestoreDocumentOrder([]string{"a", "b", "c"}, func(id, beforeID string) error {
		moves = append(moves, [2]string{id, beforeID})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	want := [][2]string{{"c", ""}, {"b", "c"}, {"a", "b"}}
	if !reflect.DeepEqual(moves, want) {
		t.Fatalf("moves = %v, want %v", moves, want)
	}
}

// TestDecodeEvaluationConfigMapSharesWritePathDiagnostics pins that import
// decode reports the write path's kind-specific diagnostics.
func TestDecodeEvaluationConfigMapSharesWritePathDiagnostics(t *testing.T) {
	if _, err := DecodeEvaluationConfigMap("transactionFulfillment", "nope"); err == nil {
		t.Fatal("non-object fulfillment config returned no error")
	} else if got := err.Error(); got != "Transaction fulfillment configuration must be an object." {
		t.Fatalf("error = %q, want the write path diagnostic", got)
	}
	decoded, err := DecodeEvaluationConfigMap("transactionFulfillment", map[string]any{"transactionIds": []any{"a", "a", "b"}})
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := decoded["transactionIds"]; !ok || got == nil {
		t.Fatalf("decoded = %+v, want the stored object form", decoded)
	}
	if empty, err := DecodeEvaluationConfigMap("transactionFulfillment", nil); err != nil || len(empty) != 0 {
		t.Fatalf("nil config = %+v, %v, want empty object", empty, err)
	}
}
