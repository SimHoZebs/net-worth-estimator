package store

import (
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// ModelStore owns the canonical reviewed model: accounts, transactions,
// schedules, checkpoints, evaluations, payment terms, statement annotations,
// amount presets, pinned evaluations, safe spending settings, and the
// financial profile. It never
// touches sync credentials, Gmail state, bank directives, or projection
// artifacts.
type ModelStore interface {
	LoadModel() (*types.FinancialModel, error)
	// LoadModelWithRevision reads the canonical model and its stored
	// revision from one read transaction, so the two always agree.
	LoadModelWithRevision() (*types.FinancialModel, string, error)
	// ModelRevision returns the stored revision counter for the current
	// model as an opaque quoted string, or `""` when no model is present.
	// Triggers on the model tables maintain the counter; writes outside
	// the model never move it.
	ModelRevision() (string, error)
	// Narrow per-table reads. Each returns its rows and the revision from
	// one read transaction. An absent model reads as empty rows with
	// revision `""`, exactly like LoadModel returning nil.
	ListTransactions(accountID string) ([]types.Transaction, string, error)
	ListSchedules(accountID string) ([]types.Schedule, string, error)
	GetSchedule(id string) (types.Schedule, string, error)
	ListCheckpoints(accountID, since, until string) ([]types.Checkpoint, string, error)
	ListPlannedPurchases() ([]types.PlannedPurchase, string, error)
	ListPaymentTerms() ([]types.PaymentTerms, string, error)
	ListEvaluations() (types.EvaluationTables, string, error)
	ListTransactionCatalog() ([]TransactionCatalogItem, string, error)
	ModelExists() (bool, error)
	InitializeModel() error
	// ImportReviewedModel executes the reviewed-document diff against
	// current (or a fresh create when current is nil) inside one store
	// transaction with a single projection dirty bump. The caller has
	// already merged stored lifecycle fields into next and validated the
	// candidate; a failure anywhere rolls the whole import back and
	// leaves the stored model and projection revision unchanged.
	ImportReviewedModel(current, next *types.FinancialModel) error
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
	// GetAccountClassification returns one classification log row by id.
	GetAccountClassification(classificationID string) (types.AccountClassification, error)
	// ListAccountClassificationNotices returns the owner's active,
	// non-dismissed credit-card classification notices grouped by the sync
	// batch that decided them, newest batch first.
	ListAccountClassificationNotices() ([]types.AccountClassificationNoticeBatch, error)
	// DismissAccountClassification records dismissed_at on one classification
	// notice. It is idempotent: an already-dismissed notice returns success.
	DismissAccountClassification(classificationID string) (types.AccountClassification, error)
	// DismissAccountClassificationBatch dismisses every notice in one sync
	// batch. It is idempotent and returns the rows it newly dismissed.
	DismissAccountClassificationBatch(syncBatchID string) ([]types.AccountClassification, error)
	// RevertAccountClassification undoes one system classification: the
	// account kind returns to the pre-classification kind (cash at
	// provisioning), provenance becomes owner, and the log outcome closes
	// as reverted. It succeeds only while the outcome is active, the
	// account still sits at the classified kind, and provenance is still
	// system; a retry of an applied revert is idempotent success.
	RevertAccountClassification(classificationID, actor string) (types.AccountClassification, error)
	CreateTransaction(transaction types.Transaction) (types.Transaction, error)
	UpdateTransaction(transaction types.Transaction) (types.Transaction, error)
	// SetTransactionClaims replaces occurrence claims for the named transactions in
	// one transaction. It touches only transaction_claims plus the pending-to-claimed
	// lifecycle and enablement of a pending bank row, which stays pending, so
	// concurrent name or amount edits never lose data.
	SetTransactionClaims(claims []types.TransactionClaimUpdate) ([]types.Transaction, error)
	// MergeHoldIntoTransaction moves a hold's occurrence claim (when the
	// posted charge records none) to the posted charge and deletes the
	// hold in one transaction, keeping the delete's bank-key suppression.
	// When both sides claim different occurrences it fails with
	// ErrHoldMergeConflict and changes nothing.
	MergeHoldIntoTransaction(holdID, postedTransactionID string) error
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
	// ClosingDaySuggestion reports the detected closing day for one model
	// account from its current active, non-dismissed, strong closing-day
	// finding, or false when no single day qualifies.
	ClosingDaySuggestion(accountID string) (int, bool, error)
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
	// GetFinancialProfile returns the stored financial profile, or nil when
	// the user has none. SetFinancialProfile fully replaces it. The profile
	// describes the person, so model import, replacement, and clear leave
	// it untouched.
	GetFinancialProfile() (*types.FinancialProfile, error)
	SetFinancialProfile(types.FinancialProfile) error
	SetPinnedEvaluations(ids []string) ([]string, error)
}

// SyncStore owns SimpleFIN sync state: bridge links, credentials, sync times,
// bank directives, and stored bank rows. It never touches the canonical
// authored model except through the reconciled apply paths.
type SyncStore interface {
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
	ApplySync(checkpoints []SyncCheckpoint, directives []BankDirective) (SyncApplySummary, error)
	// DeleteSyncCheckpoints removes provider-owned checkpoints by account,
	// instant, and provider. Owner-authored rows and rows from another
	// provider are never removed. It returns the number of rows deleted.
	DeleteSyncCheckpoints(keys []SyncCheckpointKey) (int, error)
	// DeleteSyncCheckpointsUnmarked is DeleteSyncCheckpoints without the
	// projection dirty mark. The sync prune path uses it for rows inserted
	// by the same apply, which already made that sync's single dirty
	// decision; marking again would bump the revision twice.
	DeleteSyncCheckpointsUnmarked(keys []SyncCheckpointKey) (int, error)
	LoadBankTransactions() ([]BankRow, error)
}

// ProjectionStore owns projection artifacts: the coarse dirty flag and
// revision plus deterministic results, stochastic statistics, and evaluation
// outputs. It never touches the canonical model or sync state.
type ProjectionStore interface {
	// Unified projection state: one coarse dirty flag and revision per user.
	GetProjectionState() (types.ProjectionState, error)
	SaveProjectionState(state types.ProjectionState) (types.ProjectionState, error)
	// InitializeProjectionState version-stamps the state and freezes the
	// canonical window once. Conditional updates make concurrent first
	// requests idempotent.
	InitializeProjectionState(projectionStart, horizonEnd, scopeID, engineVersion string) (types.ProjectionState, error)
	MarkProjectionDirty() (types.ProjectionState, error)
	// SaveDeterministicProjection publishes the assembled projected rows,
	// events, evaluation outputs, fingerprint, and revision in one guarded
	// transaction. It reports false when a newer write moved the revision.
	SaveDeterministicProjection(write DeterministicProjectionWrite) (bool, error)
	// ReadDeterministicProjection loads the published projected rows and
	// events for one revision from one snapshot.
	ReadDeterministicProjection(stateID string, revision int64) (*ProjectionPayload, []ProjectionEvent, bool, error)
	// SaveStochasticProjection replaces one published range in one
	// revision-guarded transaction. The stored trial count, seed, and
	// evaluation fingerprint record the last published build: a request with
	// different parameters rebuilds and replaces them. It reports false when
	// a concurrent write moved the revision or dirtied the state, leaving the
	// previously published range untouched.
	SaveStochasticProjection(write StochasticProjectionWrite) (bool, error)
	// ReadStochasticProjection reads state and evaluation outputs from one
	// snapshot. It serves only a clean, published revision with the
	// requested evaluation fingerprint.
	ReadStochasticProjection(stateID, kind string, revision int64, evaluationsJSON string) (*StochasticProjectionRead, bool, error)
	// Evaluation outputs are one user-scoped table keyed by state, kind, and
	// instance. Both JSON payload columns are the domain's final wire bytes;
	// reads return them unchanged. Kind separates deterministic and stochastic
	// builds.
	ListEvaluationOutputs(stateID, kind string) ([]types.EvaluationOutput, error)
}

// GmailStore owns Gmail OAuth state and stored email receipt triage rows.
// It never touches the canonical model or projection artifacts.
type GmailStore interface {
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
}
