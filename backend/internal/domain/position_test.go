package domain

import (
	"testing"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func TestCurrentPositionMatchesActualOnlyProjectionBaseline(t *testing.T) {
	for _, name := range []string{"deterministic.json", "checkpoints.json", "payroll.json"} {
		t.Run(name, func(t *testing.T) {
			fixture := loadGolden(t, name)
			model := decodeModel(t, fixture["model"])
			settings := decodeSettings(t, fixture["settings"])
			overrides := decodeOverrides(t, fixture["overrides"])
			position, err := ResolveCurrentPosition(model, settings.FallbackProjectionStartDate, overrides)
			if err != nil {
				t.Fatal(err)
			}
			_, projection, err := ProjectRawFinancialModel(model, settings, overrides, nil)
			if err != nil {
				t.Fatal(err)
			}
			if position.NetWorth != projection.Summary.CurrentNetWorth {
				t.Fatalf("position=%v forecast current=%v", position.NetWorth, projection.Summary.CurrentNetWorth)
			}
			for index, account := range position.Accounts {
				if account.AccountID != projection.AccountSummaries[index].AccountID || account.Balance != projection.AccountSummaries[index].StartingBalance {
					t.Fatalf("account mismatch: %+v vs %+v", account, projection.AccountSummaries[index])
				}
			}
		})
	}
}

func TestCurrentPositionRejectsInvalidHistoryAndDate(t *testing.T) {
	fixture := loadGolden(t, "checkpoints.json")
	model := decodeModel(t, fixture["model"])
	for _, date := range []string{"not-a-date"} {
		if _, err := ResolveCurrentPosition(model, date, types.ModelOverrides{}); err == nil {
			t.Fatalf("accepted date %s", date)
		}
	}
}

func TestCurrentPositionChangeSinceFirstSync(t *testing.T) {
	at := func(day, hour int) int64 {
		return time.Date(2026, time.March, day, hour, 0, 0, 0, time.UTC).Unix()
	}
	model := &types.FinancialModel{
		Accounts: []types.Account{{ID: "checking", Name: "Checking", Kind: "cash", Enabled: true, Display: types.PassthroughDisplay("checking", "Checking")}, {ID: "other", Name: "Other", Kind: "cash", Enabled: true, Display: types.PassthroughDisplay("other", "Other")}},
		Checkpoints: []types.Checkpoint{
			{AccountID: "checking", Balance: 100, ObservedAt: at(9, 9), Source: "banksync"},
			{AccountID: "checking", Balance: 300, ObservedAt: at(10, 9), Source: "banksync"},
			{AccountID: "other", Balance: 200, ObservedAt: at(10, 9), Source: "banksync"},
		},
		Evaluations: types.EmptyEvaluationTables(),
	}
	position, err := ResolveCurrentPosition(model, "2026-03-10T12:00:00Z", types.ModelOverrides{})
	if err != nil {
		t.Fatal(err)
	}
	change := position.ChangeSinceFirstSync
	if change == nil {
		t.Fatalf("change since first sync = nil, want a statistic")
	}
	// Baseline is the position at the first sync instant (checking 100,
	// other unobserved): no projection row needs that exact day aligned.
	if change.Date != "2026-03-09" || change.BaselineNetWorth != 100 || change.Amount != 400 {
		t.Fatalf("change = %+v, want date 2026-03-09 baseline 100 amount 400", change)
	}
	if change.Fraction == nil || *change.Fraction != 4 {
		t.Fatalf("fraction = %v, want 4", change.Fraction)
	}
	// A cut before the first sync has no baseline.
	early, err := ResolveCurrentPosition(model, "2026-03-08T12:00:00Z", types.ModelOverrides{})
	if err != nil {
		t.Fatal(err)
	}
	if early.ChangeSinceFirstSync != nil {
		t.Fatalf("change before first sync = %+v, want nil", early.ChangeSinceFirstSync)
	}
	// User-authored checkpoints are not bank syncs.
	model.Checkpoints[0].Source = "user"
	model.Checkpoints[1].Source = "user"
	model.Checkpoints[2].Source = "user"
	userOnly, err := ResolveCurrentPosition(model, "2026-03-10T12:00:00Z", types.ModelOverrides{})
	if err != nil {
		t.Fatal(err)
	}
	if userOnly.ChangeSinceFirstSync != nil {
		t.Fatalf("change with only user checkpoints = %+v, want nil", userOnly.ChangeSinceFirstSync)
	}
}

// TestFirstSyncStatisticThreadedAndFallbackAgree pins the threaded
// capture, the replay fallback, and both render entry points to one
// statistic on a model with an earlier user checkpoint, a transaction
// before the first sync, and a transaction at exactly the first-sync
// instant (executed before the tie observation resets the balance).
func TestFirstSyncStatisticThreadedAndFallbackAgree(t *testing.T) {
	at := func(day, hour int) int64 {
		return time.Date(2026, time.March, day, hour, 0, 0, 0, time.UTC).Unix()
	}
	firstSync := at(3, 9)
	model := &types.FinancialModel{
		Accounts: []types.Account{{ID: "checking", Name: "Checking", Kind: "cash", Enabled: true, Display: types.PassthroughDisplay("checking", "Checking")}, {ID: "other", Name: "Other", Kind: "cash", Enabled: true, Display: types.PassthroughDisplay("other", "Other")}},
		Checkpoints: []types.Checkpoint{
			{AccountID: "checking", Balance: 400, ObservedAt: at(1, 8), Source: "user"},
			{AccountID: "checking", Balance: 1000, ObservedAt: firstSync, Source: "banksync"},
			{AccountID: "other", Balance: 200, ObservedAt: firstSync, Source: "banksync"},
			{AccountID: "checking", Balance: 1500, ObservedAt: at(10, 9), Source: "banksync"},
		},
		Transactions: []types.Transaction{
			{ID: "before-sync", Name: "Before sync", SourceAccountID: strPtr("checking"), Amount: expenseAmount("50"), TransactionTime: at(2, 10), PostedTime: at(2, 10), Enabled: true, Source: "user"},
			{ID: "at-sync", Name: "At sync", SourceAccountID: strPtr("checking"), Amount: expenseAmount("100"), TransactionTime: firstSync, PostedTime: firstSync, Enabled: true, Source: "user"},
			{ID: "after-sync", Name: "After sync", Destinations: []string{"other"}, Amount: expenseAmount("25"), TransactionTime: at(5, 10), PostedTime: at(5, 10), Enabled: true, Source: "user"},
		},
		Evaluations: types.EmptyEvaluationTables(),
	}
	// Baseline at the first-sync instant: tie transaction executes before
	// the observation resets checking to 1000, plus other's 200 = 1200.
	// Current at Mar 10 noon: checking 1500 + other (200 + 25) = 1725.
	wantAmount, wantBaseline, wantFraction := 525.0, 1200.0, 525.0/1200.0
	assertChange := func(label string, change *types.NetWorthChangeSinceFirstSync) {
		t.Helper()
		if change == nil {
			t.Fatalf("%s: change = nil, want amount %v baseline %v", label, wantAmount, wantBaseline)
		}
		if change.Date != "2026-03-03" || change.BaselineNetWorth != wantBaseline || change.Amount != wantAmount {
			t.Fatalf("%s: change = %+v, want date 2026-03-03 baseline %v amount %v", label, change, wantBaseline, wantAmount)
		}
		if change.Fraction == nil || *change.Fraction != wantFraction {
			t.Fatalf("%s: fraction = %v, want %v", label, change.Fraction, wantFraction)
		}
	}

	position, err := ResolveCurrentPosition(model, "2026-03-10T12:00:00Z", types.ModelOverrides{})
	if err != nil {
		t.Fatal(err)
	}
	assertChange("threaded position", position.ChangeSinceFirstSync)

	cutInstant, _, err := ParseAsOfCut("2026-03-10T12:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	assertChange("fallback replay", netWorthChangeSinceFirstSync(model, position.NetWorth, cutInstant, types.ModelOverrides{}))

	settings := &types.ProjectionRuntimeSettings{FallbackProjectionStartDate: "2026-03-10", HorizonYears: 1}
	path, result, err := ProjectRawFinancialModel(model, settings, types.ModelOverrides{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertChange("projection result", result.Summary.ChangeSinceFirstSync)

	initial := map[string]float64{}
	for _, summary := range result.AccountSummaries {
		initial[summary.AccountID] = summary.StartingBalance
	}
	assertChange("render fallback", RenderProjectionResult(path.Rows, nil, path.EffectiveModel, initial, "2026-03-10").Summary.ChangeSinceFirstSync)
	assertChange("render threaded", RenderProjectionResultWithFirstSync(path.Rows, nil, path.EffectiveModel, initial, "2026-03-10", path.HistoryCutInstant, path.FirstSyncInstant, path.FirstSyncBalances).Summary.ChangeSinceFirstSync)

	// Strict cut: a cut before the first sync on the same day reports no
	// statistic on either entry point.
	early, err := ResolveCurrentPosition(model, "2026-03-03T08:00:00Z", types.ModelOverrides{})
	if err != nil {
		t.Fatal(err)
	}
	if early.ChangeSinceFirstSync != nil {
		t.Fatalf("position before first sync: change = %+v, want nil", early.ChangeSinceFirstSync)
	}
	beforeSync := RenderProjectionResultWithFirstSync(path.Rows, nil, path.EffectiveModel, initial, "2026-03-10", firstSync-3600, path.FirstSyncInstant, path.FirstSyncBalances)
	if beforeSync.Summary.ChangeSinceFirstSync != nil {
		t.Fatalf("render before first sync: change = %+v, want nil", beforeSync.Summary.ChangeSinceFirstSync)
	}
}

func TestHistoricalPositionIgnoresLaterObservationsWithoutMutatingModel(t *testing.T) {
	model := &types.FinancialModel{
		Accounts: []types.Account{{ID: "checking", Name: "Checking", Kind: "cash", Enabled: true, Display: types.PassthroughDisplay("checking", "Checking")}, {ID: "other", Name: "Other", Kind: "cash", Enabled: true, Display: types.PassthroughDisplay("other", "Other")}},
		Checkpoints: []types.Checkpoint{
			{AccountID: "checking", Balance: 100, ObservedAt: 1773133200},
			{AccountID: "checking", Balance: 900, ObservedAt: 1773306000},
			{AccountID: "other", Balance: 800, ObservedAt: 1773306000},
		},
		Evaluations: types.EmptyEvaluationTables(),
	}
	position, err := ResolveCurrentPosition(model, "2026-03-10T12:00:00Z", types.ModelOverrides{})
	if err != nil {
		t.Fatal(err)
	}
	if position.Accounts[0].Balance != 100 || position.Accounts[1].Balance != 0 {
		t.Fatalf("later observations leaked: %+v", position.Accounts)
	}
	if len(model.Checkpoints) != 3 || model.Checkpoints[1].Balance != 900 {
		t.Fatal("read mutated model")
	}
}

// TestCurrentPositionAtExactCutReadsRecordedHistory replaces the deleted
// recorded-history read view test: current position is the production
// entry point for the same canonical recorded-history application.
func TestCurrentPositionAtExactCutReadsRecordedHistory(t *testing.T) {
	model := recordedHistoryModel()
	cut := time.Date(2026, time.February, 21, 12, 0, 0, 0, time.UTC).Format(time.RFC3339)
	position, err := ResolveCurrentPosition(model, cut, types.EmptyModelOverrides())
	if err != nil {
		t.Fatal(err)
	}
	var checking *types.PositionAccount
	for i := range position.Accounts {
		if position.Accounts[i].AccountID == "checking" {
			checking = &position.Accounts[i]
		}
	}
	if checking == nil {
		t.Fatalf("position has no checking account: %+v", position.Accounts)
	}
	if checking.Balance != 9300 {
		t.Fatalf("checking balance = %v, want 9300", checking.Balance)
	}
	if checking.ObservedAt == nil || *checking.ObservedAt != recordedHistoryInstant(time.February, 20, 9) {
		t.Fatalf("latest observation = %v, want Feb 20 09:00 instant", checking.ObservedAt)
	}
}
