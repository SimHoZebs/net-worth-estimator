package integration

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func decodeQueryBody(t *testing.T, response map[string]json.RawMessage, key string) []json.RawMessage {
	t.Helper()
	var items []json.RawMessage
	if err := json.Unmarshal(response[key], &items); err != nil {
		t.Fatalf("decode %s: %v", key, err)
	}
	return items
}

func TestNarrowQueriesRoundTrip(t *testing.T) {
	database := openAPIStore(t)
	handler := New(database, Config{})

	created := doRowRequest(t, handler, http.MethodPost, "/v1/accounts", `{"name":"Checking","kind":"cash","enabled":true}`)
	if created.Code != http.StatusOK {
		t.Fatalf("create account status = %d, body %s", created.Code, created.Body.String())
	}
	var accountPayload struct {
		Result struct {
			ID string `json:"id"`
		} `json:"value"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &accountPayload); err != nil {
		t.Fatalf("decode account: %v", err)
	}
	accountID := accountPayload.Result.ID

	transaction := doRowRequest(t, handler, http.MethodPost, "/v1/transactions",
		`{"name":"Pay","sourceAccountId":null,"destinations":["`+accountID+`"],"amount":{"resolver":"expression","config":{"expression":"10"},"inputs":{}},"date":"2026-08-01","enabled":true}`)
	if transaction.Code != http.StatusOK {
		t.Fatalf("create transaction status = %d, body %s", transaction.Code, transaction.Body.String())
	}
	rule := doRowRequest(t, handler, http.MethodPost, "/v1/schedules",
		`{"name":"Salary","sourceAccountId":null,"destinations":["`+accountID+`"],"amount":{"resolver":"expression","config":{"expression":"10"},"inputs":{}},"recurrence":{"unit":"month","interval":1,"monthlyMode":"byDate"},"startDate":"2026-02-01","enabled":true,"priority":1}`)
	if rule.Code != http.StatusOK {
		t.Fatalf("create rule status = %d, body %s", rule.Code, rule.Body.String())
	}
	if _, err := database.SaveCheckpoint(types.Checkpoint{AccountID: accountID, Balance: 100, Source: store.SourceUser, ObservedAt: 1769903999}); err != nil {
		t.Fatalf("seed checkpoint: %v", err)
	}
	evaluation := doRowRequest(t, handler, http.MethodPost, "/v1/evaluations",
		`{"type":"netWorthThreshold","name":"Reach target","enabled":true,"config":{"target":500}}`)
	if evaluation.Code != http.StatusOK {
		t.Fatalf("create evaluation status = %d, body %s", evaluation.Code, evaluation.Body.String())
	}

	get := func(path string) map[string]json.RawMessage {
		t.Helper()
		response := doRowRequest(t, handler, http.MethodGet, path, "")
		if response.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, body %s", path, response.Code, response.Body.String())
		}
		var payload map[string]json.RawMessage
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("decode %s: %v", path, err)
		}
		var revision string
		if err := json.Unmarshal(payload["revision"], &revision); err != nil || revision == "" {
			t.Fatalf("GET %s missing revision: %s", path, response.Body.String())
		}
		return payload
	}

	balances := get("/v1/accounts/balances?asOf=2026-02-01")
	balanceRows := decodeQueryBody(t, balances, "accounts")
	if len(balanceRows) != 1 {
		t.Fatalf("balances rows = %d, want 1", len(balanceRows))
	}
	var balance struct {
		Balance       float64 `json:"balance"`
		ObservedOn    string  `json:"observedOn"`
		HasCheckpoint bool    `json:"hasCheckpoint"`
		Archived      bool    `json:"archived"`
	}
	if err := json.Unmarshal(balanceRows[0], &balance); err != nil {
		t.Fatalf("decode balance row: %v", err)
	}
	if balance.Balance != 100 || balance.ObservedOn != "2026-01-31" || !balance.HasCheckpoint || balance.Archived {
		t.Fatalf("balance row = %+v, want current 100 on 2026-01-31 (start-day schedule omitted), checked, active", balance)
	}

	transactions := get("/v1/transactions?accountId=" + accountID)
	if len(decodeQueryBody(t, transactions, "transactions")) != 1 {
		t.Fatalf("transactions for account = %s, want only the transaction", transactions["transactions"])
	}
	rules := get("/v1/schedules?accountId=" + accountID)
	ruleRows := decodeQueryBody(t, rules, "schedules")
	if len(ruleRows) != 1 {
		t.Fatalf("recurrence rules for account = %s, want 1 row", rules["schedules"])
	}
	var ruleRow struct {
		ID         string           `json:"id"`
		Recurrence types.Recurrence `json:"recurrence"`
	}
	if err := json.Unmarshal(ruleRows[0], &ruleRow); err != nil {
		t.Fatalf("decode rule row: %v", err)
	}
	if ruleRow.Recurrence.Unit != "month" || ruleRow.Recurrence.Interval != 1 || ruleRow.Recurrence.MonthlyMode != "byDate" {
		t.Fatalf("rule cadence = %+v, want monthly byDate", ruleRow.Recurrence)
	}
	if len(decodeQueryBody(t, get("/v1/transactions"), "transactions")) != 1 {
		t.Fatal("/v1/transactions returned no rows")
	}
	if len(decodeQueryBody(t, get("/v1/schedules"), "schedules")) != 1 {
		t.Fatal("/v1/schedules returned no rows")
	}

	catalog := get("/v1/transactions/catalog")
	if len(decodeQueryBody(t, catalog, "items")) != 2 {
		t.Fatalf("catalog items = %s, want 2", catalog["items"])
	}

	summary := get("/v1/evaluations/summary")
	var tables struct {
		NetWorthThreshold []struct {
			InstanceID string `json:"instanceId"`
		} `json:"netWorthThreshold"`
	}
	if err := json.Unmarshal(summary["evaluations"], &tables); err != nil {
		t.Fatalf("decode summary: %v", err)
	}
	if len(tables.NetWorthThreshold) != 1 {
		t.Fatalf("threshold rows = %d, want 1", len(tables.NetWorthThreshold))
	}

	filtered := get("/v1/checkpoints?accountId=" + accountID + "&since=2026-01-01&until=2026-12-31")
	if len(decodeQueryBody(t, filtered, "checkpoints")) != 1 {
		t.Fatalf("checkpoints = %s, want 1", filtered["checkpoints"])
	}
	empty := get("/v1/checkpoints?accountId=" + accountID + "&since=2027-01-01")
	if len(decodeQueryBody(t, empty, "checkpoints")) != 0 {
		t.Fatalf("future checkpoints = %s, want 0", empty["checkpoints"])
	}

	revisions := map[string]string{}
	for _, path := range []string{
		"/v1/accounts/balances?asOf=2026-02-01",
		"/v1/transactions?accountId=" + accountID,
		"/v1/transactions/catalog",
		"/v1/evaluations/summary",
		"/v1/checkpoints?accountId=" + accountID,
	} {
		var revision string
		if err := json.Unmarshal(get(path)["revision"], &revision); err != nil {
			t.Fatalf("revision %s: %v", path, err)
		}
		revisions[path] = revision
	}
	for path, revision := range revisions {
		if revision != revisions["/v1/accounts/balances?asOf=2026-02-01"] {
			t.Fatalf("revision skew: %s = %s", path, revision)
		}
	}
}

func TestAccountBalancesExposeLinkedInstitution(t *testing.T) {
	database := openAPIStore(t)
	handler := New(database, Config{})
	created := doRowRequest(t, handler, http.MethodPost, "/v1/accounts",
		`{"name":"Checking 8472","kind":"cash","enabled":true}`)
	if created.Code != http.StatusOK {
		t.Fatalf("create account status = %d, body %s", created.Code, created.Body.String())
	}
	var payload struct {
		Result struct {
			ID string `json:"id"`
		} `json:"value"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode account: %v", err)
	}
	if _, err := database.SaveAccountLink(store.AccountLink{
		BridgeAccountID: "sf2.test.checking",
		ModelAccountID:  payload.Result.ID,
		BridgeName:      "Chase Checking 8472",
		Institution:     "Chase",
		Currency:        "USD",
		Origin:          store.LinkOriginAuto,
	}); err != nil {
		t.Fatalf("save link: %v", err)
	}
	response := doRowRequest(t, handler, http.MethodGet, "/v1/accounts/balances?asOf=2026-03-10", "")
	if response.Code != http.StatusOK {
		t.Fatalf("balances status = %d, body %s", response.Code, response.Body.String())
	}
	var balancesPayload map[string]json.RawMessage
	if err := json.Unmarshal(response.Body.Bytes(), &balancesPayload); err != nil {
		t.Fatalf("decode balances: %v", err)
	}
	rows := decodeQueryBody(t, balancesPayload, "accounts")
	if len(rows) != 1 {
		t.Fatalf("accounts = %d, want 1", len(rows))
	}
	var row struct {
		ID          string  `json:"id"`
		Institution *string `json:"institution"`
		SyncedName  *string `json:"syncedName"`
		Currency    *string `json:"currency"`
	}
	if err := json.Unmarshal(rows[0], &row); err != nil {
		t.Fatalf("decode balance row: %v", err)
	}
	if row.Institution == nil || *row.Institution != "Chase" {
		t.Errorf("institution = %+v, want Chase", row.Institution)
	}
	if row.SyncedName == nil || *row.SyncedName != "Chase Checking 8472" {
		t.Errorf("syncedName = %+v, want bridge name", row.SyncedName)
	}
	if row.Currency == nil || *row.Currency != "USD" {
		t.Errorf("currency = %+v, want USD", row.Currency)
	}
}

