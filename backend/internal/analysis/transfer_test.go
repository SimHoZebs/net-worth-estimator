package analysis

import (
	"context"
	"testing"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func transferTransaction(id, account, provider, description, amount string, day int) types.AnalysisTransaction {
	return types.AnalysisTransaction{
		TransactionID: id, AccountID: account, SourceProvider: provider,
		Facts: types.TransactionFacts{
			Description: description, Amount: amount, Currency: "USD",
			PostedTime: time.Date(2026, time.January, day, 12, 0, 0, 0, time.UTC).Unix(),
			Metadata:   map[string]string{},
		},
	}
}

func analyzeTransfer(t *testing.T, items []types.AnalysisTransaction) []types.AnalysisDetection {
	t.Helper()
	result, err := (Transfer{}).Analyze(context.Background(), types.AnalysisSnapshot{Transactions: items})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestTransferCreditCardPaymentPair(t *testing.T) {
	items := []types.AnalysisTransaction{
		transferTransaction("checking-leg", "checking-bridge", "simplefin", "CHASE CREDIT CARD PAYMENT", "-500.00", 5),
		transferTransaction("card-leg", "card-bridge", "simplefin", "PAYMENT RECEIVED", "500.00", 6),
	}
	result := analyzeTransfer(t, items)
	if len(result) != 2 {
		t.Fatalf("result=%+v", result)
	}
	byID := map[string]types.AnalysisDetection{}
	for _, item := range result {
		byID[item.TransactionID] = item
	}
	outflow, inflow := byID["checking-leg"], byID["card-leg"]
	if outflow.Role != "outflow" || inflow.Role != "inflow" {
		t.Fatalf("roles=%+v", result)
	}
	for _, item := range result {
		if item.Kind != "transfer" || item.Strength != "strong" || item.Product != "internal-transfer" {
			t.Fatalf("finding=%+v", item)
		}
		if len(item.Evidence) != 1 || item.Evidence[0].Code != "transfer.exact-leg-match" || len(item.Evidence[0].TransactionIDs) != 2 {
			t.Fatalf("evidence=%+v", item)
		}
	}
	if outflow.Evidence[0].TransactionIDs[1] != "card-leg" || inflow.Evidence[0].TransactionIDs[1] != "checking-leg" {
		t.Fatalf("legs do not reference each other: %+v", result)
	}
}

func TestTransferNeverFabricatesMissingLeg(t *testing.T) {
	single := []types.AnalysisTransaction{transferTransaction("lonely", "checking-bridge", "simplefin", "TRANSFER OUT", "-100.00", 5)}
	if result := analyzeTransfer(t, single); len(result) != 0 {
		t.Fatalf("fabricated a leg: %+v", result)
	}
	sameAccount := []types.AnalysisTransaction{
		transferTransaction("a", "checking-bridge", "simplefin", "ADJUSTMENT", "-100.00", 5),
		transferTransaction("b", "checking-bridge", "simplefin", "REVERSAL", "100.00", 5),
	}
	if result := analyzeTransfer(t, sameAccount); len(result) != 0 {
		t.Fatalf("same-account correction flagged as transfer: %+v", result)
	}
	farApart := []types.AnalysisTransaction{
		transferTransaction("a", "checking-bridge", "simplefin", "TRANSFER OUT", "-100.00", 1),
		transferTransaction("b", "savings-bridge", "simplefin", "TRANSFER IN", "100.00", 20),
	}
	if result := analyzeTransfer(t, farApart); len(result) != 0 {
		t.Fatalf("out-of-window pair matched: %+v", result)
	}
	nearMatch := []types.AnalysisTransaction{
		transferTransaction("a", "checking-bridge", "simplefin", "TRANSFER OUT", "-100.00", 5),
		transferTransaction("b", "savings-bridge", "simplefin", "TRANSFER IN", "99.01", 5),
	}
	if result := analyzeTransfer(t, nearMatch); len(result) != 0 {
		t.Fatalf("near-match surfaced despite exact-cent rule: %+v", result)
	}
}

func TestTransferWindowBoundary(t *testing.T) {
	within := []types.AnalysisTransaction{
		transferTransaction("a", "checking-bridge", "simplefin", "TRANSFER OUT", "-100.00", 1),
		transferTransaction("b", "savings-bridge", "simplefin", "TRANSFER IN", "100.00", 8),
	}
	if result := analyzeTransfer(t, within); len(result) != 2 {
		t.Fatalf("7-day pair missed: %+v", result)
	}
	beyond := []types.AnalysisTransaction{
		transferTransaction("a", "checking-bridge", "simplefin", "TRANSFER OUT", "-100.00", 1),
		transferTransaction("b", "savings-bridge", "simplefin", "TRANSFER IN", "100.00", 9),
	}
	if result := analyzeTransfer(t, beyond); len(result) != 0 {
		t.Fatalf("8-day pair matched: %+v", result)
	}
}

func TestTransferAmbiguousLegsStayForReview(t *testing.T) {
	items := []types.AnalysisTransaction{
		transferTransaction("out", "checking-bridge", "bank-a", "TRANSFER OUT", "-200.00", 5),
		transferTransaction("in-one", "savings-bridge", "bank-b", "TRANSFER IN", "200.00", 5),
		transferTransaction("in-two", "savings-bridge", "bank-b", "TRANSFER IN", "200.00", 6),
	}
	result := analyzeTransfer(t, items)
	if len(result) != 3 {
		t.Fatalf("result=%+v", result)
	}
	for _, item := range result {
		if item.Strength != "moderate" || item.Evidence[0].Code != "transfer.ambiguous-legs" {
			t.Fatalf("ambiguous leg left review: %+v", item)
		}
	}
	byID := map[string]types.AnalysisDetection{}
	for _, item := range result {
		byID[item.TransactionID] = item
	}
	if len(byID["out"].Evidence[0].TransactionIDs) != 3 {
		t.Fatalf("outflow evidence=%+v", byID["out"])
	}
}

func TestTransferDuplicatePairsStayAmbiguous(t *testing.T) {
	items := []types.AnalysisTransaction{
		transferTransaction("out-one", "checking-bridge", "simplefin", "TRANSFER OUT", "-50.00", 5),
		transferTransaction("out-two", "checking-bridge", "simplefin", "TRANSFER OUT", "-50.00", 5),
		transferTransaction("in-one", "savings-bridge", "simplefin", "TRANSFER IN", "50.00", 5),
		transferTransaction("in-two", "savings-bridge", "simplefin", "TRANSFER IN", "50.00", 5),
	}
	result := analyzeTransfer(t, items)
	if len(result) != 4 {
		t.Fatalf("result=%+v", result)
	}
	for _, item := range result {
		if item.Strength != "moderate" {
			t.Fatalf("indistinguishable duplicate marked strong: %+v", item)
		}
	}
}

func TestTransferSkipsUnusableEvidence(t *testing.T) {
	items := []types.AnalysisTransaction{
		transferTransaction("good-out", "checking-bridge", "simplefin", "TRANSFER OUT", "-75.00", 5),
		transferTransaction("good-in", "savings-bridge", "simplefin", "TRANSFER IN", "75.00", 5),
	}
	pending := transferTransaction("pending-in", "other-bridge", "simplefin", "TRANSFER IN", "75.00", 5)
	pending.Pending = true
	voided := transferTransaction("void-in", "other-bridge", "simplefin", "TRANSFER IN", "75.00", 5)
	voided.Void = true
	foreign := transferTransaction("eur-in", "other-bridge", "simplefin", "TRANSFER IN", "75.00", 5)
	foreign.Facts.Currency = "EUR"
	zero := transferTransaction("zero-in", "other-bridge", "simplefin", "TRANSFER IN", "0.00", 5)
	badAmount := transferTransaction("bad-in", "other-bridge", "simplefin", "TRANSFER IN", "NaN", 5)
	noStamp := transferTransaction("nostamp-in", "other-bridge", "simplefin", "TRANSFER IN", "75.00", 5)
	noStamp.Facts.PostedTime = 0
	items = append(items, pending, voided, foreign, zero, badAmount, noStamp)
	result := analyzeTransfer(t, items)
	if len(result) != 2 {
		t.Fatalf("result=%+v", result)
	}
	for _, item := range result {
		if item.Strength != "strong" {
			t.Fatalf("usable pair weakened by unusable rows: %+v", item)
		}
	}
}

func TestTransferPrefersClosestByDate(t *testing.T) {
	items := []types.AnalysisTransaction{
		transferTransaction("out", "checking-bridge", "simplefin", "TRANSFER OUT", "-100.00", 5),
		transferTransaction("in-close", "savings-bridge", "simplefin", "TRANSFER IN", "100.00", 6),
		transferTransaction("in-far", "savings-bridge", "simplefin", "TRANSFER IN", "100.00", 7),
	}
	result := analyzeTransfer(t, items)
	if len(result) != 3 {
		t.Fatalf("result=%+v", result)
	}
	byID := map[string]types.AnalysisDetection{}
	for _, item := range result {
		byID[item.TransactionID] = item
		if item.Strength != "moderate" || item.Evidence[0].Code != "transfer.ambiguous-legs" {
			t.Fatalf("near-tied dates left review: %+v", item)
		}
	}
	out := byID["out"]
	if len(out.Evidence[0].TransactionIDs) != 3 || out.Evidence[0].TransactionIDs[1] != "in-close" {
		t.Fatalf("closest candidate not ranked first: %+v", out)
	}
}

func TestTransferRarityBeatsRoundAmount(t *testing.T) {
	items := []types.AnalysisTransaction{
		transferTransaction("precise-out", "checking-bridge", "simplefin", "TRANSFER OUT", "-512.37", 5),
		transferTransaction("precise-in", "savings-bridge", "simplefin", "TRANSFER IN", "512.37", 5),
		transferTransaction("round-out-one", "checking-bridge", "simplefin", "TRANSFER OUT", "-500.00", 5),
		transferTransaction("round-out-two", "checking-bridge", "simplefin", "TRANSFER OUT", "-500.00", 5),
		transferTransaction("round-in-one", "savings-bridge", "simplefin", "TRANSFER IN", "500.00", 5),
		transferTransaction("round-in-two", "savings-bridge", "simplefin", "TRANSFER IN", "500.00", 6),
	}
	result := analyzeTransfer(t, items)
	if len(result) != 6 {
		t.Fatalf("result=%+v", result)
	}
	byID := map[string]types.AnalysisDetection{}
	for _, item := range result {
		byID[item.TransactionID] = item
	}
	for _, id := range []string{"precise-out", "precise-in"} {
		if byID[id].Strength != "strong" || byID[id].Evidence[0].Code != "transfer.exact-leg-match" {
			t.Fatalf("unique precise pair not strong: %+v", byID[id])
		}
	}
	if byID["precise-out"].Evidence[0].TransactionIDs[1] != "precise-in" ||
		byID["precise-in"].Evidence[0].TransactionIDs[1] != "precise-out" {
		t.Fatalf("precise legs do not reference each other: %+v", result)
	}
	for _, id := range []string{"round-out-one", "round-out-two", "round-in-one", "round-in-two"} {
		if byID[id].Strength != "moderate" {
			t.Fatalf("round duplicate marked strong: %+v", byID[id])
		}
	}
}

func TestTransferSameProviderBonus(t *testing.T) {
	items := []types.AnalysisTransaction{
		transferTransaction("out", "checking-bridge", "bank-a", "TRANSFER OUT", "-100.00", 5),
		transferTransaction("in-same", "savings-bridge", "bank-a", "TRANSFER IN", "100.00", 5),
		transferTransaction("in-other", "savings-bridge", "bank-b", "TRANSFER IN", "100.00", 5),
	}
	result := analyzeTransfer(t, items)
	if len(result) != 3 {
		t.Fatalf("result=%+v", result)
	}
	byID := map[string]types.AnalysisDetection{}
	for _, item := range result {
		byID[item.TransactionID] = item
		if item.Strength != "moderate" {
			t.Fatalf("tied providers left review: %+v", item)
		}
	}
	out := byID["out"]
	if len(out.Evidence[0].TransactionIDs) != 3 || out.Evidence[0].TransactionIDs[1] != "in-same" {
		t.Fatalf("same-provider candidate not ranked first: %+v", out)
	}
}

func TestTransferAndPaymentPathsShareWindowBoundary(t *testing.T) {
	for _, tc := range []struct {
		name string
		day  int
		want bool
	}{
		{name: "seven days", day: 8, want: true},
		{name: "eight days", day: 9, want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			items := []types.AnalysisTransaction{
				transferTransaction("out", "checking-bridge", "simplefin", "TRANSFER OUT", "-100.00", 1),
				transferTransaction("in", "savings-bridge", "simplefin", "TRANSFER IN", "100.00", tc.day),
			}
			detections := analyzeTransfer(t, items)
			selection, err := paymentTransferSelection(context.Background(), items)
			if err != nil {
				t.Fatal(err)
			}
			pairs := selection.CandidateAdjacency()
			if got := len(detections) == 2; got != tc.want {
				t.Fatalf("detector matched=%v, want %v: %+v", got, tc.want, detections)
			}
			if got := pairs["out"]["in"] && pairs["in"]["out"]; got != tc.want {
				t.Fatalf("payment path matched=%v, want %v: %+v", got, tc.want, pairs)
			}
		})
	}
}

// Payment exclusion is exactly the strong set Transfer review confirms:
// competing legs stay moderate (ranked for review) and stay in their
// payment streams, while a unique pair excludes both legs. Candidate
// adjacency still names every matched pair for incremental coupling.
func TestPaymentExclusionEqualsStrongTransferSet(t *testing.T) {
	ambiguous := []types.AnalysisTransaction{
		transferTransaction("out", "checking-bridge", "bank-a", "TRANSFER OUT", "-200.00", 5),
		transferTransaction("in-one", "savings-bridge", "bank-b", "TRANSFER IN", "200.00", 5),
		transferTransaction("in-two", "savings-bridge", "bank-b", "TRANSFER IN", "200.00", 6),
	}
	findings := analyzeTransfer(t, ambiguous)
	strongFromReview := map[string]bool{}
	for _, finding := range findings {
		if finding.Strength == "strong" {
			strongFromReview[finding.TransactionID] = true
		}
	}
	if len(strongFromReview) != 0 {
		t.Fatalf("ambiguous legs confirmed strong: %+v", findings)
	}
	for _, finding := range findings {
		if finding.Strength != "moderate" {
			t.Fatalf("ambiguous leg not moderate: %+v", finding)
		}
	}
	selection, err := paymentTransferSelection(context.Background(), ambiguous)
	if err != nil {
		t.Fatal(err)
	}
	excluded := paymentExclusionIDs(selection, nil)
	if len(excluded) != 0 {
		t.Fatalf("payment exclusion = %v, want empty for moderate-only legs", excluded)
	}
	pairs := selection.CandidateAdjacency()
	if !pairs["out"]["in-one"] || !pairs["out"]["in-two"] {
		t.Fatalf("candidate adjacency lost a rival pair: %+v", pairs)
	}

	unique := []types.AnalysisTransaction{
		transferTransaction("checking-leg", "checking-bridge", "simplefin", "CHASE CREDIT CARD PAYMENT", "-500.00", 5),
		transferTransaction("card-leg", "card-bridge", "simplefin", "PAYMENT RECEIVED", "500.00", 6),
	}
	uniqueSelection, err := paymentTransferSelection(context.Background(), unique)
	if err != nil {
		t.Fatal(err)
	}
	excluded = paymentExclusionIDs(uniqueSelection, nil)
	if len(excluded) != 2 || !excluded["checking-leg"] || !excluded["card-leg"] {
		t.Fatalf("payment exclusion = %v, want both strong legs", excluded)
	}
}

// Owner-confirmed links exclude their legs from payment streams even when
// the pair is only moderate: the confirmed inflow leaves its stream's
// external view while its ambiguous rival stays.
func TestPaymentExclusionIncludesConfirmedLinks(t *testing.T) {
	ambiguous := []types.AnalysisTransaction{
		transferTransaction("out", "checking-bridge", "bank-a", "TRANSFER OUT", "-200.00", 5),
		transferTransaction("in-one", "savings-bridge", "bank-b", "TRANSFER IN", "200.00", 5),
		transferTransaction("in-two", "savings-bridge", "bank-b", "TRANSFER IN", "200.00", 6),
	}
	externalIDs := func(links []types.TransferLink) map[string]bool {
		input := types.AnalysisSnapshot{UserID: "owner", Revision: 1, Transactions: ambiguous, TransferLinks: links}
		streams, err := detectPaymentStreams(context.Background(), input)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for _, stream := range streams {
			if stream.external == nil {
				continue
			}
			for _, item := range stream.external.occurrences {
				out[item.transaction.TransactionID] = true
			}
		}
		return out
	}
	without := externalIDs(nil)
	if !without["in-one"] || !without["in-two"] {
		t.Fatalf("unlinked rivals should stay external, got %v", without)
	}
	with := externalIDs([]types.TransferLink{{LegA: "in-one", LegB: "out", FindingID: "f1", Actor: "owner", CreatedAt: 1}})
	if with["in-one"] {
		t.Fatalf("confirmed inflow leg should be excluded, got %v", with)
	}
	if !with["in-two"] {
		t.Fatalf("ambiguous rival should stay external, got %v", with)
	}
}

func TestTransferContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	items := []types.AnalysisTransaction{transferTransaction("a", "x", "banksync", "TRANSFER OUT", "-1.00", 1)}
	if _, err := (Transfer{}).Analyze(ctx, types.AnalysisSnapshot{Transactions: items}); err != context.Canceled {
		t.Fatalf("cancellation=%v", err)
	}
}
