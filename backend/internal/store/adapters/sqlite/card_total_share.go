// Card-total-only sharing consent (totals, never line items). One row is
// one owner decision to share the aggregate spent on one enabled
// credit-card account with every current member of one group. Unlike
// SharingPolicy, this table never authorizes transaction reads: the
// recipient surface computes the owner's Safe Spending per-card total
// server-side and returns aggregates only. Revocation stamps revoked_at
// and retains the row for audit; a partial unique index keeps at most one
// active row per owner, group, and account.
//
// The owner column is user_id (not owner_user_id): refreshmodel copies
// user-scoped tables by user_id, so a full refresh carries these grants
// like account_classifications while a financial-only publication leaves
// them behind. The store API still names the owner explicitly.
package sqlite

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// cardTotalShareSchemaStatements creates the card-total consent table and
// its indexes. The partial unique index is the one-active-grant rule;
// account IDs are validated against the owner's accounts at write time and
// deliberately not foreign keys, so a deleted account's grant simply
// stops resolving at read time. store.Group deletion cascades (backstopped by
// deleteGroupSharingRows); user deletion cascades with the user.
func cardTotalShareSchemaStatements() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS card_total_shares (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			group_id TEXT NOT NULL REFERENCES user_groups(id) ON DELETE CASCADE,
			account_id TEXT NOT NULL,
			created_at INTEGER NOT NULL,
			revoked_at INTEGER
		)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS card_total_shares_active ON card_total_shares(user_id, group_id, account_id) WHERE revoked_at IS NULL`,
		`CREATE INDEX IF NOT EXISTS card_total_shares_group ON card_total_shares(group_id, user_id)`,
	}
}

const cardTotalShareColumns = `id, user_id, group_id, account_id, created_at, revoked_at`

func scanCardTotalShare(scanner interface {
	Scan(dest ...any) error
}) (store.CardTotalShare, error) {
	var share store.CardTotalShare
	var revoked sql.NullInt64
	if err := scanner.Scan(&share.ID, &share.OwnerUserID, &share.GroupID, &share.AccountID, &share.CreatedAt, &revoked); err != nil {
		return store.CardTotalShare{}, err
	}
	if revoked.Valid {
		value := revoked.Int64
		share.RevokedAt = &value
	}
	return share, nil
}

func cardTotalShareAuditDetail(share store.CardTotalShare) string {
	encoded, err := json.Marshal(map[string]any{
		"share":   share.ID,
		"account": share.AccountID,
	})
	if err != nil {
		return "{}"
	}
	return string(encoded)
}

// isCardTotalCreateRace reports the two failures a lost create race can
// surface: the partial unique index rejecting the insert, and a busy
// snapshot when the deferred transaction tries to write after a peer
// committed. Both mean a winner may already hold the active row, so the
// caller re-reads it after rollback instead of failing.
func isCardTotalCreateRace(err error) bool {
	if err == nil {
		return false
	}
	if isUniqueViolation(err) {
		return true
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "database is locked") || strings.Contains(message, "busy")
}

// activeCardTotalShare reads the currently active share for one owner,
// group, and account outside any transaction.
func (d *Database) activeCardTotalShare(ownerID, groupID, accountID string) (store.CardTotalShare, bool, error) {
	share, err := scanCardTotalShare(d.db.QueryRow(
		`SELECT `+cardTotalShareColumns+` FROM card_total_shares WHERE user_id = ? AND group_id = ? AND account_id = ? AND revoked_at IS NULL`,
		ownerID, groupID, accountID))
	if errors.Is(err, sql.ErrNoRows) {
		return store.CardTotalShare{}, false, nil
	}
	if err != nil {
		return store.CardTotalShare{}, false, err
	}
	return share, true, nil
}

// recoverCardTotalCreateRace honours the idempotent-return contract after
// a lost race: bounded re-reads (the winner may still be committing when
// the loser hits a busy snapshot) until the active row appears.
func (d *Database) recoverCardTotalCreateRace(ownerID, groupID, accountID string, cause error) (store.CardTotalShare, error) {
	for attempt := 0; attempt < 10; attempt++ {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * 10 * time.Millisecond)
		}
		existing, found, err := d.activeCardTotalShare(ownerID, groupID, accountID)
		if err == nil && found {
			return existing, nil
		}
		if err != nil && !isCardTotalCreateRace(err) {
			return store.CardTotalShare{}, err
		}
	}
	return store.CardTotalShare{}, fmt.Errorf("record card-total share: %w", cause)
}

// CreateCardTotalShare creates or returns the active share for one owner,
// group, and account. Membership follows the sharing-policy write rule
// (requirePolicyMember): the owner must currently belong to the group, so
// a plain member sharing their own card works and nobody can consent for
// another member. The account must be the owner's own enabled credit
// card; anything else is store.ErrGroupInvalid, unknown groups and non-members
// are store.ErrNotFound. A create that loses a race to a peer's identical
// create returns the winner's row (see recoverCardTotalCreateRace).
func (d *Database) CreateCardTotalShare(ownerID, groupID, accountID string) (store.CardTotalShare, error) {
	if !validSharingUserID(ownerID) {
		return store.CardTotalShare{}, fmt.Errorf("%w: card-total owner must be a user ID", store.ErrGroupInvalid)
	}
	if !validSharingGroupID(groupID) {
		return store.CardTotalShare{}, fmt.Errorf("%w: card-total group must be a group ID", store.ErrGroupInvalid)
	}
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return store.CardTotalShare{}, fmt.Errorf("%w: card-total account is required", store.ErrGroupInvalid)
	}
	tx, err := d.db.Begin()
	if err != nil {
		return store.CardTotalShare{}, err
	}
	defer tx.Rollback()
	var users int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM users WHERE id = ?`, ownerID).Scan(&users); err != nil {
		return store.CardTotalShare{}, err
	}
	if users != 1 {
		return store.CardTotalShare{}, store.ErrNotFound
	}
	if err := requirePolicyMember(tx, groupID, ownerID); err != nil {
		return store.CardTotalShare{}, err
	}
	var kind string
	var enabled int
	err = tx.QueryRow(`SELECT kind, enabled FROM accounts WHERE user_id = ? AND id = ?`, ownerID, accountID).Scan(&kind, &enabled)
	if errors.Is(err, sql.ErrNoRows) {
		return store.CardTotalShare{}, fmt.Errorf("%w: unknown card-total account %q", store.ErrGroupInvalid, accountID)
	}
	if err != nil {
		return store.CardTotalShare{}, err
	}
	if kind != string(types.AccountKindCreditCard) || enabled == 0 {
		return store.CardTotalShare{}, fmt.Errorf("%w: card-total account %q is not an enabled credit card", store.ErrGroupInvalid, accountID)
	}
	if existing, err := scanCardTotalShare(tx.QueryRow(
		`SELECT `+cardTotalShareColumns+` FROM card_total_shares WHERE user_id = ? AND group_id = ? AND account_id = ? AND revoked_at IS NULL`,
		ownerID, groupID, accountID)); err == nil {
		if err := tx.Commit(); err != nil {
			return store.CardTotalShare{}, err
		}
		return existing, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return store.CardTotalShare{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return store.CardTotalShare{}, fmt.Errorf("generate card-total share id: %w", err)
	}
	now := time.Now().Unix()
	share := store.CardTotalShare{
		ID: id.String(), OwnerUserID: ownerID, GroupID: groupID,
		AccountID: accountID, CreatedAt: now,
	}
	if _, err := tx.Exec(`INSERT INTO card_total_shares(id, user_id, group_id, account_id, created_at, revoked_at) VALUES (?, ?, ?, ?, ?, NULL)`,
		share.ID, ownerID, groupID, accountID, now); err != nil {
		if isCardTotalCreateRace(err) {
			_ = tx.Rollback()
			return d.recoverCardTotalCreateRace(ownerID, groupID, accountID, err)
		}
		return store.CardTotalShare{}, fmt.Errorf("record card-total share: %w", err)
	}
	if err := auditSharingRaw(tx, ownerID, ownerID, "card-total-share-set", "", "", "", groupID, cardTotalShareAuditDetail(share)); err != nil {
		return store.CardTotalShare{}, err
	}
	if err := tx.Commit(); err != nil {
		if isCardTotalCreateRace(err) {
			_ = tx.Rollback()
			return d.recoverCardTotalCreateRace(ownerID, groupID, accountID, err)
		}
		return store.CardTotalShare{}, err
	}
	return share, nil
}

