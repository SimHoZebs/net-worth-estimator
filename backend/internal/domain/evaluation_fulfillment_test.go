package domain

import (
	"reflect"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func TestDiagnoseFulfillmentConfigTimelineMissingTransaction(t *testing.T) {
	timeline := &types.EvaluationTimeline{
		EffectiveModel: types.FinancialModel{
			Transactions: []types.Transaction{{ID: "tx-kept"}},
		},
	}
	diagnostics := diagnoseFulfillmentConfigTimeline(
		timeline,
		types.TransactionFulfillmentConfig{TransactionIDs: []string{"tx-gone"}},
	)
	if len(diagnostics) != 1 {
		t.Fatalf("diagnostics = %+v, want one missing-transaction warning", diagnostics)
	}
	diagnostic := diagnostics[0]
	if diagnostic.Code != "transaction-fulfillment.transaction.missing" {
		t.Fatalf("code = %q", diagnostic.Code)
	}
	if diagnostic.Severity != "warning" {
		t.Fatalf("severity = %q", diagnostic.Severity)
	}
	if diagnostic.Message != "A selected transaction no longer exists." {
		t.Fatalf("message = %q, want no transaction id in the message", diagnostic.Message)
	}
	if !reflect.DeepEqual(diagnostic.RelatedTransactionIDs, []string{"tx-gone"}) {
		t.Fatalf("relatedTransactionIds = %v, want structured id preserved", diagnostic.RelatedTransactionIDs)
	}
}
