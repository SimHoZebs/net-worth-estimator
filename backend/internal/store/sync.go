package store

// AccountLinkStore binds provider accounts to canonical model accounts.
type AccountLinkStore interface {
	ListAccountLinks() ([]AccountLink, error)
	SaveAccountLink(link AccountLink) (AccountLink, error)
	DeleteAccountLink(bridgeAccountID string) error
}

// BankReader reads provider-owned transaction rows for reconciliation.
type BankReader interface {
	LoadBankTransactions() ([]BankRow, error)
}

// SyncCredentialStore owns the per-user SimpleFIN Bridge credential.
type SyncCredentialStore interface {
	GetSyncCredential() (SyncCredential, error)
	SetSyncCredential(accessURL, bridgeHost string) (SyncCredential, error)
	ClearSyncCredential() error
}

// SyncStatusStore reads display-safe SimpleFIN connection and run state.
type SyncStatusStore interface {
	GetSyncCredential() (SyncCredential, error)
	GetLastSyncTime() (string, error)
	GetSyncError() (*SyncError, error)
}

// SyncStore owns provider account provisioning and bank-row application for one
// user scope. Model reads let the sync orchestrator compare before and after.
type SyncStore interface {
	ModelReader
	AccountLinkStore
	BankReader
	SyncCredentialStore
	SyncStatusStore
	SetLastSyncTime(completedAt string) error
	// SetSyncError records the last sync condition worth showing. A
	// success with no notices clears it.
	SetSyncError(item SyncError) error
	ClearSyncError() error
	ProvisionSyncAccounts(items []SyncProvision) (map[string]string, int, []string, error)
	ApplySync(checkpoints []SyncCheckpoint, directives []BankDirective) (SyncApplySummary, error)
	// DeleteSyncCheckpoints removes provider-owned checkpoints by account,
	// instant, and provider. Owner-authored rows and rows from another
	// provider are never removed. It returns the number of rows deleted.
	DeleteSyncCheckpoints(keys []SyncCheckpointKey) (int, error)
}
