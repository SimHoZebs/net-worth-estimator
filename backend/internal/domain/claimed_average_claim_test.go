package domain

import (
	"testing"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func claimedAverageTestSchedule(id string, source *string, fallback float64) types.Schedule {
	return types.Schedule{
		ID: id, Name: "Subscription", SourceAccountID: source,
		Amount:     claimedAverageAmount(fallback),
		Recurrence: monthlyTestRecurrence(), StartDate: "2026-01-01", Enabled: true,
	}
}

func claimedAverageClaimTx(id, day, occurrence, amount string, source *string, scheduleID string) types.Transaction {
	stamp := time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC).Unix()
	if day != "" {
		stamp = MustParseIsoDate(day).Unix() + 12*3600
	}
	return types.Transaction{
		ID: id, Name: "Subscription", SourceAccountID: source,
		Amount:     autoClaimTestAmount(amount),
		PostedTime: stamp, TransactionTime: stamp, Enabled: true,
		Claim: &types.TransactionClaim{ScheduleID: scheduleID, OccurrenceDate: types.IsoDate(occurrence)},
	}
}

func TestMatchAutoClaimClaimedAverageWithinToleranceClaims(t *testing.T) {
	account := "checking"
	schedule := claimedAverageTestSchedule("sub", &account, 100)
	// Claimed actuals around 100; robust average baseline = 108/112/114 style.
	claimsBySchedule := map[string][]ClaimedAmount{
		"sub": {claim("2026-01-01", 10800), claim("2026-02-01", 11200), claim("2026-03-01", 11400)},
	}
	// Transaction within ±15% of the ~111.33 average claims.
	tx := autoClaimTestTransaction("tx-1", "Subscription", "2026-04-02", "110", &account)
	match := MatchAutoClaim(tx, []types.Schedule{schedule}, map[string]map[string]bool{}, nil, claimsBySchedule)
	if match == nil || match.ScheduleID != "sub" {
		t.Fatalf("match = %+v, want claimed-average schedule to claim within ±15%%", match)
	}
}

func TestMatchAutoClaimClaimedAverageUsesFallbackBaseline(t *testing.T) {
	account := "checking"
	schedule := claimedAverageTestSchedule("sub", &account, 100)
	// No claims yet: baseline = fallback 100. A 110 transaction claims; a 200 spike does not (see spike test).
	tx := autoClaimTestTransaction("tx-1", "Subscription", "2026-02-02", "110", &account)
	match := MatchAutoClaim(tx, []types.Schedule{schedule}, map[string]map[string]bool{}, nil, map[string][]ClaimedAmount{})
	if match == nil || match.ScheduleID != "sub" {
		t.Fatalf("match = %+v, want fallback-baseline claim", match)
	}
}

func TestMatchAutoClaimClaimedAverageSpikeClaimsWhenAllowanceFree(t *testing.T) {
	account := "checking"
	schedule := claimedAverageTestSchedule("sub", &account, 100)
	claimsBySchedule := map[string][]ClaimedAmount{
		"sub": {
			claim("2026-01-01", 10000), claim("2026-02-01", 10000),
			claim("2026-03-01", 10000), claim("2026-04-01", 10000),
		},
	}
	// A transaction outside ±15% of baseline (a spike) still claims when allowance is free.
	tx := autoClaimTestTransaction("tx-1", "Subscription", "2026-05-02", "150", &account)
	match := MatchAutoClaim(tx, []types.Schedule{schedule}, map[string]map[string]bool{}, nil, claimsBySchedule)
	if match == nil || match.ScheduleID != "sub" {
		t.Fatalf("match = %+v, want spike claim when allowance free", match)
	}
}

