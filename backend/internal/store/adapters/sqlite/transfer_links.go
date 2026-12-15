package sqlite

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Confirmed transfer pairs. A link wires two detector-ranked opposite legs
// as one movement so flows render it count-once. Legs store normalized
// (leg_a < leg_b, enforced by CHECK) with one membership row per leg; the
// member primary key keeps one leg in at most one link. Transaction and
// finding cascades drop links with the rows they name, so no link ever
// dangles. Fresh databases gain both tables from the shared analysis
// schema; pre-existing databases fail current-schema validation until the
// offline upgrade provisions them. No runtime migration converts old rows.
const analysisTransferLinksDDL = `CREATE TABLE IF NOT EXISTS analysis_transfer_links (
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	leg_a TEXT NOT NULL,
	leg_b TEXT NOT NULL CHECK(leg_a < leg_b),
	finding_id TEXT NOT NULL,
	actor TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	PRIMARY KEY(user_id, leg_a, leg_b),
	FOREIGN KEY(user_id, finding_id) REFERENCES analysis_findings(user_id, id) ON DELETE CASCADE,
	FOREIGN KEY(user_id, leg_a) REFERENCES transactions(user_id, id) ON DELETE CASCADE,
	FOREIGN KEY(user_id, leg_b) REFERENCES transactions(user_id, id) ON DELETE CASCADE
)`

const analysisTransferLinkMembersDDL = `CREATE TABLE IF NOT EXISTS analysis_transfer_link_members (
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	transaction_id TEXT NOT NULL,
	leg_a TEXT NOT NULL,
	leg_b TEXT NOT NULL,
	PRIMARY KEY(user_id, transaction_id),
	FOREIGN KEY(user_id, transaction_id) REFERENCES transactions(user_id, id) ON DELETE CASCADE,
	FOREIGN KEY(user_id, leg_a, leg_b) REFERENCES analysis_transfer_links(user_id, leg_a, leg_b) ON DELETE CASCADE
)`

// transferLinkLocks serializes link writes within one server instance, per
// user scope and sorted leg pair. Confirm and unlink each run in one
// database transaction; without this, two concurrent confirms for the same
// pair could each pass validation and interleave their replace writes.
// Writes for different pairs (or different users) hold different keys and
// overlap. The store contract already assumes one server and one instance,
// so a process-wide registry matches the deployment. The pair is read
// before locking (Confirm reads the finding's primary leg, Remove reads the
// stored pair); the transaction then re-reads and revalidates everything,
// so the lock key is the only thing the pre-read decides. A Remove whose
// pre-read finds no link linearizes at the pre-read: a confirm still in
// flight has no visible link to remove yet.
var transferLinkLocks keyedMutex

func transferLinkLockKey(userID, legA, legB string) string {
	return userID + "\x00" + legA + "\x00" + legB
}

// keyedMutex is a refcounted per-key mutex registry. Entries are removed
// when their last holder releases, so the registry stays bounded by the
// keys currently held or awaited.
type keyedMutex struct {
	mu      sync.Mutex
	entries map[string]*keyedMutexEntry
}

type keyedMutexEntry struct {
	mu   sync.Mutex
	refs int
}

func (k *keyedMutex) lock(key string) func() {
	k.mu.Lock()
	if k.entries == nil {
		k.entries = map[string]*keyedMutexEntry{}
	}
	entry, ok := k.entries[key]
	if !ok {
		entry = &keyedMutexEntry{}
		k.entries[key] = entry
	}
	entry.refs++
	k.mu.Unlock()

	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		k.mu.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(k.entries, key)
		}
		k.mu.Unlock()
	}
}

// transferMatchWindowDays and the complete opposite-leg predicate live in
// domain so detection, payment exclusion, and confirmation share one rule.

func sortedTransferLegs(first, second string) (string, string) {
	if second < first {
		return second, first
	}
	return first, second
}

func transferLinkInvalid(reason string) error {
	return fmt.Errorf("%w: %s", store.ErrTransferLinkInvalid, reason)
}

type transferLegEvidence struct {
	model types.Transaction
	key   domain.TransferLegFacts
}

