package store

import "github.com/simhozebs/net-worth-estimator/backend/internal/types"

// StatementAllocationStore annotates posted cash transfers with the one
// statement payment allocation that backs them.
type StatementAllocationStore interface {
	ListStatementAllocations(statementID string) ([]types.StatementAllocation, error)
	StatementAllocationForTransaction(transactionID string) (*types.StatementAllocation, error)
	SaveStatementAllocation(allocation types.StatementAllocation) (types.StatementAllocation, error)
	ReactivateStatementAllocation(id, statementID string, amount float64, evidence, actor string) (types.StatementAllocation, error)
	SetStatementAllocationState(id, state, actor string) (types.StatementAllocation, error)
}

// SafeSpendingStore owns the user's safe-spending settings.
type SafeSpendingStore interface {
	GetSafeSpendingSettings() (*types.SafeSpendingSettings, error)
	SetSafeSpendingSettings(types.SafeSpendingSettings) error
}

// FinanceStore owns canonical model rows and their user-scoped settings. It is
// the persistence boundary for model reads and row-level finance writes.
type FinanceStore interface {
	ModelStore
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
	StatementAllocationStore
	ListAmountPresets() ([]types.AmountPreset, error)
	CreateAmountPreset(preset types.AmountPreset) (types.AmountPreset, error)
	UpdateAmountPreset(preset types.AmountPreset) (types.AmountPreset, error)
	DeleteAmountPreset(id string) error
	MoveAmountPreset(id, beforeID string) error
	ListPinnedEvaluations() ([]string, error)
	SafeSpendingStore
	SetPinnedEvaluations(ids []string) ([]string, error)
}