// Reviewer counterexample: gate must simulate insertion, not just count
// current-window spikes. Claims $187 then $118; new $50 for the next
// occurrence would produce 2 spikes in the augmented window with allowance 1,
// so it must not claim as a spike.
func TestMatchAutoClaimClaimedAverageSpikeSimulatesInsertion(t *testing.T) {
	account := "checking"
	schedule := claimedAverageTestSchedule("sub", &account, 100)
	claimsBySchedule := map[string][]ClaimedAmount{
		"sub": {
			claim("2026-01-01", 18700), // $187
			claim("2026-02-01", 11800), // $118
		},
	}
	tx := autoClaimTestTransaction("tx-1", "Subscription", "2026-03-02", "50", &account) // $50
	match := MatchAutoClaim(tx, []types.Schedule{schedule}, map[string]map[string]bool{}, nil, claimsBySchedule)
	if match != nil {
		t.Fatalf("match = %+v, want no claim: augmented window has 2 spikes > allowance 1", match)
	}
}

func TestMatchAutoClaimClaimedAverageSecondSpikeDoesNotClaim(t *testing.T) {
	account := "checking"
	schedule := claimedAverageTestSchedule("sub", &account, 100)
	// Window already contains one spike; allowance = 1. A second spike in the
	// same window does not claim.
	claimsBySchedule := map[string][]ClaimedAmount{
		"sub": {
			claim("2026-01-01", 10000), claim("2026-02-01", 10000),
			claim("2026-03-01", 10000), claim("2026-04-01", 10000),
			claim("2026-05-01", 15000),
		},
	}
	tx := autoClaimTestTransaction("tx-1", "Subscription", "2026-06-02", "150", &account)
	match := MatchAutoClaim(tx, []types.Schedule{schedule}, map[string]map[string]bool{}, nil, claimsBySchedule)
	if match != nil {
		t.Fatalf("match = %+v, want no claim for second spike in window", match)
	}
}

func TestMatchAutoClaimClaimedAverageWithinToleranceBeatsSpike(t *testing.T) {
	account := "checking"
	scheduleName := "Subscription"
	// Two claimed-average schedules on the same route/name; both match the
	// date window. One has baseline ~100 (transaction within ±15%), the other
	// baseline ~130 (transaction is a spike, allowance free). The within-±15%
	// candidate wins.
	withinSchedule := claimedAverageTestSchedule("sub-within", &account, 100)
	spikeSchedule := claimedAverageTestSchedule("sub-spike", &account, 100)
	spikeSchedule.Name = scheduleName
	claimsBySchedule := map[string][]ClaimedAmount{
		"sub-within": {claim("2026-01-01", 10000), claim("2026-02-01", 10000), claim("2026-03-01", 10000), claim("2026-04-01", 10000)},
		"sub-spike":  {claim("2026-01-01", 13000), claim("2026-02-01", 13000), claim("2026-03-01", 13000), claim("2026-04-01", 13000)},
	}
	tx := autoClaimTestTransaction("tx-1", scheduleName, "2026-05-02", "110", &account)
	match := MatchAutoClaim(tx, []types.Schedule{spikeSchedule, withinSchedule}, map[string]map[string]bool{}, nil, claimsBySchedule)
	if match == nil || match.ScheduleID != "sub-within" {
		t.Fatalf("match = %+v, want within-±15%% candidate to beat spike candidate", match)
	}
}

func TestMatchAutoClaimClaimedAverageAmbiguityStillRefuses(t *testing.T) {
	account := "checking"
	a := claimedAverageTestSchedule("sub-a", &account, 100)
	b := claimedAverageTestSchedule("sub-b", &account, 100)
	claimsBySchedule := map[string][]ClaimedAmount{
		"sub-a": {claim("2026-01-01", 10000), claim("2026-02-01", 10000)},
		"sub-b": {claim("2026-01-01", 10000), claim("2026-02-01", 10000)},
	}
	tx := autoClaimTestTransaction("tx-1", "Subscription", "2026-03-02", "100", &account)
	if match := MatchAutoClaim(tx, []types.Schedule{a, b}, map[string]map[string]bool{}, nil, claimsBySchedule); match != nil {
		t.Fatalf("match = %+v, want no claim for ambiguous winners", match)
	}
}