func TestListTransactionsReportsVoid(t *testing.T) {
	database := openAPIStore(t)
	handler := New(database, Config{})
	created := doRowRequest(t, handler, http.MethodPost, "/v1/accounts",
		`{"id":"card","name":"Card","kind":"cash","enabled":true}`)
	if created.Code != http.StatusOK {
		t.Fatalf("seed account status = %d, body %s", created.Code, created.Body.String())
	}
	owner := doRowRequest(t, handler, http.MethodPost, "/v1/transactions",
		`{"name":"Settled","destinations":["card"],"amount":{"resolver":"expression","config":{"expression":"10"},"inputs":{}},"date":"2026-08-01","enabled":true}`)
	if owner.Code != http.StatusOK {
		t.Fatalf("create transaction status = %d, body %s", owner.Code, owner.Body.String())
	}
	bank := types.Transaction{
		Name: "Vanished auth", Source: store.SourceBankSync, SourceAccountID: ptr("card"),
		Amount:          types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "42.10"}, Inputs: map[string]types.AmountInputBinding{}},
		PostedTime:      1785628800,
		TransactionTime: 1785628800,
		Enabled:         false,
		Pending:         true,
	}
	if _, err := database.ApplySync(nil, []store.BankDirective{{
		Upsert: &store.BankUpsert{Transaction: bank, Keys: []store.BankKey{{Provider: store.ProviderSimpleFIN, AccountID: "bridge-card", TransactionID: "auth1"}}},
	}}); err != nil {
		t.Fatalf("bank upsert: %v", err)
	}
	model, err := database.LoadModel()
	if err != nil || len(model.Transactions) != 2 {
		t.Fatalf("transactions = %+v, err %v", model.Transactions, err)
	}
	var bankID string
	for _, transaction := range model.Transactions {
		if transaction.Source == store.SourceBankSync {
			bankID = transaction.ID
		}
	}
	if bankID == "" {
		t.Fatalf("bank transaction missing in %+v", model.Transactions)
	}
	if _, err := database.ApplySync(nil, []store.BankDirective{{Void: bankID}}); err != nil {
		t.Fatalf("bank void: %v", err)
	}
	settled := types.Transaction{
		Name: "Settled bank charge", Source: store.SourceBankSync, SourceAccountID: ptr("card"),
		Amount:          types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "18.50"}, Inputs: map[string]types.AmountInputBinding{}},
		PostedTime:      1785715200,
		TransactionTime: 1785715200,
		Enabled:         true,
	}
	if _, err := database.ApplySync(nil, []store.BankDirective{{
		Upsert: &store.BankUpsert{Transaction: settled, Keys: []store.BankKey{{Provider: store.ProviderSimpleFIN, AccountID: "bridge-card", TransactionID: "post1"}}},
	}}); err != nil {
		t.Fatalf("bank settled upsert: %v", err)
	}
	response := doRowRequest(t, handler, http.MethodGet, "/v1/transactions", "")
	if response.Code != http.StatusOK {
		t.Fatalf("list status = %d, body %s", response.Code, response.Body.String())
	}
	// Transaction rows carry no readOnly field: every row is editable.
	if strings.Contains(response.Body.String(), `"readOnly"`) {
		t.Fatalf("transaction rows still carry readOnly: %s", response.Body.String())
	}
	var payload struct {
		Transactions []struct {
			ID        string `json:"id"`
			Void      bool   `json:"void"`
			SyncOwned bool   `json:"syncOwned"`
		} `json:"transactions"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	seen := map[string]struct {
		void, syncOwned bool
	}{}
	for _, row := range payload.Transactions {
		seen[row.ID] = struct {
			void, syncOwned bool
		}{row.Void, row.SyncOwned}
	}
	if len(seen) != 3 {
		t.Fatalf("rows = %+v, want owner, void, and settled bank rows", payload.Transactions)
	}
	if !seen[bankID].void {
		t.Fatalf("bank row void = false, want the sync void flag reported")
	}
	for _, transaction := range model.Transactions {
		if transaction.Source != store.SourceBankSync && seen[transaction.ID].void {
			t.Fatalf("owner row %s void = true, want false", transaction.ID)
		}
	}
	// Every bank row is owner-editable: pending and settled rows participate
	// like manual actuals and void rows may be edited or restored. The raw
	// body check above pins the absence of any per-row readOnly field.
}

func TestListTransactionsExcludesPlannedPurchases(t *testing.T) {
	database := openAPIStore(t)
	handler := New(database, Config{})
	account := doRowRequest(t, handler, http.MethodPost, "/v1/accounts", `{"id":"cash","name":"Cash","kind":"cash","minBalance":0,"enabled":true}`)
	if account.Code != http.StatusOK {
		t.Fatalf("create account status = %d, body %s", account.Code, account.Body.String())
	}
	normal := doRowRequest(t, handler, http.MethodPost, "/v1/transactions",
		`{"id":"01900000-0000-7000-8000-000000000031","name":"Groceries","sourceAccountId":"cash","destinations":[],"amount":{"resolver":"expression","config":{"expression":"42.5"},"inputs":{}},"date":"2026-08-01","enabled":true}`)
	if normal.Code != http.StatusOK {
		t.Fatalf("create transaction status = %d, body %s", normal.Code, normal.Body.String())
	}
	marker := doRowRequest(t, handler, http.MethodPost, "/v1/planned-purchases",
		`{"id":"01900000-0000-7000-8000-000000000032","name":"Laptop","fundingAccountId":"cash","cost":500,"earliestDate":"2026-02-01","enabled":true,"priority":0}`)
	if marker.Code != http.StatusOK {
		t.Fatalf("create purchase status = %d, body %s", marker.Code, marker.Body.String())
	}

	response := doRowRequest(t, handler, http.MethodGet, "/v1/transactions", "")
	if response.Code != http.StatusOK {
		t.Fatalf("GET /v1/transactions status = %d, body %s", response.Code, response.Body.String())
	}
	var payload struct {
		Transactions []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"transactions"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode /v1/transactions: %v", err)
	}
	if len(payload.Transactions) != 1 || payload.Transactions[0].ID != "01900000-0000-7000-8000-000000000031" {
		t.Fatalf("GET /v1/transactions rows = %+v, want only the non-purchase transaction", payload.Transactions)
	}
	rulesResponse := doRowRequest(t, handler, http.MethodGet, "/v1/schedules", "")
	if rulesResponse.Code != http.StatusOK {
		t.Fatalf("GET /v1/schedules status = %d, body %s", rulesResponse.Code, rulesResponse.Body.String())
	}
	var rulesPayload struct {
		Schedules []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"schedules"`
	}
	if err := json.Unmarshal(rulesResponse.Body.Bytes(), &rulesPayload); err != nil {
		t.Fatalf("decode /v1/schedules: %v", err)
	}
	if len(rulesPayload.Schedules) != 0 {
		t.Fatalf("GET /v1/schedules rows = %+v, want none", rulesPayload.Schedules)
	}

	// The purchase row stays in the model: planned purchases remain
	// distinct from transactions instead of vanishing.
	model := doRowRequest(t, handler, http.MethodGet, "/v1/financial-model", "")
	if model.Code != http.StatusOK {
		t.Fatalf("model status = %d, body %s", model.Code, model.Body.String())
	}
	var read struct {
		Model types.FinancialModel `json:"model"`
	}
	if err := json.Unmarshal(model.Body.Bytes(), &read); err != nil {
		t.Fatalf("decode model: %v", err)
	}
	if len(read.Model.Transactions) != 1 {
		t.Fatalf("transactions = %d, want 1", len(read.Model.Transactions))
	}
	kept := false
	for _, purchase := range read.Model.PlannedPurchases {
		if purchase.ID == "01900000-0000-7000-8000-000000000032" {
			kept = true
		}
	}
	if !kept {
		t.Fatal("planned purchase missing from saved model")
	}

	// Reads keep working under read-only grants; only writes are blocked.
	readOnly := New(database, Config{ReadOnly: true})
	blocked := doRowRequest(t, readOnly, http.MethodGet, "/v1/transactions", "")
	if blocked.Code != http.StatusOK {
		t.Fatalf("read-only list status = %d, body %s", blocked.Code, blocked.Body.String())
	}
	var listed struct {
		Transactions []struct {
			ID string `json:"id"`
		} `json:"transactions"`
	}
	if err := json.Unmarshal(blocked.Body.Bytes(), &listed); err != nil {
		t.Fatalf("decode read-only list: %v", err)
	}
	if len(listed.Transactions) != 1 {
		t.Fatalf("read-only rows = %+v, want only the non-purchase transaction", listed.Transactions)
	}
}

