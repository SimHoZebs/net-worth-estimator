package simplefin

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store/adapters/sqlite"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

var errBridgeDown = errors.New("bridge down")

func openRunnerStore(t *testing.T) *sqlite.SQLiteStore {
	t.Helper()
	return openRunnerStoreAt(t, filepath.Join(t.TempDir(), "runner.db"))
}

func openRunnerStoreAt(t *testing.T, path string) *sqlite.SQLiteStore {
	t.Helper()
	database, err := sqlite.SetupDatabase(path)
	if err != nil {
		t.Fatalf("open runner database: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	const issuer, subject = "https://runner.test", "runner-test-user"
	scoped, err := database.EnsureUser(subject, issuer, subject)
	if err != nil {
		t.Fatalf("ensure runner user: %v", err)
	}
	return scoped
}

// seedRunnerAccounts creates the model accounts a sync targets plus the
// links the removed env map used to provide.
func seedRunnerAccounts(t *testing.T, database *sqlite.SQLiteStore) {
	t.Helper()
	for _, account := range []types.Account{
		{ID: "checking", Name: "Checking"},
		{ID: "prime_card", Name: "Prime"},
	} {
		if _, err := database.CreateAccount(account); err != nil {
			t.Fatalf("seed account %s: %v", account.ID, err)
		}
	}
	for _, link := range []store.AccountLink{
		{BridgeAccountID: testAccountKey("bridge-checking"), ModelAccountID: "checking", Origin: store.LinkOriginManual},
		{BridgeAccountID: testAccountKey("bridge-prime"), ModelAccountID: "prime_card", Origin: store.LinkOriginManual},
	} {
		if _, err := database.SaveAccountLink(link); err != nil {
			t.Fatalf("seed link %s: %v", link.BridgeAccountID, err)
		}
	}
}

func TestSyncProvisionsUnmappedBridgeAccounts(t *testing.T) {
	database := openRunnerStore(t)
	seedRunnerAccounts(t, database)
	runner := NewRunner(database, Config{}, nil)
	runner.fetch = func(context.Context, time.Time, time.Time) (*AccountSet, error) {
		return &AccountSet{Accounts: []Account{
			{ID: "bridge-checking", ConnID: testConnID, Name: "Checking", Currency: "USD", Balance: "100.00"},
			{ID: "bridge-new", ConnID: testConnID, Name: "New Savings", Currency: "USD", Balance: "10.00"},
		}}, nil
	}
	err := runner.Sync(context.Background())
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	model, err := database.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	if len(model.Checkpoints) != 2 {
		t.Fatalf("checkpoints = %d, want 2", len(model.Checkpoints))
	}
	links, err := database.ListAccountLinks()
	if err != nil || len(links) != 3 {
		t.Fatalf("links = %+v, err %v", links, err)
	}
	for _, link := range links {
		if link.BridgeAccountID == testAccountKey("bridge-new") && link.Origin != "auto" {
			t.Fatalf("provisioned link = %+v, want auto origin", link)
		}
	}
}

func TestSyncSkipsStaleLinksWithoutWriting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runner.db")
	database := openRunnerStoreAt(t, path)
	seedRunnerAccounts(t, database)
	if _, err := database.CreateAccount(types.Account{ID: "ghost", Name: "Ghost"}); err != nil {
		t.Fatalf("create ghost: %v", err)
	}
	if _, err := database.SaveAccountLink(store.AccountLink{BridgeAccountID: testAccountKey("bridge-old"), ModelAccountID: "ghost", BridgeName: "Old"}); err != nil {
		t.Fatalf("save link: %v", err)
	}
	raw, err := sql.Open("sqlite", "file:"+path+"?mode=rw&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	for _, statement := range []string{
		`DELETE FROM account_displays WHERE account_id = 'ghost' AND user_id = (SELECT id FROM users LIMIT 1)`,
		`DELETE FROM accounts WHERE id = 'ghost' AND user_id = (SELECT id FROM users LIMIT 1)`,
		`DELETE FROM entity_ids WHERE id = 'ghost' AND user_id = (SELECT id FROM users LIMIT 1)`,
	} {
		if _, err := raw.Exec(statement); err != nil {
			t.Fatalf("seed stale link: %v", err)
		}
	}
	runner := NewRunner(database, Config{}, nil)
	transacted := int64(1773129600)
	runner.fetch = func(context.Context, time.Time, time.Time) (*AccountSet, error) {
		return &AccountSet{Accounts: []Account{
			{ID: "bridge-old", ConnID: testConnID, Name: "Old", Currency: "USD", Balance: "10.00", BalanceDate: 1773133200,
				Transactions: []Transaction{{
					ID: "stale-tx", Posted: 1773140400, Amount: "-25.00",
					Description: "Stale Charge", TransactedAt: &transacted,
				}}},
		}}, nil
	}
	err = runner.Sync(context.Background())
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	model, err := database.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	if len(model.Transactions) != 0 || len(model.Checkpoints) != 0 {
		t.Fatalf("stale sync wrote rows: transactions=%d checkpoints=%d", len(model.Transactions), len(model.Checkpoints))
	}
	if len(model.Accounts) != 2 {
		t.Fatalf("stale sync recreated the deleted account: %+v", model.Accounts)
	}
}

func TestTriggerGuardsInterval(t *testing.T) {
	database := openRunnerStore(t)
	calls := 0
	runner := NewRunner(database, Config{}, nil)
	runner.fetch = func(ctx context.Context, start, end time.Time) (*AccountSet, error) {
		calls++
		return &AccountSet{}, nil
	}

	if err := runner.Trigger(context.Background()); err != nil {
		t.Fatalf("first trigger: %v", err)
	}
	if err := runner.Trigger(context.Background()); err == nil {
		t.Fatal("expected second trigger to be refused")
	} else if _, ok := err.(*TooSoonError); !ok {
		t.Fatalf("second trigger error = %T, want TooSoonError", err)
	}
	if calls != 1 {
		t.Fatalf("fetch calls = %d, want 1", calls)
	}
}

func TestTriggerRetriesAfterFailure(t *testing.T) {
	database := openRunnerStore(t)
	calls := 0
	runner := NewRunner(database, Config{}, nil)
	runner.fetch = func(ctx context.Context, start, end time.Time) (*AccountSet, error) {
		calls++
		if calls == 1 {
			return nil, errBridgeDown
		}
		return &AccountSet{}, nil
	}

	if err := runner.Trigger(context.Background()); err == nil {
		t.Fatal("expected first trigger to fail")
	}
	if err := runner.Trigger(context.Background()); err != nil {
		t.Fatalf("retry after failure: %v", err)
	}
	if calls != 2 {
		t.Fatalf("fetch calls = %d, want 2", calls)
	}
}

func TestTriggerRefusesConcurrentRun(t *testing.T) {
	database := openRunnerStore(t)
	release := make(chan struct{})
	entered := make(chan struct{})
	runner := NewRunner(database, Config{}, nil)
	runner.fetch = func(ctx context.Context, start, end time.Time) (*AccountSet, error) {
		close(entered)
		select {
		case <-release:
			return &AccountSet{}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}

	firstDone := make(chan error, 1)
	go func() {
		err := runner.Trigger(context.Background())
		firstDone <- err
	}()
	<-entered
	if err := runner.Trigger(context.Background()); err == nil {
		t.Fatal("expected concurrent trigger to be refused")
	} else if _, ok := err.(*InProgressError); !ok {
		t.Fatalf("concurrent trigger error = %T, want InProgressError", err)
	}
	close(release)
	if err := <-firstDone; err != nil {
		t.Fatalf("first trigger: %v", err)
	}
}

func TestSyncRecordsLastSyncTime(t *testing.T) {
	database := openRunnerStore(t)
	runner := NewRunner(database, Config{}, nil)
	runner.fetch = func(context.Context, time.Time, time.Time) (*AccountSet, error) {
		return &AccountSet{}, nil
	}
	if err := runner.Sync(context.Background()); err != nil {
		t.Fatalf("sync: %v", err)
	}
	stamped, err := database.GetLastSyncTime()
	if err != nil || stamped == "" {
		t.Fatalf("last sync = %q, err %v, want recorded time", stamped, err)
	}
	if _, err := time.Parse(time.RFC3339, stamped); err != nil {
		t.Fatalf("last sync %q is not RFC3339: %v", stamped, err)
	}
}

func TestFailedSyncsDoNotRecordSyncTime(t *testing.T) {
	failedStore := openRunnerStore(t)
	failedRunner := NewRunner(failedStore, Config{}, nil)
	failedRunner.fetch = func(context.Context, time.Time, time.Time) (*AccountSet, error) {
		return nil, errBridgeDown
	}
	if err := failedRunner.Sync(context.Background()); err == nil {
		t.Fatal("expected failed sync to fail")
	}
	if got, err := failedStore.GetLastSyncTime(); err != nil || got != "" {
		t.Fatalf("failed last sync = %q, err %v, want empty", got, err)
	}
}

func TestParsePositiveDuration(t *testing.T) {
	if got, err := ParsePositiveDuration("", MinTriggerInterval); err != nil || got != MinTriggerInterval {
		t.Fatalf("empty = %v, %v, want fallback", got, err)
	}
	if got, err := ParsePositiveDuration("90m", MinTriggerInterval); err != nil || got != 90*time.Minute {
		t.Fatalf("90m = %v, %v, want 90m", got, err)
	}
	for _, value := range []string{"banana", "0", "-1h", "0s"} {
		if _, err := ParsePositiveDuration(value, MinTriggerInterval); err == nil {
			t.Fatalf("ParsePositiveDuration(%q) succeeded, want error", value)
		}
	}
}

func TestTriggerHonorsConfiguredInterval(t *testing.T) {
	database := openRunnerStore(t)
	calls := 0
	runner := NewRunner(database, Config{
		MinTriggerInterval: time.Hour,
	}, nil)
	runner.fetch = func(context.Context, time.Time, time.Time) (*AccountSet, error) {
		calls++
		return &AccountSet{}, nil
	}
	if err := runner.Trigger(context.Background()); err != nil {
		t.Fatalf("first trigger: %v", err)
	}
	start := time.Now()
	runner.now = func() time.Time { return start }
	// Re-stamp lastTrigger against the controlled clock so the interval math
	// is deterministic.
	runner.mu.Lock()
	runner.lastTrigger = start
	runner.mu.Unlock()
	if err := runner.Trigger(context.Background()); err == nil {
		t.Fatal("expected configured interval to refuse second trigger")
	} else {
		var tooSoon *TooSoonError
		if !errors.As(err, &tooSoon) {
			t.Fatalf("second trigger error = %T, want TooSoonError", err)
		}
		if tooSoon.RetryAfter <= 59*time.Minute || tooSoon.RetryAfter > time.Hour {
			t.Fatalf("retry after = %v, want ~1h", tooSoon.RetryAfter)
		}
	}
	if calls != 1 {
		t.Fatalf("fetch calls = %d, want 1", calls)
	}
}

func TestTriggerBacksOffAfterBridgeRateLimit(t *testing.T) {
	database := openRunnerStore(t)
	calls := 0
	runner := NewRunner(database, Config{
		MinTriggerInterval: time.Millisecond,
		RateLimitCooldown:  200 * time.Millisecond,
	}, nil)
	runner.fetch = func(context.Context, time.Time, time.Time) (*AccountSet, error) {
		calls++
		if calls == 1 {
			return nil, &RateLimitedError{Message: "too many requests"}
		}
		return &AccountSet{}, nil
	}
	if err := runner.Trigger(context.Background()); err == nil {
		t.Fatal("expected rate-limited trigger to fail")
	} else {
		var tooSoon *TooSoonError
		if !errors.As(err, &tooSoon) {
			t.Fatalf("rate-limited error = %T, want TooSoonError", err)
		}
	}
	if err := runner.Trigger(context.Background()); err == nil {
		t.Fatal("expected blackout to refuse second trigger without a fetch")
	} else if _, ok := err.(*TooSoonError); !ok {
		// errors.As unwraps huma-style wrappers; direct type assert keeps
		// this unit test independent of the API mapping.
		var tooSoon *TooSoonError
		if !errors.As(err, &tooSoon) {
			t.Fatalf("blackout error = %T, want TooSoonError", err)
		}
	}
	if calls != 1 {
		t.Fatalf("fetch calls = %d, want 1 during blackout", calls)
	}
	time.Sleep(250 * time.Millisecond)
	if err := runner.Trigger(context.Background()); err != nil {
		t.Fatalf("trigger after cooldown: %v", err)
	}
	if calls != 2 {
		t.Fatalf("fetch calls = %d, want 2 after cooldown", calls)
	}
}

func TestSyncSharesSingleflightWithTrigger(t *testing.T) {
	database := openRunnerStore(t)
	release := make(chan struct{})
	entered := make(chan struct{})
	runner := NewRunner(database, Config{}, nil)
	runner.fetch = func(ctx context.Context, start, end time.Time) (*AccountSet, error) {
		close(entered)
		select {
		case <-release:
			return &AccountSet{}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	firstDone := make(chan error, 1)
	go func() {
		err := runner.Trigger(context.Background())
		firstDone <- err
	}()
	<-entered
	if err := runner.Sync(context.Background()); err == nil {
		t.Fatal("expected scheduler Sync during manual Trigger to be refused")
	} else if _, ok := err.(*InProgressError); !ok {
		t.Fatalf("concurrent Sync error = %T, want InProgressError", err)
	}
	close(release)
	if err := <-firstDone; err != nil {
		t.Fatalf("first trigger: %v", err)
	}
}

func TestSyncHonorsRateLimitBlackout(t *testing.T) {
	database := openRunnerStore(t)
	calls := 0
	runner := NewRunner(database, Config{
		MinTriggerInterval: time.Millisecond,
		RateLimitCooldown:  time.Hour,
	}, nil)
	runner.fetch = func(context.Context, time.Time, time.Time) (*AccountSet, error) {
		calls++
		return nil, &RateLimitedError{Message: "too many requests"}
	}
	if err := runner.Trigger(context.Background()); err == nil {
		t.Fatal("expected rate-limited trigger to fail")
	}
	if err := runner.Sync(context.Background()); err == nil {
		t.Fatal("expected scheduler Sync during blackout to be refused")
	} else {
		var tooSoon *TooSoonError
		if !errors.As(err, &tooSoon) {
			t.Fatalf("blackout Sync error = %T, want TooSoonError", err)
		}
	}
	if calls != 1 {
		t.Fatalf("fetch calls = %d, want 1", calls)
	}
}
