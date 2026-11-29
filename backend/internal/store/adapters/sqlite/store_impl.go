package sqlite

import (
	"fmt"

	"github.com/simhozebs/net-worth-estimator/backend/internal/store"

	_ "modernc.org/sqlite"
)

var (
	_ store.ModelReader       = (*sqliteStore)(nil)
	_ store.FinanceStore      = (*sqliteStore)(nil)
	_ store.ProjectionStore   = (*sqliteStore)(nil)
	_ store.SyncStore         = (*sqliteStore)(nil)
	_ store.ReceiptStore      = (*sqliteStore)(nil)
	_ store.AnalysisStore     = (*sqliteStore)(nil)
	_ store.GmailStore        = (*sqliteStore)(nil)
	_ store.EmailReceiptStore = (*sqliteStore)(nil)
	_ store.CategoryStore     = (*sqliteStore)(nil)
	_ store.IdentityStore     = (*Database)(nil)
)

// sqliteStore is the embedded-SQLite implementation. Pure-Go driver
// (modernc), single file, WAL mode, one open connection.
type sqliteStore struct {
	db          *userDB
	application *Database
}

// SQLiteStore names the concrete user-scoped handle for composition and test
// fixtures. Production feature packages depend on the narrower store ports.
type SQLiteStore = sqliteStore

// Close keeps the scoped-handle lifecycle explicit. Shared user handles never
// close their application database.
func (s *sqliteStore) Close() error { return nil }

// Clear removes all canonical model rows (used by tests/import).
func (s *sqliteStore) Clear() error {
	if err := s.ensureIncrementalSchema(); err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("clear begin: %w", err)
	}
	defer tx.Rollback()
	if err := clearModel(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("clear commit: %w", err)
	}
	return nil
}