func ptr(s string) *string { return &s }

func TestAccountBalancesReportCurrentSeparatelyFromObserved(t *testing.T) {
	database := openAPIStore(t)
	handler := New(database, Config{})

	created := doRowRequest(t, handler, http.MethodPost, "/v1/accounts", `{"name":"Checking","kind":"cash","enabled":true}`)
	if created.Code != http.StatusOK {
		t.Fatalf("create account status = %d, body %s", created.Code, created.Body.String())
	}
	var accountPayload struct {
		Result struct {
			ID string `json:"id"`
		} `json:"value"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &accountPayload); err != nil {
		t.Fatalf("decode account: %v", err)
	}
	accountID := accountPayload.Result.ID

	// 09:00 observed 1000 by instant; an 11:00 manual actual of -100 follows.
	if _, err := database.SaveCheckpoint(types.Checkpoint{AccountID: accountID, Balance: 1000, Source: store.SourceUser, ObservedAt: 1773133200}); err != nil {
		t.Fatalf("seed checkpoint: %v", err)
	}
	spent := doRowRequest(t, handler, http.MethodPost, "/v1/transactions",
		`{"name":"Spend","sourceAccountId":"`+accountID+`","destinations":[],"amount":{"resolver":"expression","config":{"expression":"100"},"inputs":{}},"date":"2026-03-10","time":"11:00","enabled":true}`)
	if spent.Code != http.StatusOK {
		t.Fatalf("create transaction status = %d, body %s", spent.Code, spent.Body.String())
	}

	response := doRowRequest(t, handler, http.MethodGet, "/v1/accounts/balances?asOf=2026-03-10", "")
	if response.Code != http.StatusOK {
		t.Fatalf("GET balances status = %d, body %s", response.Code, response.Body.String())
	}
	var payload struct {
		Accounts []struct {
			Balance         float64  `json:"balance"`
			ObservedBalance *float64 `json:"observedBalance"`
			ObservedAt      *int64   `json:"observedAt"`
		} `json:"accounts"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode balances: %v", err)
	}
	if len(payload.Accounts) != 1 {
		t.Fatalf("accounts = %d, want 1", len(payload.Accounts))
	}
	row := payload.Accounts[0]
	if row.Balance != 900 {
		t.Fatalf("current balance = %v, want 900 (checkpoint plus later actual)", row.Balance)
	}
	if row.ObservedBalance == nil || *row.ObservedBalance != 1000 {
		t.Fatalf("observed balance = %+v, want 1000 separately", row.ObservedBalance)
	}
	if row.ObservedAt == nil || *row.ObservedAt != 1773133200 {
		t.Fatalf("observed timestamp = %+v, want the exact instant", row.ObservedAt)
	}
}