// RevokeCardTotalShare stamps revoked_at on one owned share. The row is
// retained for audit. Revoking again returns the already-revoked row
// unchanged. Unknown, foreign, or other-group shares are store.ErrNotFound.
func (d *Database) RevokeCardTotalShare(ownerID, groupID, shareID string) (store.CardTotalShare, error) {
	if !validSharingUserID(ownerID) || !validSharingGroupID(groupID) || strings.TrimSpace(shareID) == "" {
		return store.CardTotalShare{}, fmt.Errorf("%w: card-total owner, group, and share must identify one share", store.ErrGroupInvalid)
	}
	tx, err := d.db.Begin()
	if err != nil {
		return store.CardTotalShare{}, err
	}
	defer tx.Rollback()
	share, err := scanCardTotalShare(tx.QueryRow(
		`SELECT `+cardTotalShareColumns+` FROM card_total_shares WHERE user_id = ? AND group_id = ? AND id = ?`,
		ownerID, groupID, strings.TrimSpace(shareID)))
	if errors.Is(err, sql.ErrNoRows) {
		return store.CardTotalShare{}, store.ErrNotFound
	}
	if err != nil {
		return store.CardTotalShare{}, err
	}
	if share.RevokedAt != nil {
		if err := tx.Commit(); err != nil {
			return store.CardTotalShare{}, err
		}
		return share, nil
	}
	now := time.Now().Unix()
	if _, err := tx.Exec(`UPDATE card_total_shares SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL`, now, share.ID); err != nil {
		return store.CardTotalShare{}, fmt.Errorf("revoke card-total share: %w", err)
	}
	share.RevokedAt = &now
	if err := auditSharingRaw(tx, ownerID, ownerID, "card-total-share-revoked", "", "", "", groupID, cardTotalShareAuditDetail(share)); err != nil {
		return store.CardTotalShare{}, err
	}
	if err := tx.Commit(); err != nil {
		return store.CardTotalShare{}, err
	}
	return share, nil
}

