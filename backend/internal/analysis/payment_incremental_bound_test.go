package analysis

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

type boundJudge struct{ requests int }

func (j *boundJudge) Evaluate(_ context.Context, inputs []types.AnalysisJudgmentInput) ([]types.AnalysisJudgment, error) {
	j.requests += len(inputs)
	out := make([]types.AnalysisJudgment, len(inputs))
	for i, request := range inputs {
		out[i] = types.AnalysisJudgment{
			RequestID: request.ID, Status: "ready", Decision: "supported",
			Strength: "strong", Reason: "Test supports this pattern.",
		}
	}
	return out, nil
}

func boundDay(month time.Month) int64 {
	return time.Date(2026, month, 5, 12, 0, 0, 0, time.UTC).Unix()
}

// boundHistory builds one monthly stream per merchant so the number of dirty
// streams is fully controlled by the test.
func boundHistory(streams int) []types.AnalysisTransaction {
	items := make([]types.AnalysisTransaction, 0, streams*3)
	for stream := 0; stream < streams; stream++ {
		merchant := fmt.Sprintf("PAYER%03d", stream)
		for i, month := range []time.Month{time.January, time.February, time.March} {
			items = append(items, types.AnalysisTransaction{
				TransactionID:  fmt.Sprintf("p%03d-%d", stream, i),
				AccountID:      "bank",
				SourceProvider: "simplefin",
				Facts: types.TransactionFacts{
					Description: merchant,
					Amount:      "100.00",
					Currency:    "USD",
					PostedTime:  boundDay(month),
					OccurredAt:  boundDay(month),
					Metadata:    map[string]string{},
				},
			})
		}
	}
	return items
}

func TestIncrementalDirtyStreamBound(t *testing.T) {
	for _, tc := range []struct {
		cached int
		want   int
	}{
		{0, 0}, {1, 0}, {2, 1}, {8, 4}, {99, 49}, {100, 50}, {101, 50}, {120, 50},
	} {
		if got := incrementalDirtyStreamBound(tc.cached); got != tc.want {
			t.Fatalf("bound(%d)=%d, want %d", tc.cached, got, tc.want)
		}
	}
}

// TestBoundedFallbackThreshold covers both branches of min(50, floor(0.5 *
// cachedStreams)): at the boundary the incremental path stays, and one dirty
// stream above it falls back to the full rebuild path. Either way the findings
// must match full recompute byte for byte and ready judgments must be reused.
func TestBoundedFallbackThreshold(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name          string
		cachedStreams int
		dirtyStreams  int
		wantFull      bool
	}{
		{"small below", 8, 3, false},
		{"small at", 8, 4, false},
		{"small just above", 8, 5, true},
		{"large below", 120, 49, false},
		{"large at", 120, 50, false},
		{"large just above", 120, 51, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			items := boundHistory(tc.cachedStreams)
			seed, err := AnalyzeIncrementalPayments(ctx, nil, &boundJudge{}, nil,
				types.AnalysisSnapshot{UserID: "u1", Revision: 1, Transactions: items}, nil, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			seededStreams := 0
			for _, entry := range seed.UpdatedStreams {
				if entry.StreamID != CandidateLegCacheStreamID {
					seededStreams++
				}
			}
			if seededStreams != tc.cachedStreams {
				t.Fatalf("seeded %d streams, want %d", seededStreams, tc.cachedStreams)
			}

			updated := append([]types.AnalysisTransaction(nil), items...)
			dirty := make([]store.AnalysisDirtyFact, 0, tc.dirtyStreams)
			for i := 0; i < tc.dirtyStreams; i++ {
				tx := &updated[i*3]
				tx.Facts.Amount = "99.00"
				dirty = append(dirty, store.AnalysisDirtyFact{TransactionID: tx.TransactionID, Revision: 2, Kind: "updated"})
			}
			input := types.AnalysisSnapshot{UserID: "u1", Revision: 2, Transactions: updated}

			judge := &boundJudge{}
			definition := &paymentIncrementalDefinition{
				base:   PaymentPatterns{Judge: judge},
				dirty:  dirty,
				cached: seed.UpdatedStreams,
				prior:  seed.Findings,
			}
			findings, err := definition.Analyze(ctx, input)
			if err != nil {
				t.Fatal(err)
			}
			if definition.outcome == nil {
				t.Fatal("Analyze left no outcome")
			}
			if definition.outcome.FullRebuild != tc.wantFull {
				t.Fatalf("FullRebuild=%v, want %v (dirty=%d cached=%d)",
					definition.outcome.FullRebuild, tc.wantFull, tc.dirtyStreams, tc.cachedStreams)
			}
			wantRecomputed := tc.dirtyStreams
			if tc.wantFull {
				wantRecomputed = tc.cachedStreams
			}
			if len(definition.outcome.RecomputedStreamIDs) != wantRecomputed {
				t.Fatalf("recomputed %d streams, want %d", len(definition.outcome.RecomputedStreamIDs), wantRecomputed)
			}
			// Untouched streams keep their ready judgments in either path.
			if judge.requests != tc.dirtyStreams {
				t.Fatalf("judge requests=%d, want %d", judge.requests, tc.dirtyStreams)
			}

			full, err := (PaymentPatterns{Judge: &boundJudge{}}).Analyze(ctx, input)
			if err != nil {
				t.Fatal(err)
			}
			got, _ := json.Marshal(findings)
			want, _ := json.Marshal(full)
			if string(got) != string(want) {
				t.Fatalf("findings differ from full recompute\ngot  %s\nwant %s", got, want)
			}
		})
	}
}
