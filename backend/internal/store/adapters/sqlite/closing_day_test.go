package sqlite

import (
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func TestClosingDayNullRoundTrip(t *testing.T) {
	db, err := SetupDatabase(t.TempDir() + "/closing.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	scoped, err := db.EnsureUser("https://issuer.test", "u", "u")
	if err != nil {
		t.Fatal(err)
	}
	// unknown on a card round-trips as NULL
	day := 15
	acct := types.Account{ID: "card", Name: "Card", Kind: types.AccountKindCreditCard, Enabled: true}
	if _, err := scoped.CreateAccount(acct); err != nil {
		t.Fatal(err)
	}
	m, _ := scoped.LoadModel()
	var card *types.Account
	for i := range m.Accounts {
		if m.Accounts[i].ID == "card" {
			card = &m.Accounts[i]
		}
	}
	if card == nil || card.StatementClosingDay != nil {
		t.Fatalf("new card day=%v, want null", card.StatementClosingDay)
	}
	// set then clear
	card.StatementClosingDay = &day
	if _, err := scoped.UpdateAccount(*card); err != nil {
		t.Fatal(err)
	}
	m, _ = scoped.LoadModel()
	if m.Accounts[0].StatementClosingDay == nil || *m.Accounts[0].StatementClosingDay != 15 {
		t.Fatalf("set day=%v", m.Accounts[0].StatementClosingDay)
	}
	m.Accounts[0].StatementClosingDay = nil
	if _, err := scoped.UpdateAccount(m.Accounts[0]); err != nil {
		t.Fatal(err)
	}
	m, _ = scoped.LoadModel()
	if m.Accounts[0].StatementClosingDay != nil {
		t.Fatalf("cleared day=%v, want null", *m.Accounts[0].StatementClosingDay)
	}
	// raw column is NULL
	var null int
	if err := db.SQL().QueryRow(`SELECT COUNT(*) FROM accounts WHERE id='card' AND statement_closing_day IS NULL`).Scan(&null); err != nil {
		t.Fatal(err)
	}
	if null != 1 {
		t.Fatal("column not NULL")
	}
	// column nullable with no default
	var notNull, hasDefault int
	if err := db.SQL().QueryRow(`SELECT COUNT(*) FROM pragma_table_info('accounts') WHERE name='statement_closing_day' AND "notnull"!=0`).Scan(&notNull); err != nil {
		t.Fatal(err)
	}
	if err := db.SQL().QueryRow(`SELECT COUNT(*) FROM pragma_table_info('accounts') WHERE name='statement_closing_day' AND "dflt_value" IS NOT NULL`).Scan(&hasDefault); err != nil {
		t.Fatal(err)
	}
	if notNull != 0 || hasDefault != 0 {
		t.Fatalf("notNull=%d hasDefault=%d", notNull, hasDefault)
	}
}

func TestBankSyncProvisionedAccountStoresNull(t *testing.T) {
	db, err := SetupDatabase(t.TempDir() + "sync.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	scoped, err := db.EnsureUser("https://issuer.test", "u", "u")
	if err != nil {
		t.Fatal(err)
	}
	// provision a synced account through the bank-sync path
	st, ok := scoped.(*sqliteStore)
	if !ok {
		t.Fatal("scoped store is not *sqliteStore")
	}
	if err := withRowTx(st.db, func(tx *userTx) error {
		_, _, e := EnsureLinkedAccount(tx, "bridge-1", "Bank", "Bank", "USD", types.AccountKindCash)
		return e
	}); err != nil {
		t.Fatalf("EnsureLinkedAccount: %v", err)
	}
	var null int
	if err := db.SQL().QueryRow(`SELECT COUNT(*) FROM accounts WHERE statement_closing_day IS NULL`).Scan(&null); err != nil {
		t.Fatal(err)
	}
	if null != 1 {
		t.Fatal("provisioned account did not store NULL closing day")
	}
	m, _ := scoped.LoadModel()
	if len(m.Accounts) != 1 || m.Accounts[0].StatementClosingDay != nil {
		t.Fatalf("provisioned account=%+v", m.Accounts)
	}
	if m.Accounts[0].Kind != types.AccountKindCash {
		t.Fatalf("kind=%s", m.Accounts[0].Kind)
	}
}
