package domain

import (
	"strings"
	"testing"
)

// TestValidateEvaluationConfigMatchesWritePath pins that the import-path
// decode shares the write path's parser and diagnostics: a malformed config
// errors identically on write (model validation) and import.
func TestValidateEvaluationConfigMatchesWritePath(t *testing.T) {
	cases := []struct {
		kind    string
		config  any
		wantErr string
	}{
		{"transactionFulfillment", "nope", "Transaction fulfillment configuration must be an object."},
		{"transactionFulfillment", map[string]any{"transactionIds": []any{1.0}}, "Transaction fulfillment transactionIds must be null or an array of IDs."},
		{"cycleFulfillment", map[string]any{}, "Cycle fulfillment must list at least one account."},
		{"accountBalance", "nope", "Account balance target must be an object."},
		{"netWorthThreshold", "nope", "Net worth threshold target must be a finite number."},
		{"financialIndependence", map[string]any{}, "Financial independence configuration is invalid."},
		{"whatIf", []any{}, "What-if config must be an object."},
		{"plannedPurchases", map[string]any{"extra": true}, "Planned purchases config must be an empty object."},
	}
	for _, c := range cases {
		err := ValidateEvaluationConfig(c.kind, c.config)
		if err == nil || !strings.Contains(err.Error(), c.wantErr) {
			t.Errorf("ValidateEvaluationConfig(%q) = %v, want error containing %q", c.kind, err, c.wantErr)
		}
	}
	if err := ValidateEvaluationConfig("unknown-kind", "anything"); err != nil {
		t.Errorf("ValidateEvaluationConfig(unknown kind) = %v, want nil", err)
	}
}
