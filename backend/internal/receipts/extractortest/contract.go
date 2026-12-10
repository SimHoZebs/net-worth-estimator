// Package extractortest provides the shared conformance gate for source adapters.
package extractortest

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/receipts"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Run exercises the consumer-owned result and cancellation contracts. Adapter
// tests additionally cover translation of their source-specific error cases.
func Run(t *testing.T, adapter receipts.ReceiptExtractor, input receipts.ExtractionInput) {
	t.Helper()
	t.Run("normalized-result", func(t *testing.T) {
		result, err := adapter.Extract(context.Background(), input)
		if err != nil {
			t.Fatal(err)
		}
		// Adapters must emit item categories verbatim, before validation
		// trims them: an assignable key or empty, with no surrounding
		// whitespace for the service to hide.
		for _, item := range result.Details.Items {
			if item.Category != strings.TrimSpace(item.Category) || (item.Category != "" && !types.AssignableCategory(item.Category)) {
				t.Fatalf("adapter returned non-verbatim item category %q", item.Category)
			}
		}
		if err := types.ValidateReceiptDetails(result.Details); err != nil {
			t.Fatal(err)
		}
		if result.Confidence != nil && (math.IsNaN(*result.Confidence) || *result.Confidence < 0 || *result.Confidence > 1) {
			t.Fatal("invalid confidence")
		}
	})
	t.Run("cancellation", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := adapter.Extract(ctx, input)
		var failure *receipts.Error
		if !errors.Is(err, context.Canceled) && !(errors.As(err, &failure) && failure.Code == "canceled") {
			t.Fatalf("cancellation = %v", err)
		}
	})
}
