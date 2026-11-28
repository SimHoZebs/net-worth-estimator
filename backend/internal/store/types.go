package store

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

const (
	SourceUser = "user"

	// SourceBankSync is the row source for bank facts. The provider
	// identity lives in sync keys, not in the row source.
	SourceBankSync = "banksync"
)

// ProviderSimpleFIN identifies the SimpleFIN bridge provider in sync keys.
const ProviderSimpleFIN = "simplefin"

const (
	LinkOriginManual = "manual"
	LinkOriginAuto   = "auto"
)

const ReceiptStorageLimit = 100 << 20

// AccountSupersedeResult reports one manual-to-synced account replacement.
// Persisted is false when model validation rejected the candidate; Issues
// carries the reasons and the stored model is unchanged.
type AccountSupersedeResult struct {
	SyncedAccount types.Account
	Issues        []types.ModelValidationIssue
	Persisted     bool
}

// AccountDeletionRejected reports a deletion candidate that failed validation.
// Issues carries the same diagnostics as a row-write envelope and the store has
// rolled back every write.
type AccountDeletionRejected struct {
	Issues []types.ModelValidationIssue
}

func (e AccountDeletionRejected) Error() string {
	return "account deletion rejected by model validation"
}

// AccountLink binds one SimpleFIN bridge account to one model account.
// Links are sync metadata: owner payloads never carry them, model saves
// never rewrite them, and a vanished bridge account leaves its link and
// data in place (stale, never deleted by sync).
type AccountLink struct {
	BridgeAccountID string `json:"bridgeAccountId"`
	ModelAccountID  string `json:"modelAccountId"`
	BridgeName      string `json:"bridgeName"`
	// Institution is the bank organization name reported by the bridge
	// (SimpleFIN org_name, falling back to the connection name). Empty
	// means unknown, never a label such as "Synced account".
	Institution string `json:"institution,omitempty"`
	Currency    string `json:"currency"`
	Origin      string `json:"origin"`
	LastSeenAt  string `json:"lastSeenAt"`
}

// EvaluationUpdate is one generic evaluation row for create/update.
type EvaluationUpdate struct {
	Type       string         `json:"type"`
	InstanceID string         `json:"instanceId,omitempty"`
	Name       string         `json:"name"`
	Enabled    bool           `json:"enabled"`
	Config     map[string]any `json:"config,omitempty"`
}

// SyncError is the last non-fatal or failed SimpleFIN condition stored for
// display. It never contains the Access URL or raw provider payloads.
type SyncError struct {
	Code         string `json:"code"`
	Message      string `json:"message"`
	Scope        string `json:"scope,omitempty"`
	ConnectionID string `json:"connectionId,omitempty"`
	AccountID    string `json:"accountId,omitempty"`
	ObservedAt   string `json:"observedAt,omitempty"`
}

// SyncCredential is the stored per-plan SimpleFIN credential. AccessURL is
// a secret and must never leave the server in API payloads or logs.
type SyncCredential struct {
	AccessURL  string `json:"-"`
	BridgeHost string
	UpdatedAt  string
}

// Configured reports whether a Bridge key is connected.
func (c SyncCredential) Configured() bool { return c.AccessURL != "" }

// GmailCredential is the stored per-user Gmail OAuth state. RefreshToken
// and AccessToken are secrets: they live only in this row and must never
// leave the server in API payloads or logs. Message contents are never
// stored here (INT-02 keeps connection state only); INT-03 scans through
// short-lived access tokens without persisting message bodies.
type GmailCredential struct {
	RefreshToken string `json:"-"`
	AccessToken  string `json:"-"`
	// AccessExpiryUnix is the access token expiry as Unix seconds, 0 when
	// no access token is held.
	AccessExpiryUnix int64 `json:"-"`
	// EmailAddress is the consented Google account, kept for display so
	// the user can verify which account granted access.
	EmailAddress string
	// Scopes records the granted OAuth scopes for consent audit.
	Scopes string
	// ConnectedAt is the RFC3339 connection time, empty when disconnected.
	ConnectedAt string
	// PendingState is the in-flight OAuth CSRF state, empty when no
	// authorization redirect is outstanding. Never exposed.
	PendingState string `json:"-"`
	// PendingAtUnix dates the outstanding authorization redirect.
	PendingAtUnix int64 `json:"-"`
	// LookbackDays bounds the initial scan window. Defaults to
	// DefaultGmailLookbackDays on first read.
	LookbackDays int
	// LastHistoryID is the Gmail history cursor for incremental scans,
	// empty until the first scan completes (INT-03).
	LastHistoryID string
	// LastScanAt is the last successful scan completion time (RFC3339
	// UTC), empty until the first scan completes (INT-03).
	LastScanAt string
}