func TestFindAutoClaimsBatchAssignedClaimsCountTowardWindow(t *testing.T) {
	account := "checking"
	schedule := claimedAverageTestSchedule("sub", &account, 100)
	// Existing steady claims.
	transactions := []types.Transaction{
		claimedAverageClaimTx("hist-1", "2026-01-02", "2026-01-01", "100", &account, "sub"),
		claimedAverageClaimTx("hist-2", "2026-02-02", "2026-02-01", "100", &account, "sub"),
		claimedAverageClaimTx("hist-3", "2026-03-02", "2026-03-01", "100", &account, "sub"),
		claimedAverageClaimTx("hist-4", "2026-04-02", "2026-04-01", "100", &account, "sub"),
	}
	// Two unclaimed spikes in the same batch; the first would claim when
	// allowance is free, but the second sees the first's assigned spike.
	spike1 := autoClaimTestTransaction("spike-1", "Subscription", "2026-05-02", "150", &account)
	spike2 := autoClaimTestTransaction("spike-2", "Subscription", "2026-06-02", "150", &account)
	transactions = append(transactions, spike1, spike2)

	updates := FindAutoClaims(transactions, []types.Schedule{schedule}, nil)
	var spike1Claimed, spike2Claimed bool
	for _, update := range updates {
		if update.TransactionID == "spike-1" {
			spike1Claimed = true
		}
		if update.TransactionID == "spike-2" {
			spike2Claimed = true
		}
	}
	if !spike1Claimed {
		t.Fatalf("first spike should claim when allowance free; updates=%+v", updates)
	}
	if spike2Claimed {
		t.Fatalf("second spike in same batch/window must not claim; updates=%+v", updates)
	}
}

func TestFindAutoClaimsBatchAssignedSteadyClaimsAffectAverage(t *testing.T) {
	account := "checking"
	schedule := claimedAverageTestSchedule("sub", &account, 100)
	// One existing claim at 100; two unclaimed steady claims at 100 in the batch.
	transactions := []types.Transaction{
		claimedAverageClaimTx("hist-1", "2026-01-02", "2026-01-01", "100", &account, "sub"),
		autoClaimTestTransaction("t1", "Subscription", "2026-02-02", "100", &account),
		autoClaimTestTransaction("t2", "Subscription", "2026-03-02", "100", &account),
		// After two batch-assigned steady claims, a 150 spike check sees 0 spikes still; allowance free.
		autoClaimTestTransaction("t3", "Subscription", "2026-04-02", "150", &account),
	}
	updates := FindAutoClaims(transactions, []types.Schedule{schedule}, nil)
	got := map[string]bool{}
	for _, update := range updates {
		got[update.TransactionID] = true
	}
	if !got["t1"] || !got["t2"] {
		t.Fatalf("steady transactions should claim; updates=%+v", updates)
	}
}

func TestMatchAutoClaimLiteralSchedulesUnchanged(t *testing.T) {
	account := "checking"
	schedule := types.Schedule{
		ID: "rent", Name: "Rent", SourceAccountID: &account, Amount: autoClaimTestAmount("1000"),
		Recurrence: monthlyTestRecurrence(), StartDate: "2026-01-01", Enabled: true,
	}
	// Literal schedule, transaction outside ±15%: no spike allowance applies.
	tx := autoClaimTestTransaction("tx-1", "Rent", "2026-02-02", "1200", &account)
	if match := MatchAutoClaim(tx, []types.Schedule{schedule}, map[string]map[string]bool{}, nil, map[string][]ClaimedAmount{}); match != nil {
		t.Fatalf("match = %+v, want literal schedule to reject outside-±15%%", match)
	}
	txOK := autoClaimTestTransaction("tx-1", "Rent", "2026-02-02", "1100", &account)
	if match := MatchAutoClaim(txOK, []types.Schedule{schedule}, map[string]map[string]bool{}, nil, nil); match == nil {
		t.Fatalf("match = nil, want literal schedule claim within ±15%%")
	}
}
