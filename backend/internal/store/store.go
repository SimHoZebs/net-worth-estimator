package store

import (
	"context"
	"time"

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

// Database owns the application lifecycle: user routing, group persistence,
// blob cleanup, and health. Financial operations use a Store returned for an
// explicit user. SQLite implements this interface; consumers never receive
// files, SQL, or driver handles.
type Database interface {
	Close() error
	PingContext(ctx context.Context) error
	HasUser(userID string) (bool, error)
	User(userID string) (Store, error)
	EnsureUser(userID, issuer, subject string) (Store, error)
	EnsureGroupUser(issuer, subject string) (string, error)
	CreateGroup(userID, name, displayName string) (Group, error)
	ListGroupsForUser(userID string) ([]Group, error)
	GetGroup(groupID, userID string) (Group, error)
	RenameGroup(groupID, userID, name string) error
	DeleteGroup(groupID, userID string) error
	ListGroupMembers(groupID, userID string) ([]GroupMember, error)
	UpdateMemberRole(groupID, callerID, targetID, role string) error
	RemoveMember(groupID, callerID, targetID string) error
	LeaveGroup(groupID, userID string) error
	CreateInvite(groupID, userID string, maxUses int, ttl time.Duration) (GroupInvite, string, error)
	ListInvites(groupID, userID string) ([]GroupInvite, error)
	RevokeInvite(groupID, inviteID, userID string) error
	AcceptInvite(code, userID, displayName string) (Group, error)
	TouchMemberDisplay(userID, displayName string)
	RemoveGroupMembershipsForUser(userID string) error
	// GrantSharedTransaction records the owner's explicit decision to share one
	// of their transactions with one audience (a user or a group). Only the
	// source owner may grant; callers must pass the authenticated owner's
	// own user ID. A grant for an audience with an active exclusion is
	// rejected until the exclusion is removed. requestID is a
	// client-generated UUID: a retry returns the recorded grant without
	// re-executing, while a key reused for a different action or target
	// fails with ErrSharingConflict. Failed attempts never consume the
	// key. Every committed grant appends one sharing_audit row carrying
	// the request key in its detail payload.
	GrantSharedTransaction(ownerID, transactionID, audienceType, audienceID, requestID string) (SharingGrant, error)
	// RevokeSharedTransaction deletes one explicit grant. Subsequent reads deny
	// access unless another independent valid grant survives. requestID
	// carries the grant idempotency contract: a retry returns the recorded
	// revocation instead of reporting the now-missing grant.
	RevokeSharedTransaction(ownerID, transactionID, audienceType, audienceID, requestID string) error
	// ExcludeSharedTransaction records the owner's explicit exclusion of one
	// audience for one transaction, including a wildcard (audience "all") that
	// covers current and future audiences. An audience with an active grant
	// cannot be excluded until the grant is revoked. Exclusions are
	// idempotent. A user exclusion denies that person even through group
	// grants; other group members stay authorized. requestID carries the
	// grant idempotency contract.
	ExcludeSharedTransaction(ownerID, transactionID, audienceType, audienceID, requestID string) (SharingGrant, error)
	// RemoveSharedExclusion deletes one explicit exclusion. requestID
	// carries the grant idempotency contract: a retry returns the recorded
	// removal.
	RemoveSharedExclusion(ownerID, transactionID, audienceType, audienceID, requestID string) error
	// ListSharingGrants returns the owner's explicit grants and exclusions.
	ListSharingGrants(ownerID string) ([]SharingGrant, error)
	// CheckSharedTransactionAccess evaluates read-time authorization for one
	// owner-scoped transaction and requester: current group and source-owner
	// membership, owner consent (explicit grant or enabled automatic-sharing
	// policy covering the transaction's current accounts and transaction date),
	// exclusions, and revocation state. It queries current rows on every call;
	// there is no positive auth cache or materialized authorization shortcut.
	// The visibility index only discovers list candidates; this function alone
	// decides access from live rows.
	CheckSharedTransactionAccess(ownerID, transactionID, requesterID string) (SharedTransactionAccess, error)
	// ReadSharedTransaction returns the owner's transaction in the existing
	// transaction shape when the requester is currently authorized. Missing
	// and denied transactions both report ErrNotFound so existence is not
	// enumerable. It never exposes accounts, balances, models, secrets,
	// or receipts.
	ReadSharedTransaction(ownerID, transactionID, requesterID string) (types.Transaction, error)
	// ListSharedTransactions returns every transaction currently shared with the
	// requester, each in the existing transaction shape with its owner. Each
	// candidate is authorized once from live rows and read once. Automatic
	// discovery reads the write-maintained visibility index at the current
	// policy version, ordered by owner then transaction; one transaction lists
	// once however many accounts, groups, or reasons match.
	ListSharedTransactions(requesterID string) ([]SharedTransactionRef, error)
	// RebuildSharingIndex re-derives one owner's whole visibility index
	// from live policies and transactions in one transaction for operator
	// recovery. Normal writes maintain the index incrementally; a rebuild
	// only lands live-covered transactions for current memberships, so it
	// never over-shares.
	RebuildSharingIndex(ownerID string) error
	// CopySharedTransaction accepts one authorized shared transaction into the
	// requester's own private model as an independent row: new ID,
	// recipient ownership, no claim, and no remote coupling. The copy is
	// owner-authored (SourceUser, never pending or void) with no bank sync
	// key, so accepting a share never manufactures a duplicate bank
	// transaction. Copies are idempotent per source-plus-recipient triple:
	// repeat accepts return the existing recipient row, with its edits
	// intact, instead of minting duplicates. requestID is a
	// client-generated UUID: retries with the same key return the recorded
	// copy, while a key reused for a different action or target fails with
	// ErrSharingConflict. A source revision landing mid-accept fails with
	// ErrSharingConflict and rolls the copy back instead of recording a
	// torn provenance row; a concurrent accept losing the identity race
	// resolves to the winner's copy. Every copy records the recipient,
	// source owner, source transaction, and copy transaction tuple and
	// appends one copy-accepted audit row carrying the request key. Later
	// revocation never rewrites or erases the copy. Source-original writes
	// by another member stay deferred (no such path exists).
	CopySharedTransaction(ownerID, transactionID, requesterID, requestID string) (types.Transaction, error)
	// WithdrawUserGrant deletes a direct user-audience grant addressed to
	// the recipient themselves. It is the recipient's own refusal path: it
	// never touches grants addressed to anyone else or group-audience
	// grants (which belong to the source owner and their whole audience).
	// Missing grants report ErrNotFound; malformed IDs report
	// ErrGroupInvalid.
	WithdrawUserGrant(recipientID, ownerID, transactionID string) error
	// ListInboxItems returns the recipient's received-share inbox. Entries
	// derive from the ListSharedTransactions primitive: currently authorized
	// shares appear with their preview, previously seen shares that lost
	// authorization appear as canceled without content, and recorded
	// decisions (accepted/declined) survive later revocation. Sighting rows
	// never authorize; every preview re-checks current access.
	ListInboxItems(recipientID string) ([]InboxShareItem, error)
	// AcceptInboxShare records acceptance and saves one personal
	// recipient-owned copy, reusing CopySharedTransaction. It is idempotent
	// under retry: an already-accepted share returns its recorded item
	// without minting another copy, including adoption of a copy the
	// recipient saved through the shared-copies path first. Unauthorized
	// shares report ErrNotFound.
	AcceptInboxShare(recipientID, ownerID, transactionID string) (InboxShareItem, error)
	// DeclineInboxShare records the refusal and withdraws the recipient's
	// own direct grant when one addresses them, so they leave the sender's
	// sharing list; group-audience shares stay shared with the group and
	// the refusal remains recipient-local. Retries return the recorded
	// item. Unauthorized shares report ErrNotFound.
	DeclineInboxShare(recipientID, ownerID, transactionID string) (InboxShareItem, error)
	// SetInboxShareDismissed hides (or unhides) an item without changing
	// its decision state. Dismissed items leave the default list and
	// return under an explicit show-dismissed request.
	SetInboxShareDismissed(recipientID, ownerID, transactionID string, dismissed bool) (InboxShareItem, error)
	// SetInboxShareRead marks an item read or unread. Unread state only
	// changes here: listing, viewing, and deciding never clear it.
	SetInboxShareRead(recipientID, ownerID, transactionID string, read bool) (InboxShareItem, error)
	// SetSharingPolicy creates or replaces one member's automatic-sharing
	// preference for one group (GRP-02). Only the owning member may set
	// their own policy: callers must pass the authenticated member's own
	// user ID, so a group administrator cannot force another member's
	// consent. The member must currently belong to the group and every
	// selected account must belong to the member. Enabling with zero
	// accounts is rejected; zero accounts otherwise means no automatic
	// eligibility. Every committed change bumps the policy version for
	// stale-generation fencing.
	SetSharingPolicy(ownerID, groupID string, input SharingPolicyInput) (SharingPolicy, error)
	// GetSharingPolicy returns one member's stored preference. An absent
	// policy reports ErrNotFound and means automatic sharing is off.
	GetSharingPolicy(ownerID, groupID string) (SharingPolicy, error)
	// ListSharingPolicies returns every stored preference for one member.
	ListSharingPolicies(ownerID string) ([]SharingPolicy, error)
	// PreviewSharingPolicy counts the currently eligible transactions for one
	// member's stored policy plus the current audience size. Counts only:
	// no amounts, payees, or row IDs leave the owner's scope.
	PreviewSharingPolicy(ownerID, groupID string) (SharingPolicyPreview, error)
	// PreviewSharingPolicyDraft counts the currently eligible transactions for
	// unsaved preference values plus the current audience size, without
	// persisting anything (GRP-04 consent preview). Counts are computed
	// as if the draft were enabled; the echoed Enabled flag stays as
	// submitted. Counts only: no amounts, payees, or row IDs leave the
	// owner's scope. Non-members report ErrNotFound.
	PreviewSharingPolicyDraft(ownerID, groupID string, input SharingPolicyInput) (SharingPolicyPreview, error)
	// CreateCardTotalShare records the owner's decision to share only the
	// total spent on one enabled credit-card account with one group. Only
	// the owning member may create their own share, matching the
	// sharing-policy write rule: the caller must currently belong to the
	// group and the account must belong to the caller. Re-creating an
	// already-active share returns the existing row. Revoked rows are
	// retained for audit, so a share created after revocation mints a new
	// row. This grant never authorizes transaction rows.
	CreateCardTotalShare(ownerID, groupID, accountID string) (CardTotalShare, error)
	// RevokeCardTotalShare sets one owned share's revoked_at. Rows are
	// retained for audit; revoking an already-revoked share returns it
	// unchanged. Unknown or foreign shares report ErrNotFound.
	RevokeCardTotalShare(ownerID, groupID, shareID string) (CardTotalShare, error)
	// ListCardTotalShares returns one owner's card-total shares for one
	// group, revoked rows included, in creation order. Non-members and
	// unknown groups report ErrNotFound.
	ListCardTotalShares(ownerID, groupID string) ([]CardTotalShare, error)
	// ListSharedCardTotalAccess returns the active card-total shares whose
	// group currently contains both the owner and the requester, excluding
	// the requester's own shares. Leaving or removal on either side ends
	// visibility immediately.
	ListSharedCardTotalAccess(requesterID string) ([]SharedCardTotalAccess, error)
	// ListGroupSharedFeed returns the per-group shared transaction feed
	// (GRP-03): every transaction the requester is currently authorized to
	// read that belongs in the named group, each listed once however
	// many group grants, policies, accounts, or direct shares match.
	// Candidates come from the indexed references plus the explicit
	// manual grants, and every candidate passes CheckSharedTransactionAccess
	// before it is read, so a stale reference under-shares but never
	// over-shares. A transaction belongs in the group feed when the viewer
	// reaches it through the group (manual group grant or automatic
	// policy) or through a direct share from one of the group's current
	// members. Non-members and unknown groups report ErrNotFound so
	// group visibility is not enumerable. Results order by owner then
	// transaction; keyset feed pagination over the result belongs to the
	// HTTP consumer.
	ListGroupSharedFeed(requesterID, groupID string) ([]GroupFeedItem, error)
	CollectBlobGarbage(ctx context.Context, limit int) error
}