// ListCardTotalShares returns one owner's shares for one group, revoked
// rows included for audit display, in creation order. The owner must
// currently belong to the group; non-members report store.ErrNotFound like the
// policy reads, so membership is not enumerable.
func (d *Database) ListCardTotalShares(ownerID, groupID string) ([]store.CardTotalShare, error) {
	if !validSharingUserID(ownerID) || !validSharingGroupID(groupID) {
		return nil, fmt.Errorf("%w: card-total owner and group must identify one list", store.ErrGroupInvalid)
	}
	tx, err := d.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err := requirePolicyMember(tx, groupID, ownerID); err != nil {
		return nil, err
	}
	rows, err := tx.Query(`SELECT `+cardTotalShareColumns+` FROM card_total_shares WHERE user_id = ? AND group_id = ? ORDER BY created_at, id`, ownerID, groupID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	shares := []store.CardTotalShare{}
	for rows.Next() {
		share, err := scanCardTotalShare(rows)
		if err != nil {
			return nil, err
		}
		shares = append(shares, share)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return shares, nil
}

// ListSharedCardTotalAccess returns every active card-total share the
// requester can currently see: the requester and the owner both hold live
// membership in the share's group, mirroring the group arm of
// CheckSharedTransactionAccess. The owner's own shares are excluded: a
// member's SharedFeed never lists their own totals back to them. The
// owner's display name resolves from that membership row, falling back
// to the owner ID like the group feed.
func (d *Database) ListSharedCardTotalAccess(requesterID string) ([]store.SharedCardTotalAccess, error) {
	if !validSharingUserID(requesterID) {
		return []store.SharedCardTotalAccess{}, nil
	}
	rows, err := d.db.Query(`SELECT s.id, s.user_id, s.group_id, s.account_id, s.created_at, s.revoked_at, owner.display_name
		FROM card_total_shares s
		JOIN group_members requester ON requester.group_id = s.group_id AND requester.user_id = ?
		JOIN group_members owner ON owner.group_id = s.group_id AND owner.user_id = s.user_id
		WHERE s.revoked_at IS NULL AND s.user_id <> ?
		ORDER BY s.group_id, s.user_id, s.account_id`, requesterID, requesterID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	access := []store.SharedCardTotalAccess{}
	for rows.Next() {
		var share store.CardTotalShare
		var revoked sql.NullInt64
		var display sql.NullString
		if err := rows.Scan(&share.ID, &share.OwnerUserID, &share.GroupID, &share.AccountID, &share.CreatedAt, &revoked, &display); err != nil {
			return nil, err
		}
		if revoked.Valid {
			value := revoked.Int64
			share.RevokedAt = &value
		}
		name := share.OwnerUserID
		if display.Valid && display.String != "" {
			name = display.String
		}
		access = append(access, store.SharedCardTotalAccess{Share: share, SourceDisplayName: name})
	}
	return access, rows.Err()
}

// deleteGroupCardTotalShares drops consent rows naming a deleted group in
// the same transaction as the group delete, mirroring the policy cleanup.
func deleteGroupCardTotalShares(tx *sql.Tx, groupID string) error {
	if _, err := tx.Exec(`DELETE FROM card_total_shares WHERE group_id = ?`, groupID); err != nil {
		return fmt.Errorf("clear group card-total shares: %w", err)
	}
	return nil
}

// clearCardTotalSharesForUser removes shares the user issued when their
// model is replaced or cleared: replacement account IDs are new rows, and
// old consents must not attach to them.
func clearCardTotalSharesForUser(tx *userTx) error {
	if _, err := tx.Exec(`DELETE FROM card_total_shares WHERE user_id = ?`); err != nil {
		return fmt.Errorf("clear card-total shares: %w", err)
	}
	return nil
}