// DefaultGmailLookbackDays is the initial Gmail scan lookback both when
// no preference is stored and when the user resets it.
const DefaultGmailLookbackDays = 90

// Connected reports whether a Gmail refresh token is stored.
func (c GmailCredential) Connected() bool { return c.RefreshToken != "" }

type SyncCheckpoint struct {
	AccountID string
	Balance   float64
	// AvailableBalance is the Bridge's available balance when it reported
	// one. Nil means unknown, not zero. It never replaces Balance.
	AvailableBalance *float64
	// Source is the bank-fact category carried from translation (never
	// user). The store validates it at the boundary and never defaults
	// it: owner rows keep collision precedence and repeat writes keep
	// provider identity.
	Source string
	// Provider identifies the bridge that supplied the observation
	// (simplefin today). Same-instant refresh matches on provider, so
	// two bridges never overwrite each other.
	Provider   string
	ObservedAt int64
}

// SyncCheckpointKey identifies one provider-owned checkpoint row by account,
// exact observation instant, and supplying provider.
type SyncCheckpointKey struct {
	AccountID  string
	ObservedAt int64
	Provider   string
}

// SyncApplySummary counts applied sync rows.
type SyncApplySummary struct {
	CheckpointsInserted int `json:"checkpointsInserted"`
	CheckpointsUpdated  int `json:"checkpointsUpdated"`
	CheckpointsSkipped  int `json:"checkpointsSkipped"`
	PendingDeleted      int `json:"pendingDeleted"`
	PendingInserted     int `json:"pendingInserted"`
	PendingUpdated      int `json:"pendingUpdated"`
	SettledConverted    int `json:"settledConverted"`
	SettledInserted     int `json:"settledInserted"`
}

// SyncProvision is one bridge account needing link resolution: an
// existing link is touched, otherwise the account is auto-provisioned
// with the neutral cash label. The owner configures the real type in
// the UI; provisioning never infers it from bridge data. Manual
// bindings are made through SaveAccountLink, never here.
type SyncProvision struct {
	BridgeID string
	Name     string
	// Institution is the bank organization name for the bridge
	// connection, empty when the bridge reported none.
	Institution string
	Currency    string
}

// GeneratedTransaction is one engine-output transaction for a slice. Generated
// rows carry the public event as JSON and never participate in model reads,
// sync reconciliation, or analysis: every model query filters them out by
// null slice.
type GeneratedTransaction struct {
	SliceID         string
	Name            string
	SourceAccountID *string
	DestinationIDs  []string
	PostedTime      int64
	TransactionTime int64
	EventJSON       string
	AppliedAmount   float64
	Outcome         string
}

// ProjectionRowPayload is one persisted timeline row for a slice date.
type ProjectionRowPayload struct {
	SliceID string
	Date    string
	Payload string
}

// SyncTransaction separates the exact provider identity from the local transaction ID.
// The store allocates the UUID. Provider keys are never sanitized or exposed as IDs.
type SyncTransaction struct {
	types.Transaction
	ProviderAccountID string
	TransactionID     string
	Facts             *types.TransactionFacts
}

// BankKey is one exact upstream identity for a bank row. A row can hold
// several across its life (a pending authorization key, then a posted key).
type BankKey struct {
	Provider      string
	AccountID     string
	TransactionID string
}

// BankRow is one stored bank-reported transaction with every upstream identity
// pointing at it. Adapters read these to reconcile a snapshot without
// reimplementing storage.
type BankRow struct {
	Transaction types.Transaction
	Keys        []BankKey
}

// BankDirective is one reconciled bank write. Adapters translate provider
// behavior into these; the store applies them without interpreting how the
// provider represents lifecycle. Exactly one action is set.
type BankDirective struct {
	Upsert  *BankUpsert
	Convert *BankConvert
	Void    string
	Observe *BankObservation
}

// BankUpsert carries full row values for insert-or-update by key. Facts
// carries the source evidence observed in the same snapshot, so the first
// sync stores evidence and category hints without waiting for a later pass.
type BankUpsert struct {
	Transaction types.Transaction
	Keys        []BankKey
	Facts       *types.TransactionFacts
}

// BankConvert carries settled values for an existing row the adapter
// matched, plus replacement keys.
type BankConvert struct {
	ID          string
	Transaction types.Transaction
	AddKeys     []BankKey
	Facts       *types.TransactionFacts
}

