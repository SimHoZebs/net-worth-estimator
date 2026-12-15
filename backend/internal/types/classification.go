package types

// Account classification outcomes. Active is the initial outcome written at
// provisioning; reverted, corrected, and superseded close the row when the
// owner undoes it, changes the kind through the account editor, or a manual
// account supersedes the synced replacement.
const (
	AccountClassificationActive     = "active"
	AccountClassificationReverted   = "reverted"
	AccountClassificationCorrected  = "corrected"
	AccountClassificationSuperseded = "superseded"
)

// AccountClassificationActorSystem names the automatic classifier as the
// decision actor at provisioning time.
const AccountClassificationActorSystem = "system"

// AccountClassification is one append-only provisioning decision: sync
// classified one newly provisioned bridge account into ToKind, recording
// the signal codes that fired. FromKind is nil at provisioning because the
// account did not exist before. Outcome fields are nil while the row is
// active. DismissedAt records only that the owner dismissed the Inbox
// notice; it is never a label about the decision.
type AccountClassification struct {
	ID              string       `json:"id"`
	AccountID       string       `json:"accountId"`
	BridgeAccountID string       `json:"bridgeAccountId"`
	DecidedAt       int64        `json:"decidedAt"`
	Actor           string       `json:"actor"`
	RuleVersion     string       `json:"ruleVersion"`
	FromKind        *AccountKind `json:"fromKind" enum:"cash,investment,debt,credit_card,property"`
	ToKind          AccountKind  `json:"toKind" enum:"cash,investment,debt,credit_card,property"`
	Signals         []string     `json:"signals"`
	Outcome         string       `json:"outcome" enum:"active,reverted,corrected,superseded"`
	OutcomeKind     *AccountKind `json:"outcomeKind" enum:"cash,investment,debt,credit_card,property"`
	OutcomeAt       *int64       `json:"outcomeAt"`
	OutcomeActor    string       `json:"outcomeActor,omitempty"`
	DismissedAt     *int64       `json:"dismissedAt"`
	SyncBatchID     string       `json:"syncBatchId"`
}

// AccountClassificationNotice is one active credit-card classification the
// owner has not dismissed, with the account's current name, kind, enabled
// flag, and color joined at read time and plain-language reasons mapped
// from the signal codes. Enabled and color ride along so the Inbox kind
// picker can switch the account through the ordinary synced-account
// update (which needs the current enabled and color) and render the
// account icon without a second read.
type AccountClassificationNotice struct {
	ClassificationID string      `json:"classificationId"`
	AccountID        string      `json:"accountId"`
	AccountName      string      `json:"accountName"`
	AccountKind      AccountKind `json:"accountKind" enum:"cash,investment,debt,credit_card,property"`
	Enabled          bool        `json:"enabled"`
	Color            *string     `json:"color"`
	ToKind           AccountKind `json:"toKind" enum:"cash,investment,debt,credit_card,property"`
	Signals          []string    `json:"signals"`
	Reasons          []string    `json:"reasons"`
	DecidedAt        int64       `json:"decidedAt"`
	SyncBatchID      string      `json:"syncBatchId"`
}

// AccountClassificationNoticeBatch groups the notices one sync provisioning
// call decided, newest batch first.
type AccountClassificationNoticeBatch struct {
	SyncBatchID string                        `json:"syncBatchId"`
	DecidedAt   int64                         `json:"decidedAt"`
	Notices     []AccountClassificationNotice `json:"notices"`
}
