package store

import (
	"context"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Store is the persistence seam behind the canonical model, projection
// artifacts, and SimpleFIN sync state. The server, API handlers,
// and sync runner depend only on this interface. Backends (SQLite files,
// S3 blobs, a human with paper and mic, Turso, Postgres,
// …) implement these methods plus a constructor, then run the conformance
// suite in storetest to prove it.
//
// Contract notes for implementers:
//   - Every operation belongs to one immutable user scope. There is no default
//     scope and no database-wide financial operation.
//   - Writes are single-threaded by the caller discipline (one server, one
//     instance); the backend must still serialize concurrent writes safely.
//   - Readers always see the latest committed state (no stale replicas).
//   - A fresh backend reports ModelExists() == false. InitializeModel
//     activates an empty model without replacing existing data.
//   - Clear resets this user's model, sync state (including the Bridge key
//     and card selection), Gmail OAuth state (tokens, account, cursor),
//     settings, and artifacts. It preserves amount presets, other users,
//     and identity state. Use
//     ClearSyncCredential to disconnect the key while keeping cards.
//   - Missing rows report ErrNotFound (or IsNotFound). Backends must not
//     leak sql.ErrNoRows, missing files, or other mechanism errors.
type Store interface {
	ReceiptStore
	AnalysisStore
	CategoryStore
	LoadModel() (*types.FinancialModel, error)
	ModelExists() (bool, error)
	InitializeModel() error
	ImportModel(doc *types.FinancialModel) (*types.FinancialModel, error)
	CreateAccount(account types.Account) (types.Account, error)
	SaveLoan(bundle types.LoanBundle, create bool) (types.Account, error)
	DeleteLoan(id string) error
	UpdateAccount(account types.Account) (types.Account, error)
	// DeleteAccount removes one manual account and its dependent financial
	// history in one transaction. Deleting any grouped-loan component removes
	// the whole visible loan. Linked accounts and bank-owned facts return
	// ErrAccountSynced; a candidate rejected by validation returns
	// AccountDeletionRejected and changes nothing.
	DeleteAccount(id string) error
	MoveAccount(id, beforeID string) error
	// CreateAccountWithBalance stores an account and, when balance is set,
	// its opening balance observation in one transaction. UpdateAccountWithBalance
	// does the same for an account edit plus a moved observation.
	CreateAccountWithBalance(account types.Account, balance *float64, observedAt int64) (types.Account, error)
	UpdateAccountWithBalance(account types.Account, balance *float64, observedAt int64) (types.Account, error)
	// SupersedeAccount retires one manual account in favor of the synced
	// account linked to bridgeAccountID. The synced account inherits the
	// manual account's profile and account-scoped configuration, while its
	// bank rows and bridge link stay authoritative. The manual account, its
	// transactions, and its checkpoints are deleted in the same transaction. A
	// candidate that fails model validation is not persisted and reports
	// Issues. The exact bridge link is rechecked inside the transaction.
	SupersedeAccount(manualAccountID, syncedAccountID, bridgeAccountID string) (AccountSupersedeResult, error)
	CreateTransaction(transaction types.Transaction) (types.Transaction, error)
	UpdateTransaction(transaction types.Transaction) (types.Transaction, error)
	// SetTransactionClaims replaces occurrence claims for the named transactions in
	// one transaction. It touches only transaction_claims plus the pending-to-claimed
	// lifecycle, provisional posted instant, and enablement of a pending bank row so
	// concurrent name or amount edits never lose data.
	SetTransactionClaims(claims []types.TransactionClaimUpdate) ([]types.Transaction, error)
	DeleteTransaction(id string) error
	MoveTransaction(id, beforeID string) error
	CreatePlannedPurchase(purchase types.PlannedPurchase) (types.PlannedPurchase, error)
	UpdatePlannedPurchase(purchase types.PlannedPurchase) (types.PlannedPurchase, error)
	DeletePlannedPurchase(id string) error
	MovePlannedPurchase(id, beforeID string) error
	// CreateScheduleClaimingTransaction creates a schedule and records an
	// existing transaction as its first occurrence, atomically.
	CreateScheduleClaimingTransaction(schedule types.Schedule, transactionID, occurrenceDate string) (types.Schedule, error)
	// DeleteScheduleCreatingTransaction records the one-time transaction that
	// happened and removes the schedule, atomically.
	DeleteScheduleCreatingTransaction(scheduleID string, transaction types.Transaction) (types.Transaction, error)
	CreateSchedule(rule types.Schedule) (types.Schedule, error)
	UpdateSchedule(rule types.Schedule) (types.Schedule, error)
	DeleteSchedule(id string) error
	MoveSchedule(id, beforeID string) error
	SaveCheckpoint(checkpoint types.Checkpoint) (types.Checkpoint, error)
	DeleteCheckpointAt(accountID string, observedAt int64) error
	CreateEvaluation(item EvaluationUpdate) (EvaluationUpdate, error)
	UpdateEvaluation(item EvaluationUpdate) (EvaluationUpdate, error)
	DeleteEvaluation(instanceID string) error
	MoveEvaluation(evalType, instanceID, beforeID string) error
	SavePaymentTerms(terms types.PaymentTerms) (types.PaymentTerms, error)
	DeletePaymentTerms(accountID string) error
	// Statement allocations annotate posted cash transfers. One payment backs
	// at most one allocation, so both transfer legs are never counted twice.
	ListStatementAllocations(statementID string) ([]types.StatementAllocation, error)
	StatementAllocationForTransaction(transactionID string) (*types.StatementAllocation, error)
	SaveStatementAllocation(allocation types.StatementAllocation) (types.StatementAllocation, error)
	// ReactivateStatementAllocation restores a dismissed allocation when the
	// owner applies the payment again, preserving the row and its audit trail.
	ReactivateStatementAllocation(id, statementID string, amount float64, evidence, actor string) (types.StatementAllocation, error)
	SetStatementAllocationState(id, state, actor string) (types.StatementAllocation, error)
	ListAmountPresets() ([]types.AmountPreset, error)
	CreateAmountPreset(preset types.AmountPreset) (types.AmountPreset, error)
	UpdateAmountPreset(preset types.AmountPreset) (types.AmountPreset, error)
	DeleteAmountPreset(id string) error
	MoveAmountPreset(id, beforeID string) error
	ListPinnedEvaluations() ([]string, error)
	GetSafeSpendingSettings() (*types.SafeSpendingSettings, error)
	SetSafeSpendingSettings(types.SafeSpendingSettings) error
	SetPinnedEvaluations(ids []string) ([]string, error)
	ListAccountLinks() ([]AccountLink, error)
	SaveAccountLink(link AccountLink) (AccountLink, error)
	DeleteAccountLink(bridgeAccountID string) error
	ProvisionSyncAccounts(items []SyncProvision) (map[string]string, int, []string, error)
	GetSyncCredential() (SyncCredential, error)
	SetSyncCredential(accessURL, bridgeHost string) (SyncCredential, error)
	ClearSyncCredential() error
	GetLastSyncTime() (string, error)
	SetLastSyncTime(completedAt string) error
	// SetSyncError records the last sync condition worth showing. A
	// success with no notices clears it.
	SetSyncError(item SyncError) error
	GetSyncError() (*SyncError, error)
	ClearSyncError() error
	// GetGmailCredential reports the stored Gmail OAuth state, or a
	// disconnected credential with DefaultGmailLookbackDays when no
	// connection has been stored. Secrets stay in the row.
	GetGmailCredential() (GmailCredential, error)
	// ConnectGmail stores a Gmail OAuth grant: refresh and access
	// tokens, the consented account, and the granted scopes. It stamps
	// the connection time and clears any pending authorization state.
	ConnectGmail(grant GmailCredential) (GmailCredential, error)
	// UpdateGmailToken replaces the stored access token after a
	// server-side refresh. A non-empty refresh token rotates the stored
	// grant; an empty one keeps the existing refresh token.
	UpdateGmailToken(accessToken string, accessExpiryUnix int64, refreshToken string) (GmailCredential, error)
	// SetGmailLookback stores the configurable initial scan lookback in
	// days. Callers validate the range; the store persists it.
	SetGmailLookback(days int) (GmailCredential, error)
	// SetGmailScanCursor records the incremental scan cursor after a
	// completed scan (INT-03). History ID and completion time persist
	// together so a scan never resumes from a half-written cursor.
	SetGmailScanCursor(historyID, scannedAt string) (GmailCredential, error)
	// SetGmailPendingState records the in-flight OAuth CSRF state.
	SetGmailPendingState(state string, pendingAtUnix int64) error
	// ClearGmailCredential disconnects Gmail: tokens, account display,
	// and scan cursor are forgotten. The lookback preference is kept so
	// a reconnect resumes with the user's window.
	ClearGmailCredential() error
	// SaveEmailReceipt records one triaged Gmail message. The Gmail
	// message ID dedupes repeat scans: a repeat save keeps the first
	// extraction and any user correction, never a duplicate row. An
	// empty ID receives a server-generated value.
	SaveEmailReceipt(receipt EmailReceipt) (EmailReceipt, error)
	// IsGmailMessageScanned reports whether a Gmail message already has
	// a stored triage row, so repeat scans skip it without refetching.
	IsGmailMessageScanned(messageID string) (bool, error)
	// ListEmailReceipts returns stored email receipts in ID order,
	// optionally filtered by verdict and status with cursor pagination.
	ListEmailReceipts(filter EmailReceiptFilter) ([]EmailReceipt, error)
	// GetEmailReceipt reads one stored email receipt by ID.
	GetEmailReceipt(id string) (EmailReceipt, error)
	// ReviewEmailReceipt confirms or corrects one extraction. The
	// correction overlays the original values and marks the row
	// confirmed; a nil correction confirms the extraction as-is. The
	// original extraction and provenance are preserved.
	ReviewEmailReceipt(id string, correction *EmailReceiptCorrection) (EmailReceipt, error)
	ApplySync(checkpoints []SyncCheckpoint, directives []BankDirective) (SyncApplySummary, error)
	// DeleteSyncCheckpoints removes provider-owned checkpoints by account,
	// instant, and provider. Owner-authored rows and rows from another
	// provider are never removed. It returns the number of rows deleted.
	DeleteSyncCheckpoints(keys []SyncCheckpointKey) (int, error)
	LoadBankTransactions() ([]BankRow, error)
	// Unified projection state: single dirty date plus slice manifest.
	GetProjectionState() (types.ProjectionState, error)
	SaveProjectionState(state types.ProjectionState) (types.ProjectionState, error)
	// InitializeProjectionState version-stamps the state and freezes the
	// canonical window once. Conditional updates make concurrent first
	// requests idempotent.
	InitializeProjectionState(projectionStart, horizonEnd, scopeID, engineVersion string) (types.ProjectionState, error)
	MarkProjectionDirty(dirtyFrom int64) (types.ProjectionState, error)
	PublishProjection(revision int64) (types.ProjectionState, error)
	ListProjectionSlices() ([]types.ProjectionSlice, error)
	SaveProjectionSlice(slice types.ProjectionSlice) (types.ProjectionSlice, error)
	DeleteProjectionSlicesFrom(fromAt int64) error
	ListMonteCarloStatistics(sliceID string) ([]types.MonteCarloStatistic, error)
	SaveMonteCarloStatistics(stats []types.MonteCarloStatistic) error
	DeleteMonteCarloStatistics(sliceIDs []string) error
	// SaveStochasticProjection replaces statistics, evaluation outputs, and the
	// completion fingerprint in one revision-guarded transaction. It reports
	// false when the model revision, dirty marker, or frozen range settings no
	// longer match, leaving the previously published range untouched.
	SaveStochasticProjection(write StochasticProjectionWrite) (bool, error)
	// ReadStochasticProjection reads state, slices, statistics, evaluation
	// outputs, and projected dates from one snapshot. It serves only a clean,
	// published revision with the requested evaluation fingerprint.
	ReadStochasticProjection(stateID, kind string, revision int64, evaluationsJSON string) (*StochasticProjectionRead, bool, error)
	// SaveGeneratedTransactions replaces every touched slice's stored
	// engine-output transactions atomically. Generated rows never enter
	// model reads: every model query filters them by null slice.
	SaveGeneratedTransactions(rows []GeneratedTransaction) error
	// SaveDeterministicEvaluations records the deterministic evaluation
	// fingerprint for one revision without touching revision or dirty
	// bookkeeping. Reports false when a newer write already moved the
	// revision, so the caller can skip publishing a stale build.
	SaveDeterministicEvaluations(stateID string, revision int64, evalJSON string) (bool, error)
	ListGeneratedTransactions(sliceIDs []string) ([]GeneratedTransaction, error)
	DeleteGeneratedTransactions(sliceIDs []string) error
	SaveProjectionRows(rows []ProjectionRowPayload) error
	ListProjectionRows(sliceIDs []string) ([]ProjectionRowPayload, error)
	DeleteProjectionRows(sliceIDs []string) error
	// Evaluation outputs are one user-scoped table keyed by state, kind, and
	// instance. Both JSON payload columns are the domain's final wire bytes;
	// reads return them unchanged. Kind separates deterministic and stochastic
	// builds.
	SaveEvaluationOutputs(stateID, kind string, outputs []types.EvaluationOutput, builtRevision int64) error
	ListEvaluationOutputs(stateID, kind string) ([]types.EvaluationOutput, error)
	ListProviderConnections() ([]types.ProviderConnection, error)
	SaveProviderConnection(conn types.ProviderConnection) (types.ProviderConnection, error)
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

// Database owns the application lifecycle: user routing, blob cleanup, and
// health. Financial operations use a Store returned for an
// explicit user. Backends implement this plus Open/Setup constructors; the
// rest of the backend depends only on this interface, never on files, SQL,
// or driver handles.
type Database interface {
	Close() error
	PingContext(ctx context.Context) error
	HasUser(userID string) (bool, error)
	User(userID string) (Store, error)
	EnsureUser(userID, issuer, subject string) (Store, error)
	CollectBlobGarbage(ctx context.Context, limit int) error
}
