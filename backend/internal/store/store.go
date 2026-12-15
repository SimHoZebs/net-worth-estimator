package store

import (
	"context"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Store is the persistence boundary behind the canonical model, projection
// artifacts, and SimpleFIN sync state. Handlers prefer the narrower ports
// above or consumer-local ports in their owning packages; the server
// composition root, sync manager, storetest, and integration fixtures use
// Store whole. New capabilities extend one port, never Store itself.
// SQLite implements every port in adapters/sqlite.
//
// Contract notes:
//   - Every operation belongs to one immutable user scope. There is no default
//     scope and no database-wide financial operation.
//   - Writes are single-threaded by the caller discipline (one server, one
//     instance); SQLite must still serialize concurrent writes safely.
//   - Readers always see the latest committed state.
//   - A fresh store reports ModelExists() == false. InitializeModel
//     activates an empty model without replacing existing data.
//   - Missing rows report ErrNotFound (or IsNotFound); driver and file errors
//     are never leaked.
type Store interface {
	ModelStore
	SyncStore
	ProjectionStore
	GmailStore
	ReceiptStore
	AnalysisStore
	CategoryStore
}

// FixtureStore is the test and fixture harness boundary. ImportModel and Clear
// replace user state, while Close releases an isolated database owned by the
// handle. Production consumers use Store or a narrower consumer-local port.
type FixtureStore interface {
	Store
	ImportModel(doc *types.FinancialModel) (*types.FinancialModel, error)
	Clear() error
	Close() error
}

// ReceiptStore is the user-scoped persistence boundary for evidence only.
type ReceiptStore interface {
	CreateReceipt(ctx context.Context, transactionID, filename string, image types.ReceiptImage) (types.Receipt, error)
	ListReceipts(transactionID string) ([]types.Receipt, error)
	ListTransactionReceiptIDs() (map[string][]string, error)
	GetReceipt(id string) (types.Receipt, error)
	GetReceiptImage(ctx context.Context, id string) (types.ReceiptImage, error)
	ReplaceReceiptImage(ctx context.Context, id string, expectedRevision int64, filename string, image types.ReceiptImage) (types.Receipt, error)
	SaveReceipt(receipt types.Receipt, expectedRevision int64) (types.Receipt, error)
	DeleteReceipt(ctx context.Context, id string) error
}
