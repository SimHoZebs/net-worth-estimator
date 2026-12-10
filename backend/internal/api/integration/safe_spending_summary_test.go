package integration

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/authorization"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store/adapters/sqlite"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func TestSafeSpendingSummaryExcludesUnclaimedPendingIncomeFromLedger(t *testing.T) {
	scoped := openAPIStore(t)
	now := time.Now().UTC()
	fundingDate := time.Date(now.Year(), now.Month()+1, 1, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	if _, err := scoped.CreateAccount(types.Account{ID: "checking", Name: "Checking", Kind: types.AccountKindCash, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	amount := func(value string) types.TransactionAmountResolution {
		return types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": value}, Inputs: map[string]types.AmountInputBinding{}}
	}
	if _, err := scoped.CreateSchedule(types.Schedule{
		ID: "funding", Name: "Selected funding schedule", Destinations: []string{"checking"},
		Amount: amount("7458.34"), Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate},
		StartDate: fundingDate, Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := scoped.CreateSchedule(types.Schedule{
		ID: "commitments", Name: "Period commitments", SourceAccountID: ptr("checking"),
		Amount: amount("5845.45"), Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate},
		StartDate: fundingDate, EndDate: &fundingDate, Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	available := 7768.96
	occurredAt := now.Add(-2 * time.Hour).Unix()
	historicalAt := now.AddDate(0, 0, -45).Unix()
	if _, err := scoped.ApplySync([]store.SyncCheckpoint{{
		AccountID: "checking", Balance: 345.33, AvailableBalance: &available,
		ObservedAt: now.Add(-time.Hour).Unix(), Source: store.SourceBankSync, Provider: store.ProviderSimpleFIN,
	}}, []store.BankDirective{
		{Upsert: &store.BankUpsert{
			Transaction: types.Transaction{
				Name: "Unrelated bank descriptor", Source: store.SourceBankSync, Destinations: []string{"checking"},
				Amount: amount("7423.63"), TransactionTime: occurredAt, Enabled: false, Pending: true,
			},
			Keys: []store.BankKey{{Provider: store.ProviderSimpleFIN, AccountID: "bridge-checking", TransactionID: "pending-income"}},
			Facts: &types.TransactionFacts{
				Description: "Unrelated bank descriptor", Amount: "7423.63", Currency: "USD", PostedTime: occurredAt,
				Metadata: map[string]string{"category": "PAYROLL"},
			},
		}},
		{Upsert: &store.BankUpsert{
			Transaction: types.Transaction{
				Name: "Prior payroll", Source: store.SourceBankSync, Destinations: []string{"checking"},
				Amount: amount("500"), TransactionTime: historicalAt, PostedTime: historicalAt, Enabled: true,
			},
			Keys: []store.BankKey{{Provider: store.ProviderSimpleFIN, AccountID: "bridge-checking", TransactionID: "historical-income"}},
			Facts: &types.TransactionFacts{
				Description: "Prior payroll", Amount: "500", Currency: "USD", PostedTime: historicalAt,
				Metadata: map[string]string{"category": "PAYROLL"},
			},
		}},
	}); err != nil {
		t.Fatal(err)
	}
	// The first funding date is still upcoming, so the ledger starts there.
	if err := scoped.SetSafeSpendingSettings(types.SafeSpendingSettings{
		CardPayoffDay: 1, CashAccountIDs: []string{"checking"},
		IncomeScheduleIDs: []string{"funding"}, BillScheduleIDs: []string{"commitments"}, CardAccountIDs: []string{},
	}); err != nil {
		t.Fatal(err)
	}

	response := doRowRequest(t, New(scoped, Config{}), http.MethodGet, "/v1/safe-spending-summary", "")
	if response.Code != http.StatusOK {
		t.Fatalf("summary status = %d, body %s", response.Code, response.Body.String())
	}
	var got types.SafeSpendingSummary
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	// The unrelated pending bank credit stays out of the ledger: the first
	// paycheck carries its scheduled amount minus the in-period commitments.
	// The commitments fall due on the next paycheck itself, so spare cash
	// stays whole: nothing is due before it.
	billsSplit := 0.0
	if len(got.Paychecks) > 0 && got.Paychecks[0].BillsPaid != nil && got.Paychecks[0].BillsScheduled != nil {
		billsSplit = *got.Paychecks[0].BillsPaid + *got.Paychecks[0].BillsScheduled
	}
	if got.Cash.Available == nil || *got.Cash.Available != available ||
		len(got.Paychecks) == 0 || got.Paychecks[0].Amount == nil || *got.Paychecks[0].Amount != 7458.34 ||
		billsSplit != 5845.45 ||
		got.Paychecks[0].Left == nil || *got.Paychecks[0].Left != 1612.89 ||
		got.Cash.Spare == nil || *got.Cash.Spare != available {
		value := func(v *float64) any {
			if v == nil {
				return nil
			}
			return *v
		}
		t.Fatalf("ledger summary: checking=%v left=%v spare=%v full=%+v",
			value(got.Cash.Available), value(got.Paychecks[0].Left), value(got.Cash.Spare), got)
	}
}

func TestSafeSpendingSummaryHTTPAndUserIsolation(t *testing.T) {
	db, err := sqlite.SetupDatabase(filepath.Join(t.TempDir(), "summary-shared.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	day := time.Now().UTC().Format("2006-01-02")
	midnight, _ := time.Parse("2006-01-02", day)
	for i, subject := range []string{"alice", "bob"} {
		t.Run(subject, func(t *testing.T) {
			const issuer = "https://identity.example"
			st, err := db.EnsureUser(authorization.ActorKey(issuer, subject), issuer, subject)
			if err != nil {
				t.Fatal(err)
			}
			cash := 1000.0 + float64(i)*100
			account := "same-account"
			model := &types.FinancialModel{Accounts: []types.Account{{ID: account, Name: subject, Kind: "cash", Enabled: true}}, Checkpoints: []types.Checkpoint{{AccountID: account, Balance: cash + 50, AvailableBalance: &cash, ObservedAt: midnight.Unix() - 1}}, Schedules: []types.Schedule{{ID: "same-bill", Name: subject + " bill", SourceAccountID: &account, Amount: types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "20"}, Inputs: map[string]types.AmountInputBinding{}}, Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate}, StartDate: day, Enabled: true}}}
			if i == 1 {
				model.Accounts[0].DisplayBasis = types.DisplayBasisPosted
			}
			income := model.Schedules[0]
			income.ID = "income"
			income.SourceAccountID = nil
			income.Destinations = []string{account}
			income.StartDate = midnight.AddDate(0, 0, 1).Format("2006-01-02")
			model.Schedules = append(model.Schedules, income)
			model.Checkpoints = nil // Available balances are bank evidence, not owner import rows.
			if _, err := st.(store.FixtureStore).ImportModel(model); err != nil {
				t.Fatal(err)
			}
			if _, err := st.ApplySync([]store.SyncCheckpoint{{AccountID: account, Balance: cash + 50, AvailableBalance: &cash, ObservedAt: midnight.Unix() - 1, Source: store.SourceBankSync, Provider: store.ProviderSimpleFIN}}, nil); err != nil {
				t.Fatal(err)
			}
			// Tomorrow's income is the first ledger paycheck, so the bills
			// window starts at today's cut and today's bill stays visible
			// in it as overdue for its period.
			if err := st.SetSafeSpendingSettings(types.SafeSpendingSettings{CardPayoffDay: midnight.AddDate(0, 0, 1).Day(), IncomeScheduleIDs: []string{"income"}, CashAccountIDs: []string{account}, BillScheduleIDs: []string{"same-bill"}}); err != nil {
				t.Fatal(err)
			}
			if err := st.SetFinancialProfile(types.FinancialProfile{MonthlySavingsGoal: float64(25 + i)}); err != nil {
				t.Fatal(err)
			}
		})
	}
	// Read after both users have seeded the same identities, not before a
	// second tenant exists. This catches accidental unscoped table reads.
	for i, subject := range []string{"alice", "bob"} {
		st, err := db.EnsureUser(authorization.ActorKey("https://identity.example", subject), "https://identity.example", subject)
		if err != nil {
			t.Fatal(err)
		}
		handler := New(st, Config{ReadOnly: true})
		response := doRowRequest(t, handler, http.MethodGet, "/v1/safe-spending-summary", "")
		if response.Code != 200 {
			t.Fatalf("%s: %d %s", subject, response.Code, response.Body.String())
		}
		if response.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("cache policy %v", response.Header())
		}
		var got types.SafeSpendingSummary
		if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		loaded, err := st.LoadModel()
		if err != nil {
			t.Fatal(err)
		}
		revision, err := store.ModelETag(loaded)
		if err != nil {
			t.Fatal(err)
		}
		wantCash := 1000.0 + float64(i)*100
		if i == 1 {
			wantCash += 50 // Bob chose posted while Alice kept available.
		}
		// The monthly bill recurs from today into the first period: today's
		// occurrence is inside the bills window with no exact claim, and
		// next month's falls inside the first paycheck period.
		// Today's overdue occurrence surfaces as a due item (the top-level
		// bill list is internal now), and next month's lands in the first
		// paycheck's bill rows.
		if got.CashAsOf != day || got.Revision != revision || len(got.Cash.DueItems) != 1 ||
			got.Cash.DueItems[0].Kind != "bill" || got.Cash.DueItems[0].Name != subject+" bill" || got.Cash.DueItems[0].Date != day ||
			len(got.Paychecks) == 0 || len(got.Paychecks[0].Bills) != 1 || got.Paychecks[0].Bills[0].Name != subject+" bill" || got.Paychecks[0].Bills[0].Status != "unpaid" {
			t.Fatalf("%s summary %+v", subject, got)
		}
		// The pre-payday bill is overdue, so cash reflects the account display basis.
		if got.Cash.Available == nil || *got.Cash.Available != wantCash {
			t.Fatalf("%s summary did not follow account display basis: %+v", subject, got)
		}
		// The tenant income is 20 per paycheck and one 20 bill lands in the
		// first period, so left is income minus dues minus the tenant goal.
		if len(got.Paychecks) == 0 || got.Paychecks[0].Left == nil ||
			got.Paychecks[0].SavingsGoal != float64(25+i) ||
			*got.Paychecks[0].Left != 20-20-float64(25+i) {
			t.Fatalf("%s did not use the tenant's savings goal: %+v", subject, got)
		}
	}
}