// loadTransferLeg reads one leg's current model route plus its saved bank
// evidence in the caller's transaction. A leg without a row belongs to
// another scope (or is gone) and reports store.ErrNotFound; a leg without saved
// evidence cannot be validated as a detector pair.
func loadTransferLeg(tx *userTx, id string) (transferLegEvidence, error) {
	var leg transferLegEvidence
	rows, err := tx.Query(`SELECT `+transactionSelect+` `+transactionJoins+` WHERE p.id = ? AND p.user_id = ?`, id)
	if err != nil {
		return leg, err
	}
	defer rows.Close()
	if !rows.Next() {
		return leg, store.ErrNotFound
	}
	model, err := scanTransactionRow(rows)
	if err != nil {
		return leg, err
	}
	if err := rows.Err(); err != nil {
		return leg, err
	}
	var raw string
	if err := tx.QueryRow(`SELECT facts_json FROM transaction_source_facts WHERE transaction_id = ? AND user_id = ?`, id).Scan(&raw); err == sql.ErrNoRows {
		return leg, transferLinkInvalid("Both transfer legs need saved bank evidence.")
	} else if err != nil {
		return leg, err
	}
	var facts types.TransactionFacts
	if err := json.Unmarshal([]byte(raw), &facts); err != nil {
		return leg, err
	}
	key, ok := domain.TransferLegKey(facts)
	if !ok {
		return leg, transferLinkInvalid("Transfer legs must carry a valid non-zero amount.")
	}
	if model.SourceAccountID != nil {
		key.AccountID = *model.SourceAccountID
	} else if len(model.Destinations) > 0 {
		key.AccountID = model.Destinations[0]
	}
	key.Settled = domain.SettledParticipates(model)
	leg = transferLegEvidence{model: model, key: key}
	return leg, nil
}

func invalidTransferPair(first, second transferLegEvidence) error {
	problem := domain.CheckTransferLegPair(first.key, second.key)
	switch problem {
	case domain.TransferMatchAccount:
		return transferLinkInvalid("Transfer legs must be on different accounts.")
	case domain.TransferMatchUnsettled:
		return transferLinkInvalid("Both transfer legs must be settled.")
	case domain.TransferMatchCurrency:
		return transferLinkInvalid("Both transfer legs must be in USD.")
	case domain.TransferMatchCents:
		return transferLinkInvalid("Transfer legs must match to the exact cent.")
	case domain.TransferMatchDirection:
		return transferLinkInvalid("Transfer pairs need opposite directions: both legs post the same sign, and same-sign pairs are not supported as one movement.")
	}
	// Confirmation uses the same nettable-link predicate as projection rows and
	// flows. Same-route pairs stay split, so they cannot back a link. The leg
	// amounts already matched to the cent above; realized netting uses the
	// projection's rounded-currency comparison.
	firstAmount := float64(first.key.Cents) / 100
	secondAmount := float64(second.key.Cents) / 100
	if _, _, _, ok := domain.NettableTransferLink(&first.model, &second.model, firstAmount, secondAmount); !ok {
		return transferLinkInvalid("Transfer pairs need one external outflow and one external inflow: same-route pairs stay split and cannot link as one movement.")
	}
	if problem == domain.TransferMatchWindow {
		return transferLinkInvalid("Transfer legs must post within 7 days of each other.")
	}
	return nil
}

func scanTransferLink(row interface{ Scan(...any) error }) (types.TransferLink, error) {
	var link types.TransferLink
	err := row.Scan(&link.LegA, &link.LegB, &link.FindingID, &link.Actor, &link.CreatedAt)
	return link, err
}

// bumpAnalysisForTransferLinkTx dirties every leg whose payment exclusion
// changed through the existing dirty-fact path: one analysis revision bump
// plus a dirty row per leg, so the next payments pass recomputes the touched
// streams (and their candidate components) with the new link set instead of
// carrying exclusions forward. The facts themselves did not change, so the
// rows ride the generic facts-changed kind.
func bumpAnalysisForTransferLinkTx(tx *userTx, legs map[string]bool) error {
	if _, err := tx.Exec(`INSERT INTO analysis_inputs(user_id, revision) VALUES (?, 1)
		ON CONFLICT(user_id) DO UPDATE SET revision = revision + 1`, tx.userID); err != nil {
		return err
	}
	sorted := make([]string, 0, len(legs))
	for leg := range legs {
		sorted = append(sorted, leg)
	}
	sort.Strings(sorted)
	for _, leg := range sorted {
		if _, err := tx.Exec(`INSERT INTO analysis_fact_dirty(user_id, transaction_id, revision, kind)
			VALUES (?, ?, (SELECT revision FROM analysis_inputs WHERE user_id = ?), 'facts-changed')
			ON CONFLICT(user_id, transaction_id) DO UPDATE SET revision = excluded.revision, kind = excluded.kind`, tx.userID, leg, tx.userID); err != nil {
			return err
		}
	}
	return nil
}

