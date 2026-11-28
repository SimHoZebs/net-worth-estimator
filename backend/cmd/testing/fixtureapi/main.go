// Command fixtureapi serves the production API over a recorded fixture pack and
// can restore that baseline on demand. It exists so browser tests exercise the
// real Go engine and the real HTTP surface instead of a client-side stand-in.
//
// This isolated harness intentionally has no identity provider. Its addition is
// POST /__fixture/reset, which clears persisted state, re-imports the fixture,
// and optionally switches the read-only guard. That route belongs to this
// harness and is absent from the production server.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/analysis"
	"github.com/simhozebs/net-worth-estimator/backend/internal/api"
	"github.com/simhozebs/net-worth-estimator/backend/internal/authorization"
	"github.com/simhozebs/net-worth-estimator/backend/internal/blobstore/adapters/memory"
	"github.com/simhozebs/net-worth-estimator/backend/internal/businesslogos"
	"github.com/simhozebs/net-worth-estimator/backend/internal/categorization"
	"github.com/simhozebs/net-worth-estimator/backend/internal/identity"
	"github.com/simhozebs/net-worth-estimator/backend/internal/integrationfixtures"
	"github.com/simhozebs/net-worth-estimator/backend/internal/obs"
	receiptmock "github.com/simhozebs/net-worth-estimator/backend/internal/receipts/adapters/mock"
	"github.com/simhozebs/net-worth-estimator/backend/internal/simplefin"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store/adapters/sqlite"
)

const resetPath = "/__fixture/reset"

// Only this test executable supplies a synthetic, scoped identity without OIDC.
// The fixture user is an ordinary provisioned user: users/<64hex> owned by a
// stable non-empty subject. No kind and no sample special-case travel here.
const (
	fixtureIssuer  = "http://fixture.invalid"
	fixtureSubject = "browser-test"
)

var (
	fixtureActor      = authorization.ActorKey(fixtureIssuer, fixtureSubject)
	fixtureResourceID = "users/" + fixtureActor[len("user:"):]
)

func fixtureHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set(identity.ResourceHeader, fixtureResourceID)
		if r.Method == http.MethodGet && r.URL.Path == "/v1/auth/session" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"enabled": true, "authenticated": true, "allowed": true,
				"user": map[string]string{"subject": fixtureSubject, "name": "Browser test"},
				"resource": map[string]any{"id": fixtureResourceID,
					"permissions": []string{authorization.Read, authorization.Project, authorization.Write}},
			})
			return
		}
		if expected := r.Header.Get(identity.ResourceHeader); expected != "" && expected != fixtureResourceID {
			identity.WriteResourceChanged(w)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// bankAccountSeed places one bridge account's rows onto one model account,
// so browser and demo seeding can spread bank rows across more than one
// bridge account (for example the two legs of a transfer pair).
type bankAccountSeed struct {
	BridgeAccountID string                  `json:"bridgeAccountId"`
	BridgeName      string                  `json:"bridgeName"`
	ModelAccountID  string                  `json:"modelAccountId"`
	Transactions    []simplefin.Transaction `json:"transactions"`
}

// syncLinkSeed is the single-link shape accepted by the fixture reset body.
type syncLinkSeed struct {
	BridgeAccountID string `json:"bridgeAccountId"`
	ModelAccountID  string `json:"modelAccountId"`
	BridgeName      string `json:"bridgeName"`
	Institution     string `json:"institution"`
	Currency        string `json:"currency"`
}

// fixtureInputError marks a reset body the harness rejects before touching
// state. The handler answers it 400 so specs fail fast instead of reseeding.
type fixtureInputError struct{ msg string }

func (e *fixtureInputError) Error() string { return e.msg }

// activeBankAccountSeeds drops entries with no transactions. An empty
// transaction list seeds nothing: no bridge account, no mapping, no link.
func activeBankAccountSeeds(entries []bankAccountSeed) []bankAccountSeed {
	active := make([]bankAccountSeed, 0, len(entries))
	for _, entry := range entries {
		if len(entry.Transactions) == 0 {
			continue
		}
		active = append(active, entry)
	}
	return active
}

// validateBankAccountSeeds rejects a multi-bridge seed before restore clears
// anything. known names every model account the pack plus bulk baseline
// provides; legacy names the single bridge the legacy bankTransactions field
// already claims, empty when that field is absent.
func validateBankAccountSeeds(entries []bankAccountSeed, known map[string]bool, legacy string) error {
	seen := map[string]bool{}
	if legacy != "" {
		seen[legacy] = true
	}
	for _, entry := range entries {
		if entry.BridgeAccountID == "" {
			return &fixtureInputError{msg: "bankAccountTransactions requires bridgeAccountId"}
		}
		if seen[entry.BridgeAccountID] {
			return &fixtureInputError{msg: fmt.Sprintf("bankAccountTransactions duplicates bridge account %q", entry.BridgeAccountID)}
		}
		seen[entry.BridgeAccountID] = true
		if !known[entry.ModelAccountID] {
			return &fixtureInputError{msg: fmt.Sprintf("bankAccountTransactions maps to unknown model account %q", entry.ModelAccountID)}
		}
	}
	return nil
}

// fixtureBankSnapshot folds the legacy single-bridge rows and the
// multi-bridge entries into one bridge snapshot: one account per bridge, one
// bridge-to-model map, and the owned-account set covering every mapped model
// account. With no multi-bridge entries the legacy shape is unchanged.
func fixtureBankSnapshot(bankTransactions []simplefin.Transaction, entries []bankAccountSeed) ([]simplefin.Account, map[string]string, map[string]bool) {
	const connID = "fixture-conn"
	var accounts []simplefin.Account
	resolved := map[string]string{}
	covered := map[string]bool{}
	if len(bankTransactions) > 0 {
		accounts = append(accounts, simplefin.Account{ID: "fixture-bank", ConnID: connID, Currency: "USD", Balance: "0", Transactions: bankTransactions})
		resolved[simplefin.AccountKey(connID, "fixture-bank")] = "checking"
		covered["checking"] = true
	}
	for _, entry := range activeBankAccountSeeds(entries) {
		accounts = append(accounts, simplefin.Account{ID: entry.BridgeAccountID, ConnID: connID, Currency: "USD", Balance: "0", Transactions: entry.Transactions})
		resolved[simplefin.AccountKey(connID, entry.BridgeAccountID)] = entry.ModelAccountID
		covered[entry.ModelAccountID] = true
	}
	return accounts, resolved, covered
}

// fixtureKnownAccounts names every model account the restore baseline
// provides without touching the database: the pack model seed plus the bulk
// model when one is requested.
func fixtureKnownAccounts(pack integrationfixtures.Pack, bulkRaw string) (map[string]bool, error) {
	known := map[string]bool{}
	if model, ok := pack.Model(); ok && model != nil {
		for _, account := range model.Accounts {
			known[account.ID] = true
		}
	}
	if strings.TrimSpace(bulkRaw) != "" {
		spec, err := integrationfixtures.ParseBulkSpec(bulkRaw)
		if err != nil {
			return nil, fmt.Errorf("bulk seed: %w", err)
		}
		for _, account := range integrationfixtures.BuildBulkModel(spec).Accounts {
			known[account.ID] = true
		}
	}
	return known, nil
}

// loadFixturePack seeds the harness baseline from one integration fixture
// pack (backend/testdata/integration/v1), so the browser suite can run its
// journeys against any edge-case dataset on its own isolated ports and
// throwaway database. Empty selects the baseline pack.
func loadFixturePack() (integrationfixtures.Pack, error) {
	pack := envOr("INTEGRATION_PACK", "")
	if pack == "" {
		pack = integrationfixtures.PackBaseline
	}
	return integrationfixtures.Load(pack)
}

func main() {
	host := envOr("HOST", "127.0.0.1")
	port := 8787
	if parsed, err := strconv.Atoi(envOr("PORT", "8787")); err == nil && parsed > 0 {
		port = parsed
	}
	dbPath := envOr("NET_WORTH_ESTIMATOR_DB", filepath.Join(os.TempDir(), "waypoint-fixture.db"))
	allowedOrigins, err := api.ParseAllowedOrigins(os.Getenv("NET_WORTH_ESTIMATOR_ALLOWED_ORIGINS"))
	if err != nil {
		log.Fatalf("configure allowed origins: %v", err)
	}

	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		log.Fatalf("create fixture directory: %v", err)
	}
	application, err := sqlite.SetupDatabase(dbPath)
	if err != nil {
		log.Fatalf("open application database: %v", err)
	}
	defer application.Close()
	stopBlobCleanup := application.StartBlobCleanup(context.Background(), func(err error) { log.Printf("blob cleanup: %v", err) })
	defer stopBlobCleanup()
	database, err := application.EnsureUser(fixtureActor, fixtureIssuer, fixtureSubject)
	if err != nil {
		log.Fatalf("ensure fixture user: %v", err)
	}

	readOnly := parseBool(os.Getenv("NET_WORTH_ESTIMATOR_READ_ONLY"))
	receiptSource, err := receiptmock.New()
	if err != nil {
		log.Fatalf("configure fixture receipt source: %v", err)
	}
	// The fixture uses a deterministic in-memory catalog store seeded once at
	// boot from embedded SVGs. It writes no working directory and never shares
	// a root with private receipt storage.
	assetService, err := businesslogos.New(memory.New())
	if err != nil {
		log.Fatalf("configure fixture catalog: %v", err)
	}
	seedCtx, cancelSeed := context.WithTimeout(context.Background(), 30*time.Second)
	if err := assetService.Seed(seedCtx); err != nil {
		cancelSeed()
		log.Fatalf("seed fixture catalog: %v", err)
	}
	cancelSeed()
	// A reset must not interleave with an in-flight request holding the store.
	// Normal requests share the read side; reset takes the write side so it
	// never clears rows under a projection build.
	var mu sync.RWMutex
	live := &switcher{}

	restore := func(nextReadOnly bool, bankTransactions []simplefin.Transaction, bankAccounts []bankAccountSeed, bulkOverride *string) error {
		mu.Lock()
		defer mu.Unlock()
		active := activeBankAccountSeeds(bankAccounts)
		legacy := ""
		if len(bankTransactions) > 0 {
			legacy = "fixture-bank"
		}
		if len(active) > 0 {
			// The multi-bridge mapping is validated before anything is
			// cleared, so a rejected body leaves current state untouched.
			bulkRaw := os.Getenv("INTEGRATION_BULK")
			if bulkOverride != nil {
				bulkRaw = *bulkOverride
			}
			early, err := loadFixturePack()
			if err != nil {
				return fmt.Errorf("load fixture: %w", err)
			}
			known, err := fixtureKnownAccounts(early, bulkRaw)
			if err != nil {
				return err
			}
			if err := validateBankAccountSeeds(active, known, legacy); err != nil {
				return err
			}
		}
		if err := database.Clear(); err != nil {
			return fmt.Errorf("clear store: %w", err)
		}
		pack, err := loadFixturePack()
		if err != nil {
			return fmt.Errorf("load fixture: %w", err)
		}
		if err := integrationfixtures.Apply(database, pack); err != nil {
			return fmt.Errorf("import fixture: %w", err)
		}
		// Bulk seed is additive on top of the pack baseline. The
		// reset body may override the INTEGRATION_BULK environment so one
		// spec can request bulk without restarting the harness.
		bulkRaw := os.Getenv("INTEGRATION_BULK")
		if bulkOverride != nil {
			bulkRaw = *bulkOverride
		}
		if strings.TrimSpace(bulkRaw) != "" {
			spec, err := integrationfixtures.ParseBulkSpec(bulkRaw)
			if err != nil {
				return fmt.Errorf("bulk seed: %w", err)
			}
			if _, err := integrationfixtures.InjectBulk(database, spec); err != nil {
				return fmt.Errorf("bulk seed: %w", err)
			}
		}
		bankSnapshot, resolved, covered := fixtureBankSnapshot(bankTransactions, active)
		if len(bankSnapshot) > 0 {
			set := &simplefin.AccountSet{Accounts: bankSnapshot}
			translation, err := simplefin.Translate(set, resolved, time.Now())
			if err != nil {
				return err
			}
			if _, err := database.ApplySync(nil, simplefin.Reconcile(translation.Pending, translation.Settled, nil, covered)); err != nil {
				return err
			}
		}
		readOnly = nextReadOnly
		apiHandler := api.New(database, api.Config{
			ReceiptSource:  receiptSource,
			AllowedOrigins: allowedOrigins,
			ReadOnly:       readOnly,
			ResourceID:     fixtureResourceID,
			AssetService:   assetService,
		})
		live.set(apiHandler)
		return nil
	}

	if err := restore(readOnly, nil, nil, nil); err != nil {
		log.Fatalf("seed fixture: %v", err)
	}
	analysisRunner, err := analysis.NewRunner(application, analysis.Definitions()...)
	if err != nil {
		log.Fatalf("configure analyses: %v", err)
	}
	stopAnalyses := analysisRunner.Start(context.Background(), time.Second, func(error) { log.Print("background analysis temporarily unavailable") })
	defer stopAnalyses()
	categoryWorker, err := categorization.NewWorker(application, categorization.NewClassifierFromEnv(os.Getenv))
	if err != nil {
		log.Fatalf("configure categorization: %v", err)
	}
	stopCategories := categoryWorker.Start(context.Background(), time.Second, func(error) { log.Print("background categorization temporarily unavailable") })
	defer stopCategories()

	mux := http.NewServeMux()
	mux.Handle(cashObservationsPath, cashObservationsHandler(database, &mu))
	mux.Handle(resetPath, http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost {
			writer.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			ReadOnly                *bool                   `json:"readOnly"`
			BankTransactions        []simplefin.Transaction `json:"bankTransactions"`
			BankAccountTransactions []bankAccountSeed       `json:"bankAccountTransactions"`
			Bulk                    *string                 `json:"bulk"`
			SyncLink                *syncLinkSeed           `json:"syncLink"`
		}
		if request.Body != nil {
			// An empty body is valid and keeps the current guard setting.
			_ = json.NewDecoder(request.Body).Decode(&body)
		}
		next := readOnly
		if body.ReadOnly != nil {
			next = *body.ReadOnly
		}
		if err := restore(next, body.BankTransactions, body.BankAccountTransactions, body.Bulk); err != nil {
			var inputErr *fixtureInputError
			if errors.As(err, &inputErr) {
				http.Error(writer, inputErr.Error(), http.StatusBadRequest)
				return
			}
			http.Error(writer, err.Error(), http.StatusInternalServerError)
			return
		}
		if body.SyncLink != nil {
			if _, err := database.SaveAccountLink(store.AccountLink{
				BridgeAccountID: body.SyncLink.BridgeAccountID,
				ModelAccountID:  body.SyncLink.ModelAccountID,
				BridgeName:      body.SyncLink.BridgeName,
				Institution:     body.SyncLink.Institution,
				Currency:        body.SyncLink.Currency,
				Origin:          store.LinkOriginAuto,
			}); err != nil {
				http.Error(writer, err.Error(), http.StatusInternalServerError)
				return
			}
		}
		// Per-bridge links mirror the single SyncLink above. They apply
		// after it, so when both name one bridge the entry wins.
		for _, entry := range activeBankAccountSeeds(body.BankAccountTransactions) {
			if _, err := database.SaveAccountLink(store.AccountLink{
				BridgeAccountID: entry.BridgeAccountID,
				ModelAccountID:  entry.ModelAccountID,
				BridgeName:      entry.BridgeName,
				Currency:        "USD",
				Origin:          store.LinkOriginAuto,
			}); err != nil {
				http.Error(writer, err.Error(), http.StatusInternalServerError)
				return
			}
		}
		writer.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(writer).Encode(map[string]any{
			"reset": true,
		})
	}))
	mux.Handle("/", fixtureHandler(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		mu.RLock()
		defer mu.RUnlock()
		live.ServeHTTP(writer, request)
	})))

	server := &http.Server{
		Addr:              fmt.Sprintf("%s:%d", host, port),
		Handler:           obs.Recovery(mux),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      0, // SSE stochastic streams write for the run duration
		IdleTimeout:       120 * time.Second,
	}

	closed := make(chan struct{})
	go func() {
		stop := make(chan os.Signal, 1)
		signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
		<-stop
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := server.Shutdown(ctx); err != nil {
			log.Printf("graceful shutdown: %v", err)
		}
		close(closed)
	}()

	source := envOr("INTEGRATION_PACK", integrationfixtures.PackBaseline)
	fmt.Printf("fixtureapi listening on %s from pack %s\n", server.Addr, source)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("server: %v", err)
	}
	<-closed
}

type switcher struct {
	mu      sync.RWMutex
	current http.Handler
}

func (s *switcher) set(handler http.Handler) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.current = handler
}

func (s *switcher) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	s.mu.RLock()
	handler := s.current
	s.mu.RUnlock()
	if handler == nil {
		writer.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	handler.ServeHTTP(writer, request)
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func parseBool(value string) bool {
	switch value {
	case "1", "true", "TRUE", "yes", "YES":
		return true
	default:
		return false
	}
}