func TestCurrentReadsDefaultToTodayWithActualsAndNoScheduledGuesses(t *testing.T) {
	database := openAPIStore(t)
	handler := New(database, Config{})
	if _, err := database.CreateAccount(types.Account{ID: "checking", Name: "Checking", Kind: types.AccountKindCash, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	todayISO := today.Format("2006-01-02")
	checkpointAt := today.Add(-12 * time.Hour).Unix()
	if _, err := database.SaveCheckpoint(types.Checkpoint{AccountID: "checking", Balance: 1000, Source: store.SourceUser, ObservedAt: checkpointAt}); err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreateTransaction(types.Transaction{
		ID: "01900000-0000-7000-8000-000000000041", Name: "Today actual", SourceAccountID: ptr("checking"),
		Amount:          types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "100"}, Inputs: map[string]types.AmountInputBinding{}},
		TransactionTime: today.Unix(), PostedTime: today.Unix(), Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreateSchedule(types.Schedule{
		ID: "01900000-0000-7000-8000-000000000042", Name: "Today guess", SourceAccountID: ptr("checking"),
		Amount:     types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "75"}, Inputs: map[string]types.AmountInputBinding{}},
		Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate},
		StartDate:  todayISO, Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}

	balances := doRowRequest(t, handler, http.MethodGet, "/v1/accounts/balances", "")
	if balances.Code != http.StatusOK {
		t.Fatalf("default balances status = %d, body %s", balances.Code, balances.Body.String())
	}
	var payload struct {
		AsOf     string `json:"asOf"`
		Accounts []struct {
			Balance         float64  `json:"balance"`
			ObservedBalance *float64 `json:"observedBalance"`
			ObservedAt      *int64   `json:"observedAt"`
		} `json:"accounts"`
	}
	if err := json.Unmarshal(balances.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	nextISO := today.AddDate(0, 0, 1).Format("2006-01-02")
	if (payload.AsOf != todayISO && payload.AsOf != nextISO) || len(payload.Accounts) != 1 {
		t.Fatalf("default balances = %+v, want today's one-account read", payload)
	}
	row := payload.Accounts[0]
	if row.Balance != 900 || row.ObservedBalance == nil || *row.ObservedBalance != 1000 || row.ObservedAt == nil || *row.ObservedAt != checkpointAt {
		t.Fatalf("default balance row = %+v, want current 900 and observed 1000", row)
	}

	position := doRowRequest(t, handler, http.MethodPost, "/v1/position", `{}`)
	if position.Code != http.StatusOK {
		t.Fatalf("default position status = %d, body %s", position.Code, position.Body.String())
	}
	var positionPayload struct {
		Result *types.CurrentPosition `json:"result"`
	}
	if err := json.Unmarshal(position.Body.Bytes(), &positionPayload); err != nil {
		t.Fatal(err)
	}
	if positionPayload.Result == nil || positionPayload.Result.AsOfDate != payload.AsOf || len(positionPayload.Result.Accounts) != 1 || positionPayload.Result.Accounts[0].Balance != 900 {
		t.Fatalf("default position = %+v, want the same actual-only current cut as balances", positionPayload.Result)
	}
}

func TestAccountBalancesBlankUserStaysEmpty(t *testing.T) {
	database := openAPIStore(t)
	handler := New(database, Config{})
	for _, path := range []string{"/v1/accounts/balances", "/v1/accounts/balances?asOf=2026-03-10T10:00:00Z"} {
		response := doRowRequest(t, handler, http.MethodGet, path, "")
		if response.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, body %s", path, response.Code, response.Body.String())
		}
		var payload struct {
			Accounts []struct{} `json:"accounts"`
			AsOf     string     `json:"asOf"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("decode %s: %v", path, err)
		}
		if payload.Accounts == nil || len(payload.Accounts) != 0 {
			t.Fatalf("blank user accounts = %+v, want empty", payload.Accounts)
		}
		if payload.AsOf == "" {
			t.Fatalf("blank user response missing asOf")
		}
	}
}

func TestExactCutPositionAndAccountListAgree(t *testing.T) {
	database := openAPIStore(t)
	handler := New(database, Config{})
	created := doRowRequest(t, handler, http.MethodPost, "/v1/accounts", `{"name":"Checking","kind":"cash","enabled":true}`)
	if created.Code != http.StatusOK {
		t.Fatalf("create account status = %d, body %s", created.Code, created.Body.String())
	}
	var accountPayload struct {
		Result struct {
			ID string `json:"id"`
		} `json:"value"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &accountPayload); err != nil {
		t.Fatalf("decode account: %v", err)
	}
	accountID := accountPayload.Result.ID

	if _, err := database.SaveCheckpoint(types.Checkpoint{AccountID: accountID, Balance: 1000, Source: store.SourceUser, ObservedAt: 1773133200}); err != nil {
		t.Fatalf("seed checkpoint: %v", err)
	}
	spent := doRowRequest(t, handler, http.MethodPost, "/v1/transactions",
		`{"name":"Spend","sourceAccountId":"`+accountID+`","destinations":[],"amount":{"resolver":"expression","config":{"expression":"100"},"inputs":{}},"date":"2026-03-10","time":"11:00","enabled":true}`)
	if spent.Code != http.StatusOK {
		t.Fatalf("create transaction status = %d, body %s", spent.Code, spent.Body.String())
	}

	cut := "2026-03-10T10:00:00Z"
	position := doRowRequest(t, handler, http.MethodPost, "/v1/position", `{"asOfDate":"`+cut+`"}`)
	if position.Code != http.StatusOK {
		t.Fatalf("position status = %d, body %s", position.Code, position.Body.String())
	}
	var positionPayload struct {
		Result *types.CurrentPosition `json:"result"`
	}
	if err := json.Unmarshal(position.Body.Bytes(), &positionPayload); err != nil {
		t.Fatalf("decode position: %v", err)
	}
	balances := doRowRequest(t, handler, http.MethodGet, "/v1/accounts/balances?asOf="+cut, "")
	if balances.Code != http.StatusOK {
		t.Fatalf("balances status = %d, body %s", balances.Code, balances.Body.String())
	}
	var balancesPayload struct {
		Accounts []struct {
			Balance float64 `json:"balance"`
		} `json:"accounts"`
	}
	if err := json.Unmarshal(balances.Body.Bytes(), &balancesPayload); err != nil {
		t.Fatalf("decode balances: %v", err)
	}
	if len(positionPayload.Result.Accounts) != 1 || len(balancesPayload.Accounts) != 1 {
		t.Fatalf("account counts = %d/%d, want 1/1", len(positionPayload.Result.Accounts), len(balancesPayload.Accounts))
	}
	if positionPayload.Result.Accounts[0].Balance != 1000 || balancesPayload.Accounts[0].Balance != 1000 {
		t.Fatalf("exact-cut position=%v list=%v, want 1000/1000 (11:00 actual excluded)",
			positionPayload.Result.Accounts[0].Balance, balancesPayload.Accounts[0].Balance)
	}
}

func TestAccountWithoutObservationNormalizesExactCutDay(t *testing.T) {
	database := openAPIStore(t)
	handler := New(database, Config{})
	created := doRowRequest(t, handler, http.MethodPost, "/v1/accounts", `{"name":"Bare","kind":"cash","enabled":true}`)
	if created.Code != http.StatusOK {
		t.Fatalf("create account status = %d, body %s", created.Code, created.Body.String())
	}
	// An RFC 3339 cut must not echo as a date-only value: calendar fields
	// normalize to the parsed cut day while the exact instant stays out of
	// the date fields (there is no observation to timestamp).
	response := doRowRequest(t, handler, http.MethodGet, "/v1/accounts/balances?asOf=2026-03-10T10:00:00Z", "")
	if response.Code != http.StatusOK {
		t.Fatalf("balances status = %d, body %s", response.Code, response.Body.String())
	}
	var payload struct {
		AsOf     string `json:"asOf"`
		Accounts []struct {
			Balance         float64  `json:"balance"`
			ObservedOn      string   `json:"observedOn"`
			HasCheckpoint   bool     `json:"hasCheckpoint"`
			ObservedBalance *float64 `json:"observedBalance"`
			ObservedAt      *int64   `json:"observedAt"`
		} `json:"accounts"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode balances: %v", err)
	}
	if payload.AsOf != "2026-03-10" {
		t.Fatalf("asOf = %q, want normalized cut day 2026-03-10", payload.AsOf)
	}
	if len(payload.Accounts) != 1 {
		t.Fatalf("accounts = %d, want 1", len(payload.Accounts))
	}
	row := payload.Accounts[0]
	if row.ObservedOn != "2026-03-10" || row.HasCheckpoint || row.ObservedBalance != nil || row.ObservedAt != nil {
		t.Fatalf("unobserved row = %+v, want day-normalized empties", row)
	}
}

func TestAccountBalancesRejectsMalformedCut(t *testing.T) {
	database := openAPIStore(t)
	handler := New(database, Config{})
	// Malformed cuts are client input: 422, not 500.
	rejected := doRowRequest(t, handler, http.MethodGet, "/v1/accounts/balances?asOf=not-a-cut", "")
	if rejected.Code != http.StatusUnprocessableEntity {
		t.Fatalf("malformed cut status = %d, want 422, body %s", rejected.Code, rejected.Body.String())
	}
	// Valid date and exact cuts still pass on the empty user.
	for _, cut := range []string{"2026-03-10", "2026-03-10T10:00:00Z"} {
		response := doRowRequest(t, handler, http.MethodGet, "/v1/accounts/balances?asOf="+cut, "")
		if response.Code != http.StatusOK {
			t.Fatalf("cut %s status = %d, want 200, body %s", cut, response.Code, response.Body.String())
		}
	}
	// Omitted cut still uses the modeled default.
	defCut := doRowRequest(t, handler, http.MethodGet, "/v1/accounts/balances", "")
	if defCut.Code != http.StatusOK {
		t.Fatalf("default cut status = %d, want 200, body %s", defCut.Code, defCut.Body.String())
	}
}

func TestAccountBalancesRejectsPreparationIssuesAsClientInput(t *testing.T) {
	database := openAPIStore(t)
	if _, err := database.CreateAccount(types.Account{ID: "checking", Name: "Checking", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := database.SaveCheckpoint(types.Checkpoint{AccountID: "checking", Balance: 1000, ObservedAt: 1773219600}); err != nil {
		t.Fatal(err)
	}
	response := doRowRequest(t, New(database, Config{}), http.MethodGet, "/v1/accounts/balances?asOf=2026-03-10", "")
	if response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("future observation status = %d, want 422, body %s", response.Code, response.Body.String())
	}
}

func TestAccountListArchivedDebtUsesExactObservation(t *testing.T) {
	database := openAPIStore(t)
	handler := New(database, Config{})
	// Single-row debts are legacy fixtures: the debt row is seeded through
	// the store since POST /v1/accounts rejects kind=debt in favor of
	// POST /v1/loans. The cash row still exercises the accounts API.
	kinds := []string{"cash", "debt"}
	ids := map[string]string{}
	for _, kind := range kinds {
		if kind == "debt" {
			seeded, err := database.CreateAccount(types.Account{Name: kind, Kind: types.AccountKind(kind), Enabled: true})
			if err != nil {
				t.Fatalf("seed account: %v", err)
			}
			ids[kind] = seeded.ID
			continue
		}
		created := doRowRequest(t, handler, http.MethodPost, "/v1/accounts", `{"name":"`+kind+`","kind":"`+kind+`","enabled":true}`)
		if created.Code != http.StatusOK {
			t.Fatalf("create account status = %d, body %s", created.Code, created.Body.String())
		}
		var payload struct {
			Result struct {
				ID string `json:"id"`
			} `json:"value"`
		}
		if err := json.Unmarshal(created.Body.Bytes(), &payload); err != nil {
			t.Fatalf("decode account: %v", err)
		}
		ids[kind] = payload.Result.ID
	}
	// Archiving keys on configured terms, not kind: the debt account
	// carries terms so a zero observed balance archives it.
	termed := doRowRequest(t, handler, http.MethodPost, "/v1/payment-terms",
		`{"accountId":"`+ids["debt"]+`","minimumFixed":25,"dueDay":15}`)
	if termed.Code != http.StatusOK {
		t.Fatalf("save payment terms status = %d, body %s", termed.Code, termed.Body.String())
	}
	morning := int64(1773100800) + 9*3600
	evening := morning + 6*3600
	type observationSeed struct {
		date    string
		balance float64
		instant int64
	}
	// Same-day observations in both input orders must agree: the later
	// instant (nonzero) decides, not the row order.
	for _, order := range [][]observationSeed{
		{{"2026-03-10", 0.0, morning}, {"2026-03-10", -50.0, evening}},
		{{"2026-03-10", -50.0, evening}, {"2026-03-10", 0.0, morning}},
	} {
		for _, row := range order {
			if _, err := database.SaveCheckpoint(types.Checkpoint{AccountID: ids["debt"], Balance: row.balance, Source: store.SourceUser, ObservedAt: row.instant}); err != nil {
				t.Fatalf("seed checkpoint: %v", err)
			}
		}
		balances := doRowRequest(t, handler, http.MethodGet, "/v1/accounts/balances?asOf=2026-03-10", "")
		if balances.Code != http.StatusOK {
			t.Fatalf("balances status = %d, body %s", balances.Code, balances.Body.String())
		}
		var payload struct {
			Accounts []struct {
				Archived        bool     `json:"archived"`
				ObservedBalance *float64 `json:"observedBalance"`
				ObservedOn      string   `json:"observedOn"`
			} `json:"accounts"`
		}
		if err := json.Unmarshal(balances.Body.Bytes(), &payload); err != nil {
			t.Fatalf("decode balances: %v", err)
		}
		var debt *struct {
			Archived        bool     `json:"archived"`
			ObservedBalance *float64 `json:"observedBalance"`
			ObservedOn      string   `json:"observedOn"`
		}
		for i := range payload.Accounts {
			if payload.Accounts[i].ObservedBalance != nil {
				debt = &payload.Accounts[i]
			}
		}
		if debt == nil || debt.ObservedBalance == nil || *debt.ObservedBalance != -50 {
			t.Fatalf("later same-day observation must win regardless of input order: %+v", payload.Accounts)
		}
		if debt.Archived {
			t.Fatalf("nonzero observed balance must not archive: %+v", debt)
		}
		if debt.ObservedOn != "2026-03-10" {
			t.Fatalf("observedOn = %s, want the observation day", debt.ObservedOn)
		}
		// Before the latest stored observation the earlier zero applies.
		early := doRowRequest(t, handler, http.MethodGet, "/v1/accounts/balances?asOf=2026-03-10T10:00:00Z", "")
		if early.Code != http.StatusOK {
			t.Fatalf("early balances status = %d, body %s", early.Code, early.Body.String())
		}
		var earlyPayload struct {
			Accounts []struct {
				Archived        bool     `json:"archived"`
				ObservedBalance *float64 `json:"observedBalance"`
			} `json:"accounts"`
		}
		if err := json.Unmarshal(early.Body.Bytes(), &earlyPayload); err != nil {
			t.Fatalf("decode early balances: %v", err)
		}
		for _, account := range earlyPayload.Accounts {
			if account.ObservedBalance != nil && *account.ObservedBalance == 0 && !account.Archived {
				t.Fatalf("zero observed balance at the cut must archive: %+v", account)
			}
		}
		// Reset the debt account's observations for the next input order.
		if err := database.DeleteCheckpointAt(ids["debt"], morning); err != nil {
			t.Fatalf("delete morning checkpoint: %v", err)
		}
		if err := database.DeleteCheckpointAt(ids["debt"], evening); err != nil {
			t.Fatalf("delete evening checkpoint: %v", err)
		}
	}
}