// Email receipt verdicts (INT-03). Receipt and refund verdicts carry
// extracted evidence for INT-04 matching; shipping-only and ordinary
// verdicts record only the Gmail message identity for scan dedupe and
// never extraction fields. Failed verdicts isolate a per-message
// fetch/parse failure with diagnostics instead of failing the scan.
const (
	EmailReceiptVerdictReceipt  = "receipt"
	EmailReceiptVerdictRefund   = "refund"
	EmailReceiptVerdictShipping = "shipping-only"
	EmailReceiptVerdictOrdinary = "ordinary"
	EmailReceiptVerdictFailed   = "failed"
)

// Email receipt review statuses. Ready means high-confidence extraction
// with nothing to review; needs-review means low-confidence extraction
// awaiting the user; confirmed means the user confirmed or corrected it.
const (
	EmailReceiptStatusReady       = "ready"
	EmailReceiptStatusNeedsReview = "needs-review"
	EmailReceiptStatusConfirmed   = "confirmed"
)

// EmailReceiptCorrection is the user's confirmed or corrected extraction.
// The original extracted values stay in the row; the correction overlays
// them, so review never rewrites immutable source evidence.
type EmailReceiptCorrection struct {
	Merchant    string `json:"merchant,omitempty"`
	ReceiptDate string `json:"receiptDate,omitempty"`
	AmountCents *int64 `json:"amountCents,omitempty"`
	Currency    string `json:"currency,omitempty"`
	Reference   string `json:"reference,omitempty"`
}

// EmailReceipt is one Gmail message triaged by receipt discovery. Message
// bodies and snippets are never persisted: only the message identity,
// display headers for receipt-like mail, extracted evidence, provenance,
// and review state are stored. Ordinary and shipping-only mail keep the
// identity and verdict only, so repeat scans dedupe without retaining
// mail content.
type EmailReceipt struct {
	ID             string                  `json:"id"`
	GmailMessageID string                  `json:"gmailMessageId"`
	ThreadID       string                  `json:"threadId,omitempty"`
	FromAddress    string                  `json:"fromAddress,omitempty"`
	Subject        string                  `json:"subject,omitempty"`
	MessageDate    string                  `json:"messageDate,omitempty"`
	Verdict        string                  `json:"verdict"`
	Merchant       string                  `json:"merchant,omitempty"`
	ReceiptDate    string                  `json:"receiptDate,omitempty"`
	AmountText     string                  `json:"amountText,omitempty"`
	AmountCents    *int64                  `json:"amountCents,omitempty"`
	Currency       string                  `json:"currency,omitempty"`
	Reference      string                  `json:"reference,omitempty"`
	Confidence     *float64                `json:"confidence,omitempty"`
	Diagnostics    []string                `json:"diagnostics,omitempty"`
	Provenance     types.ReceiptProvenance `json:"provenance"`
	Status         string                  `json:"status"`
	Correction     *EmailReceiptCorrection `json:"correction,omitempty"`
	ScannedAt      string                  `json:"scannedAt"`
}

// EmailReceiptFilter selects extracted receipts for review and matching.
// Verdict and Status are exact matches when non-empty; Cursor pages past
// a receipt ID; Limit caps rows (defaults and maxima apply at the store).
type EmailReceiptFilter struct {
	Verdict []string
	Status  []string
	Cursor  string
	Limit   int
}

// ReceiptProvenanceForEmail identifies extracted email receipt
// provenance. It versions the complete INT-03 detector/extractor
// composition so a future change invalidates cached review standing,
// and INT-04 matching consumes the same identity for receipt claims.
func ReceiptProvenanceForEmail() types.ReceiptProvenance {
	return types.ReceiptProvenance{Producer: "gmail-receipt-email", Version: "v1"}
}

// ModelETag returns a content identity for the canonical model.
func ModelETag(model *types.FinancialModel) (string, error) {
	if model == nil {
		return `""`, nil
	}
	payload, err := json.Marshal(model)
	if err != nil {
		return "", fmt.Errorf("encode model ETag: %w", err)
	}
	digest := sha256.Sum256(payload)
	return fmt.Sprintf(`"sha256-%x"`, digest), nil
}

// TransactionReceiptFingerprint derives recovery state without I/O.
func TransactionReceiptFingerprint(p types.Transaction) string {
	data, _ := json.Marshal(struct {
		Name         string
		Source       *string
		Destinations []string
		Amount       types.TransactionAmountResolution
		Time         int64
	}{p.Name, p.SourceAccountID, p.Destinations, p.Amount, p.TransactionTime})
	hash := sha256.Sum256(data)
	return fmt.Sprintf("%x", hash[:])
}

// ValidateAmountPresetName checks the stable key shape before persistence.
func ValidateAmountPresetName(name string) error {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return fmt.Errorf("preset name must be a non-empty string")
	}
	if len(trimmed) > 100 {
		return fmt.Errorf("preset name must be at most 100 characters")
	}
	return nil
}
