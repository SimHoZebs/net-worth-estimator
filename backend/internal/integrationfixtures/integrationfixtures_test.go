package integrationfixtures

import (
	"path/filepath"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/safespending"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store/adapters/sqlite"
)

// Every pack must load, document its concern, seed onto a throwaway
// database, and round-trip its rows without loss. This runs against the
// real store; there are no stand-ins here.
func TestPackEnvelopes(t *testing.T) {
	names, err := Names()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		PackPennyZero, PackCurrencies, PackDuplicates, PackLifecycle,
		PackTimezones, PackUnicode, PackOverlong, PackRecurring,
		PackTransfers, PackBackdated, PackCursors, PackMissingData,
		PackPatternReview,
		PackRevocation, PackInvites, PackExclusions, PackLedger,
		PackNegativeNetWorth, PackSafeSpending, PackSafeSpendingShortfall, PackBaseline,
	}
	if len(names) != len(want) {
		t.Fatalf("packs = %v, want %v", names, want)
	}
	seen := map[string]bool{}
	for _, name := range names {
		seen[name] = true
	}
	for _, name := range want {
		if !seen[name] {
			t.Fatalf("packs = %v, missing %q", names, name)
		}
	}
}

func TestSafeSpendingPackSeedsSettings(t *testing.T) {
	db, err := sqlite.SetupDatabase(filepath.Join(t.TempDir(), "safe-spending.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	scoped, pack, err := SeedUser(db, "https://issuer.test", "safe-spending-seed", PackSafeSpending)
	if err != nil {
		t.Fatal(err)
	}
	settings, err := scoped.GetSafeSpendingSettings()
	if err != nil {
		t.Fatal(err)
	}
	if settings == nil {
		t.Fatal("safe-spending settings were not seeded")
	}
	if len(settings.IncomeScheduleIDs) != 2 {
		t.Fatalf("income schedule ids = %v, want salary and partner schedule", settings.IncomeScheduleIDs)
	}
	model, err := scoped.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, account := range model.Accounts {
		if account.ID == "loan" {
			found = true
			if account.StatementClosingDay == nil || *account.StatementClosingDay != 19 {
				t.Fatalf("statement closing day = %v, want 19", account.StatementClosingDay)
			}
		}
	}
	if !found {
		t.Fatal("seeded model has no debt account")
	}
	if pack.AnchorDate() != "2026-01-31" {
		t.Fatalf("anchor date = %q, want 2026-01-31", pack.AnchorDate())
	}
	shortfall, err := Load(PackSafeSpendingShortfall)
	if err != nil {
		t.Fatal(err)
	}
	if shortfall.AnchorDate() != "2026-02-10" {
		t.Fatalf("shortfall anchor date = %q, want 2026-02-10", shortfall.AnchorDate())
	}
}

// Both safe-spending packs pay monthly (salary on the 1st; the partner
// schedule carries a source account, so it never enters income), so the
// retired per-paycheck goal of 725 carries over unchanged as the monthly
// goal: one paycheck per month takes the whole share. The seeded stamp is
// the pack anchor day, so browser specs open past onboarding.
func TestSafeSpendingPacksSeedFinancialProfile(t *testing.T) {
	for _, tc := range []struct {
		pack      string
		onboarded string
	}{
		{PackSafeSpending, "2026-01-31T00:00:00Z"},
		{PackSafeSpendingShortfall, "2026-02-10T00:00:00Z"},
	} {
		t.Run(tc.pack, func(t *testing.T) {
			db, err := sqlite.SetupDatabase(filepath.Join(t.TempDir(), tc.pack+".db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = db.Close() })
			scoped, pack, err := SeedUser(db, "https://issuer.test", tc.pack+"-seed", tc.pack)
			if err != nil {
				t.Fatal(err)
			}
			seeded, ok := pack.Profile()
			if !ok || seeded == nil {
				t.Fatalf("pack %q has no profile seed", tc.pack)
			}
			if seeded.MonthlySavingsGoal != 725 || seeded.OnboardedAt == nil || *seeded.OnboardedAt != tc.onboarded {
				t.Fatalf("profile seed = %+v, want goal 725 onboarded %s", seeded, tc.onboarded)
			}
			profile, err := scoped.GetFinancialProfile()
			if err != nil || profile == nil || profile.MonthlySavingsGoal != 725 ||
				profile.OnboardedAt == nil || *profile.OnboardedAt != tc.onboarded {
				t.Fatalf("seeded profile = %+v, %v", profile, err)
			}
			model, err := scoped.LoadModel()
			if err != nil || model == nil {
				t.Fatalf("load seeded model: %v", err)
			}
			settings, err := scoped.GetSafeSpendingSettings()
			if err != nil || settings == nil {
				t.Fatalf("load seeded settings: %v", err)
			}
			cut, err := domain.DayCloseUnix(pack.AnchorDate())
			if err != nil {
				t.Fatal(err)
			}
			summary := safespending.BuildAtCut(model, settings, profile, cut)
			if len(summary.Paychecks) == 0 {
				t.Fatalf("pack %q produced no paychecks", tc.pack)
			}
			for _, paycheck := range summary.Paychecks {
				if paycheck.SavingsGoal != 725 {
					t.Fatalf("pack %q paycheck %s share = %v, want 725 (one paycheck per month)", tc.pack, paycheck.Date, paycheck.SavingsGoal)
				}
			}
		})
	}
}

func TestPackSeedRoundTrip(t *testing.T) {
	names, err := Names()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			db, err := sqlite.SetupDatabase(filepath.Join(t.TempDir(), "edge.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = db.Close() })
			scoped, pack, err := SeedUser(db, "https://issuer.test", "edge-seed", name)
			if err != nil {
				t.Fatal(err)
			}
			model, err := scoped.LoadModel()
			if err != nil {
				t.Fatal(err)
			}
			seedModel, ok := pack.Model()
			if !ok {
				t.Fatalf("pack %q has no model seed", name)
			}
			if len(model.Accounts) != len(seedModel.Accounts) {
				t.Fatalf("accounts = %d, want %d", len(model.Accounts), len(seedModel.Accounts))
			}
			if len(model.Transactions) != len(seedModel.Transactions) {
				t.Fatalf("transactions = %d, want %d", len(model.Transactions), len(seedModel.Transactions))
			}
			if len(model.Schedules) != len(seedModel.Schedules) {
				t.Fatalf("rules = %d, want %d", len(model.Schedules), len(seedModel.Schedules))
			}
			byID := map[string]string{}
			for _, transaction := range model.Transactions {
				byID[transaction.ID] = transaction.Name
			}
			for _, want := range seedModel.Transactions {
				got, ok := byID[want.ID]
				if !ok {
					t.Fatalf("transaction %q missing after seed", want.ID)
				}
				if got != want.Name {
					t.Fatalf("transaction %q name = %q, want byte-identical %q", want.ID, got, want.Name)
				}
			}
		})
	}
}