// ConfirmTransferPair wires one detector-ranked opposite-leg pair as a single
// transfer: it validates both legs, replaces any active link touching either
// leg, and records analysis feedback acceptance for the finding in the same
// transaction. Confirming the same pair again returns the same link.
func (s *sqliteStore) ConfirmTransferPair(findingID, peerTransactionID, actor string) (types.TransferLink, error) {
	var link types.TransferLink
	// Key the lock by the sorted pair before opening the write transaction:
	// holding the single connection while awaiting the lock would starve
	// the current holder. The transaction below re-reads the finding and
	// revalidates fully, so this read only chooses the lock key.
	var primaryTransactionID string
	if err := s.db.QueryRow(`SELECT transaction_id FROM analysis_findings WHERE id = ? AND user_id = ?`, findingID).Scan(&primaryTransactionID); err == sql.ErrNoRows {
		return link, store.ErrNotFound
	} else if err != nil {
		return link, err
	}
	preLegA, preLegB := sortedTransferLegs(primaryTransactionID, peerTransactionID)
	unlock := transferLinkLocks.lock(transferLinkLockKey(s.db.userID, preLegA, preLegB))
	defer unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return link, err
	}
	defer tx.Rollback()
	var detectionJSON, reviewJSON, status string
	var analysisType string
	var runID string
	var feedbackRevision int64
	var dismissed bool
	err = tx.QueryRow(`SELECT f.detection_json, f.run_id, f.review_json, f.feedback_revision, f.dismissed, f.status, f.analysis_type
		FROM analysis_findings f WHERE f.id = ? AND f.user_id = ?`, findingID).Scan(
		&detectionJSON, &runID, &reviewJSON, &feedbackRevision, &dismissed, &status, &analysisType)
	if err == sql.ErrNoRows {
		return link, store.ErrNotFound
	}
	if err != nil {
		return link, err
	}
	if analysisType != "transfer" {
		return link, transferLinkInvalid("This finding is not a transfer pair.")
	}
	if status != "active" {
		return link, transferLinkInvalid("This finding is no longer active.")
	}
	if dismissed {
		return link, transferLinkInvalid("This finding is dismissed. Restore it to confirm a pair.")
	}
	var detection types.AnalysisDetection
	if err := json.Unmarshal([]byte(detectionJSON), &detection); err != nil {
		return link, err
	}
	candidate := false
	if len(detection.Evidence) > 0 {
		for _, id := range detection.Evidence[0].TransactionIDs {
			if id == peerTransactionID {
				candidate = true
				break
			}
		}
	}
	if !candidate {
		return link, transferLinkInvalid("The selected transaction is not a detector-ranked candidate for this finding.")
	}
	first, err := loadTransferLeg(tx, detection.TransactionID)
	if err != nil {
		return link, err
	}
	second, err := loadTransferLeg(tx, peerTransactionID)
	if err != nil {
		return link, err
	}
	if err := invalidTransferPair(first, second); err != nil {
		return link, err
	}
	legA, legB := sortedTransferLegs(detection.TransactionID, peerTransactionID)
	existing, err := scanTransferLink(tx.QueryRow(`SELECT leg_a, leg_b, finding_id, actor, created_at FROM analysis_transfer_links WHERE leg_a = ? AND leg_b = ? AND user_id = ?`, legA, legB))
	if err == nil {
		if existing.FindingID == findingID {
			return existing, nil
		}
	} else if err != sql.ErrNoRows {
		return link, err
	}
	// Every leg whose payment exclusion changes dirties after the write:
	// the new pair plus any partner this confirm displaces.
	displaced := map[string]bool{legA: true, legB: true}
	displacedRows, err := tx.Query(`SELECT leg_a, leg_b FROM analysis_transfer_links WHERE (leg_a = ? OR leg_b = ? OR leg_a = ? OR leg_b = ?) AND user_id = ?`, detection.TransactionID, detection.TransactionID, peerTransactionID, peerTransactionID)
	if err != nil {
		return link, err
	}
	for displacedRows.Next() {
		var displacedA, displacedB string
		if err := displacedRows.Scan(&displacedA, &displacedB); err != nil {
			displacedRows.Close()
			return link, err
		}
		displaced[displacedA] = true
		displaced[displacedB] = true
	}
	if err := displacedRows.Err(); err != nil {
		displacedRows.Close()
		return link, err
	}
	displacedRows.Close()
	if _, err := tx.Exec(`DELETE FROM analysis_transfer_links WHERE (leg_a = ? OR leg_b = ? OR leg_a = ? OR leg_b = ?) AND user_id = ?`, detection.TransactionID, detection.TransactionID, peerTransactionID, peerTransactionID); err != nil {
		return link, err
	}
	now := time.Now().Unix()
	if actor == "" {
		actor = tx.userID
	}
	if _, err := tx.Exec(`INSERT INTO analysis_transfer_links(leg_a, leg_b, finding_id, actor, created_at, user_id) VALUES (?, ?, ?, ?, ?, ?)`, legA, legB, findingID, actor, now); err != nil {
		return link, err
	}
	for _, leg := range []string{legA, legB} {
		if _, err := tx.Exec(`INSERT INTO analysis_transfer_link_members(transaction_id, leg_a, leg_b, user_id) VALUES (?, ?, ?, ?)
			ON CONFLICT(user_id, transaction_id) DO UPDATE SET leg_a = excluded.leg_a, leg_b = excluded.leg_b`, leg, legA, legB); err != nil {
			return link, err
		}
	}
	var review *types.AnalysisReview
	if err := json.Unmarshal([]byte(reviewJSON), &review); err != nil {
		return link, err
	}
	if review == nil || review.Decision != "confirmed" {
		requestID, err := newRowID()
		if err != nil {
			return link, err
		}
		if _, err := applyAnalysisFeedback(tx, findingID, types.AnalysisFeedbackInput{
			RequestID: requestID, RunID: runID, Revision: feedbackRevision, Action: "confirm", Actor: actor,
		}, true); err != nil {
			return link, err
		}
	}
	if err := bumpAnalysisForTransferLinkTx(tx, displaced); err != nil {
		return link, err
	}
	link = types.TransferLink{LegA: legA, LegB: legB, FindingID: findingID, Actor: actor, CreatedAt: now}
	// A confirmed pair changes how the projection nets these legs, so the
	// cached projection must be dirtied in the same transaction.
	if err := markProjectionDirtyTx(tx); err != nil {
		return types.TransferLink{}, err
	}
	if err := tx.Commit(); err != nil {
		return types.TransferLink{}, err
	}
	return link, nil
}

// RemoveTransferLinkByLeg deletes the active link touching one leg. A leg
// with no active link reports store.ErrNotFound.
func (s *sqliteStore) RemoveTransferLinkByLeg(transactionID string) (types.TransferLink, error) {
	var link types.TransferLink
	// Read the stored pair first so the lock key matches Confirm's key for
	// the same pair. No visible link here means nothing to remove; the
	// transaction below re-reads the pair under the lock.
	var preLegA, preLegB string
	if err := s.db.QueryRow(`SELECT leg_a, leg_b FROM analysis_transfer_link_members WHERE transaction_id = ? AND user_id = ?`, transactionID).Scan(&preLegA, &preLegB); err == sql.ErrNoRows {
		return link, store.ErrNotFound
	} else if err != nil {
		return link, err
	}
	unlock := transferLinkLocks.lock(transferLinkLockKey(s.db.userID, preLegA, preLegB))
	defer unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return link, err
	}
	defer tx.Rollback()
	var legA, legB string
	if err := tx.QueryRow(`SELECT leg_a, leg_b FROM analysis_transfer_link_members WHERE transaction_id = ? AND user_id = ?`, transactionID).Scan(&legA, &legB); err == sql.ErrNoRows {
		return link, store.ErrNotFound
	} else if err != nil {
		return link, err
	}
	link, err = scanTransferLink(tx.QueryRow(`SELECT leg_a, leg_b, finding_id, actor, created_at FROM analysis_transfer_links WHERE leg_a = ? AND leg_b = ? AND user_id = ?`, legA, legB))
	if err == sql.ErrNoRows {
		return types.TransferLink{}, store.ErrNotFound
	}
	if err != nil {
		return types.TransferLink{}, err
	}
	if _, err := tx.Exec(`DELETE FROM analysis_transfer_links WHERE leg_a = ? AND leg_b = ? AND user_id = ?`, legA, legB); err != nil {
		return types.TransferLink{}, err
	}
	if err := bumpAnalysisForTransferLinkTx(tx, map[string]bool{legA: true, legB: true}); err != nil {
		return types.TransferLink{}, err
	}
	// Unlinking restores the split-leg totals, so dirty the cached
	// projection in the same transaction as the delete.
	if err := markProjectionDirtyTx(tx); err != nil {
		return types.TransferLink{}, err
	}
	return link, tx.Commit()
}

// ListTransferLinks returns every active confirmed pair in leg order.
func (s *sqliteStore) ListTransferLinks() ([]types.TransferLink, error) {
	rows, err := s.db.Query(`SELECT leg_a, leg_b, finding_id, actor, created_at FROM analysis_transfer_links WHERE user_id = ? ORDER BY leg_a, leg_b`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	links := []types.TransferLink{}
	for rows.Next() {
		link, err := scanTransferLink(rows)
		if err != nil {
			return nil, err
		}
		links = append(links, link)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.Slice(links, func(i, j int) bool {
		if links[i].LegA != links[j].LegA {
			return links[i].LegA < links[j].LegA
		}
		return links[i].LegB < links[j].LegB
	})
	return links, nil
}
