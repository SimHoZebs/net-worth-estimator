package sqlite

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// claimChange is one committed claim write: a claim set or released on one
// transaction, attributed to the write path that made it. Previous fields
// name the claim the write replaced, and are empty when there was none.
type claimChange struct {
	source                 string
	action                 string // "set" or "release"
	transactionID          string
	scheduleID             string
	occurrenceDate         string
	previousScheduleID     string
	previousOccurrenceDate string
}

// logClaimChanges records committed claim writes. It runs only after the
// surrounding transaction commits, so the log never claims a write that
// rolled back. It logs identifiers and dates only, never names, amounts,
// or subjects.
func logClaimChanges(events []claimChange) {
	for _, event := range events {
		attrs := []any{
			"source", event.source,
			"action", event.action,
			"transaction_id", event.transactionID,
		}
		if event.scheduleID != "" {
			attrs = append(attrs, "schedule_id", event.scheduleID, "occurrence_date", event.occurrenceDate)
		}
		if event.previousScheduleID != "" {
			attrs = append(attrs, "previous_schedule_id", event.previousScheduleID, "previous_occurrence_date", event.previousOccurrenceDate)
		}
		slog.Info("transaction claim changed", attrs...)
	}
}

// claimedAveragePromotion records one committed switch of a schedule's
// amount to claimed-average, with the fallback it started from.
type claimedAveragePromotion struct {
	scheduleID string
	fallback   float64
	claims     int
}

// logClaimedAveragePromotions records committed amount promotions with the
// same post-commit discipline as claim changes.
func logClaimedAveragePromotions(events []claimedAveragePromotion) {
	for _, event := range events {
		slog.Info("schedule amount switched to claimed-average",
			"schedule_id", event.scheduleID,
			"fallback", event.fallback,
			"claims", event.claims)
	}
}

// flushEvents logs every claim-side event collected inside the committed
// transaction. Commit sites call it only after a successful commit.
func (t *userTx) flushEvents() {
	logClaimChanges(t.claimEvents)
	logClaimedAveragePromotions(t.promotionEvents)
}

// promotionEligibleSource reports whether a claim write from this source
// may promote its schedule to claimed-average. Creation-time writes (the
// schedule or transaction was just authored with its amount) and
// restore/import writes (amounts are carried verbatim) never promote.
func promotionEligibleSource(source string) bool {
	switch source {
	case "transaction_update", "transaction_create", "auto_claim_sweep",
		"set_transaction_claims", "pattern_existing_schedule", "merge_hold":
		return true
	}
	return false
}

// maybePromoteClaimedAverageTx switches the claimed schedule's amount to
// claimed-average when its claimed actuals consistently disagree with the
// literal amount (see domain.ClaimedAveragePromotion), inside the claim
// write's transaction so the switch commits or rolls back with the claim.
func maybePromoteClaimedAverageTx(tx *userTx, source string, scheduleID string) error {
	if !promotionEligibleSource(source) {
		return nil
	}
	var amountJSON string
	err := tx.QueryRow(`SELECT amount_resolution_json FROM recurrence_rules WHERE id = ? AND user_id = ?`, scheduleID).Scan(&amountJSON)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read schedule %s amount: %w", scheduleID, err)
	}
	var amount types.TransactionAmountResolution
	if err := json.Unmarshal([]byte(amountJSON), &amount); err != nil {
		return fmt.Errorf("read schedule %s amount: %w", scheduleID, err)
	}
	rows, err := tx.Query(`SELECT t.id, t.amount_resolution_json, t.void, s.enabled, c.fulfills_occurrence_date FROM transaction_claims c
		JOIN transactions t ON t.id = c.transaction_id AND t.user_id = c.user_id
		JOIN transaction_sim s ON s.transaction_id = t.id AND s.user_id = t.user_id
		WHERE c.fulfills_rule_id = ? AND c.user_id = ?`, scheduleID)
	if err != nil {
		return fmt.Errorf("read claims for schedule %s: %w", scheduleID, err)
	}
	var claimed []types.Transaction
	for rows.Next() {
		var transaction types.Transaction
		var txAmountJSON string
		var voided, enabled int
		var occurrence string
		if err := rows.Scan(&transaction.ID, &txAmountJSON, &voided, &enabled, &occurrence); err != nil {
			rows.Close()
			return fmt.Errorf("read claims for schedule %s: %w", scheduleID, err)
		}
		if err := json.Unmarshal([]byte(txAmountJSON), &transaction.Amount); err != nil {
			rows.Close()
			return fmt.Errorf("read claims for schedule %s: %w", scheduleID, err)
		}
		transaction.Enabled = enabled != 0
		transaction.Void = voided != 0
		transaction.Claim = &types.TransactionClaim{ScheduleID: scheduleID, OccurrenceDate: types.IsoDate(occurrence)}
		claimed = append(claimed, transaction)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("read claims for schedule %s: %w", scheduleID, err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("read claims for schedule %s: %w", scheduleID, err)
	}
	descriptor, fallback, claims, ok := domain.ClaimedAveragePromotion(
		types.Schedule{ID: scheduleID, Amount: amount}, claimed)
	if !ok {
		return nil
	}
	encoded, err := json.Marshal(descriptor)
	if err != nil {
		return fmt.Errorf("encode claimed-average amount for schedule %s: %w", scheduleID, err)
	}
	if _, err := tx.Exec(`UPDATE recurrence_rules SET amount_resolution_json = ? WHERE id = ? AND user_id = ?`, string(encoded), scheduleID); err != nil {
		return fmt.Errorf("switch schedule %s to claimed-average: %w", scheduleID, err)
	}
	tx.promotionEvents = append(tx.promotionEvents, claimedAveragePromotion{
		scheduleID: scheduleID,
		fallback:   fallback,
		claims:     claims,
	})
	return nil
}

// SetTransactionClaims replaces occurrence claims for the named transactions in one
// transaction. It touches only transaction_claims plus enabling a claimed
// pending hold so concurrent name or amount edits never lose data.
func (s *sqliteStore) SetTransactionClaims(claims []types.TransactionClaimUpdate) ([]types.Transaction, error) {
	return s.setTransactionClaims(claims, nil, "set_transaction_claims")
}

// SetPatternTransactionClaimsAndSchedule persists one pattern-to-existing-rule
// link in a single write: pattern acceptance, a partial schedule update
// (only startDate and/or endDate columns, only when moved), and every
// occurrence claim. The claims are never skipped. Inside the same transaction
// it re-checks that the rule is still enabled, that its start/end still equal
// the preview basis (else HTTP-409 conflict), and that no enabled transaction
// outside the pattern claims the rule.
func (s *sqliteStore) SetPatternTransactionClaimsAndSchedule(findingID, actor string, claims []types.TransactionClaimUpdate, adjustment types.PatternScheduleAdjustment) ([]types.Transaction, error) {
	updated := make([]types.Transaction, 0, len(claims))
	err := withRowTx(s.db, func(tx *userTx) error {
		if err := acceptRecurringPattern(tx, findingID, actor); err != nil {
			return err
		}
		if err := checkRuleForPatternLinkTx(tx, adjustment); err != nil {
			return err
		}
		if err := updateRuleStartEndTx(tx, adjustment); err != nil {
			return err
		}
		for _, item := range claims {
			if err := insertClaimTx(tx, "pattern_existing_schedule", item); err != nil {
				return err
			}
		}
		// Claims dirty from projection start inside this transaction: a
		// claim enables a pending row whose own dates can predate the
		// occurrence, and only a stored read would reveal that.
		return markProjectionDirtyTx(tx)
	})
	if err != nil {
		return nil, err
	}
	model, err := s.LoadModel()
	if err != nil {
		return nil, err
	}
	byID := make(map[string]types.Transaction, len(model.Transactions))
	for _, transaction := range model.Transactions {
		byID[transaction.ID] = transaction
	}
	for _, item := range claims {
		transaction, ok := byID[item.TransactionID]
		if !ok {
			return nil, store.NotFound(item.TransactionID)
		}
		updated = append(updated, transaction)
	}
	return updated, nil
}

// scheduleChangedConflict reports a concurrent schedule change detected inside
// the link transaction; handlers map it to HTTP 409.
func scheduleChangedConflict() error {
	return fmt.Errorf("%w: The schedule changed. Review the link again.", store.ErrPatternToExistingScheduleConflict)
}

// checkRuleForPatternLinkTx re-reads the rule inside the link transaction and
// rejects (conflict) when it is disabled, its start/end no longer equal the
// preview basis, or an enabled transaction outside the pattern already claims
// it.
func checkRuleForPatternLinkTx(tx *userTx, adjustment types.PatternScheduleAdjustment) error {
	var enabled int
	var startDate string
	var endDate sql.NullString
	if err := tx.QueryRow(`SELECT enabled, start_date, end_date FROM recurrence_rules WHERE id = ? AND user_id = ?`, adjustment.RuleID).Scan(&enabled, &startDate, &endDate); err != nil {
		if err == sql.ErrNoRows {
			return scheduleChangedConflict()
		}
		return fmt.Errorf("read rule %s: %w", adjustment.RuleID, err)
	}
	if enabled == 0 {
		return fmt.Errorf("%w: That forecast schedule is disabled. Enable it before adding payments to it.", store.ErrPatternToExistingScheduleConflict)
	}
	if startDate != adjustment.ExpectStart {
		return scheduleChangedConflict()
	}
	if !nullStringEqual(endDate, adjustment.ExpectEnd) {
		return scheduleChangedConflict()
	}
	// Conflict: any enabled transaction NOT in this pattern's occurrence IDs
	// claiming this rule blocks linking. Disabled transactions claim nothing.
	// Placeholder order is load-bearing: the appended scope argument binds
	// to the LAST placeholder, so it comes after the rule id and any NOT IN list.
	query := `SELECT COUNT(*) FROM transaction_claims c
		JOIN transaction_sim t ON t.transaction_id = c.transaction_id AND t.user_id = c.user_id
		WHERE c.fulfills_rule_id = ? AND t.enabled = 1`
	args := []any{adjustment.RuleID}
	if len(adjustment.OccurrenceIDs) > 0 {
		placeholders := ""
		for i, id := range adjustment.OccurrenceIDs {
			if i > 0 {
				placeholders += ","
			}
			placeholders += "?"
			args = append(args, id)
		}
		query += " AND c.transaction_id NOT IN (" + placeholders + ")"
	}
	query += " AND c.user_id = ?"
	var claimed int
	if err := tx.QueryRow(query, args...).Scan(&claimed); err != nil {
		return fmt.Errorf("check rule claims %s: %w", adjustment.RuleID, err)
	}
	if claimed > 0 {
		return fmt.Errorf("%w: That schedule already has payments linked from another source. Pick a different schedule or unlink those payments first.", store.ErrPatternToExistingScheduleConflict)
	}
	return nil
}

// nullStringEqual compares a nullable DB string with an optional Go string.
func nullStringEqual(db sql.NullString, want *string) bool {
	if !db.Valid {
		return want == nil
	}
	return want != nil && db.String == *want
}

// updateRuleStartEndTx writes only the moved start_date / end_date columns;
// every other rule field is left untouched so concurrent edits are not
// clobbered.
func updateRuleStartEndTx(tx *userTx, adjustment types.PatternScheduleAdjustment) error {
	if adjustment.StartDate != nil {
		if _, err := tx.Exec(`UPDATE recurrence_rules SET start_date = ? WHERE id = ? AND user_id = ?`, *adjustment.StartDate, adjustment.RuleID); err != nil {
			return fmt.Errorf("move rule start %s: %w", adjustment.RuleID, err)
		}
	}
	if adjustment.SetEnd {
		var value any
		if adjustment.EndDate != nil {
			value = *adjustment.EndDate
		}
		if _, err := tx.Exec(`UPDATE recurrence_rules SET end_date = ? WHERE id = ? AND user_id = ?`, value, adjustment.RuleID); err != nil {
			return fmt.Errorf("move rule end %s: %w", adjustment.RuleID, err)
		}
	}
	return nil
}

func (s *sqliteStore) setTransactionClaims(claims []types.TransactionClaimUpdate, accept func(*userTx) error, source string) ([]types.Transaction, error) {
	return s.setTransactionClaimsMarked(claims, accept, true, source)
}

// setTransactionClaimsMarked is setTransactionClaims with control over the
// in-transaction projection dirty mark. The post-sync auto-claim sweep uses
// mark=false when the sync already marked dirty in its own transaction, so
// one sync bumps the projection revision exactly once.
func (s *sqliteStore) setTransactionClaimsMarked(claims []types.TransactionClaimUpdate, accept func(*userTx) error, markDirty bool, source string) ([]types.Transaction, error) {
	if len(claims) == 0 {
		return []types.Transaction{}, nil
	}
	updated := make([]types.Transaction, 0, len(claims))
	err := withRowTx(s.db, func(tx *userTx) error {
		if accept != nil {
			if err := accept(tx); err != nil {
				return err
			}
		}
		for _, item := range claims {
			if err := insertClaimTx(tx, source, item); err != nil {
				return err
			}
		}
		// Claims dirty from projection start inside this transaction: a
		// claim enables a pending row whose own dates can predate the
		// occurrence, and only a stored read would reveal that.
		if !markDirty {
			return nil
		}
		return markProjectionDirtyTx(tx)
	})
	if err != nil {
		return nil, err
	}
	model, err := s.LoadModel()
	if err != nil {
		return nil, err
	}
	byID := make(map[string]types.Transaction, len(model.Transactions))
	for _, transaction := range model.Transactions {
		byID[transaction.ID] = transaction
	}
	for _, item := range claims {
		transaction, ok := byID[item.TransactionID]
		if !ok {
			return nil, store.NotFound(item.TransactionID)
		}
		updated = append(updated, transaction)
	}
	return updated, nil
}

// insertClaimTx upserts one occurrence claim, enabling a claimed pending hold,
// inside an open transaction. It is the one claim-write helper: every path
// that records a new claim (manual claim, owner update, schedule-from-
// transaction, pattern promotion) routes through it, so a pending bank row
// is enabled exactly when it carries a claim.
func insertClaimTx(tx *userTx, source string, item types.TransactionClaimUpdate) error {
	if item.TransactionID == "" {
		return store.InvalidID(item.TransactionID)
	}
	if item.Claim.ScheduleID == "" || item.Claim.OccurrenceDate == "" {
		return fmt.Errorf("%w: transaction claim requires a rule and date", store.ErrPatternToExistingScheduleInvalid)
	}
	return upsertClaimTx(tx, source, item.TransactionID, item.Claim)
}

// upsertClaimTx writes one claim row exactly as carried, enabling a pending
// bank row that now carries it. Unlike insertClaimTx it does not require a
// non-empty rule and date: insertTransaction uses it to restore carried
// claims verbatim (seed import and fresh-row inserts), where the enabled
// side effect still keeps a claimed pending row enabled.
func upsertClaimTx(tx *userTx, source string, transactionID string, claim types.TransactionClaim) error {
	previous, hasPrevious, err := claimOfTx(tx, transactionID)
	if err != nil {
		return err
	}
	lifecycle, err := transactionLifecycleOf(tx, transactionID)
	if err != nil {
		return err
	}
	if lifecycle.source != store.SourceUser && lifecycle.pending {
		// A claimed pending hold stays pending with no fabricated posted
		// time. Enabling alone lets it participate in projections and
		// Safe Spending; the normal same-key settlement fills the real
		// posted time.
		if _, err := tx.Exec(`UPDATE transaction_sim SET enabled = 1 WHERE transaction_id = ? AND user_id = ?`, transactionID); err != nil {
			return fmt.Errorf("enable claim %s: %w", transactionID, err)
		}
	}
	if _, err := tx.Exec(`INSERT INTO transaction_claims (transaction_id, fulfills_rule_id, fulfills_occurrence_date, user_id) VALUES (?, ?, ?, ?)
		ON CONFLICT(user_id, transaction_id) DO UPDATE SET fulfills_rule_id = excluded.fulfills_rule_id, fulfills_occurrence_date = excluded.fulfills_occurrence_date`,
		transactionID, claim.ScheduleID, claim.OccurrenceDate); err != nil {
		return fmt.Errorf("set transaction claim %s: %w", transactionID, err)
	}
	if err := refreshVisibilityForTransactionTx(tx, transactionID); err != nil {
		return err
	}
	// Only a changed claim is a link event: owner writes carry the stored
	// claim verbatim on unrelated edits, and logging those rewrites would
	// bury real manual links under noise.
	if !hasPrevious || previous != claim {
		event := claimChange{
			source:         source,
			action:         "set",
			transactionID:  transactionID,
			scheduleID:     claim.ScheduleID,
			occurrenceDate: string(claim.OccurrenceDate),
		}
		if hasPrevious {
			event.previousScheduleID = previous.ScheduleID
			event.previousOccurrenceDate = string(previous.OccurrenceDate)
		}
		tx.claimEvents = append(tx.claimEvents, event)
		// A newly changed claim may prove the schedule's literal amount
		// wrong; promotion rides this transaction so both commit together.
		if err := maybePromoteClaimedAverageTx(tx, source, claim.ScheduleID); err != nil {
			return err
		}
	}
	return nil
}

// deleteClaimTx releases one transaction's claim, the counterpart of
// insertClaimTx: a pending bank row that loses its claim is disabled, so it
// never executes unclaimed while the bank still reports the hold.
func deleteClaimTx(tx *userTx, source string, transactionID string) error {
	previous, hasPrevious, err := claimOfTx(tx, transactionID)
	if err != nil {
		return err
	}
	lifecycle, err := transactionLifecycleOf(tx, transactionID)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM transaction_claims WHERE transaction_id = ? AND user_id = ?`, transactionID); err != nil {
		return fmt.Errorf("release transaction claim %s: %w", transactionID, err)
	}
	if lifecycle.source != store.SourceUser && lifecycle.pending {
		if _, err := tx.Exec(`UPDATE transaction_sim SET enabled = 0 WHERE transaction_id = ? AND user_id = ?`, transactionID); err != nil {
			return fmt.Errorf("disable released claim %s: %w", transactionID, err)
		}
	}
	if err := refreshVisibilityForTransactionTx(tx, transactionID); err != nil {
		return err
	}
	if hasPrevious {
		tx.claimEvents = append(tx.claimEvents, claimChange{
			source:                 source,
			action:                 "release",
			transactionID:          transactionID,
			previousScheduleID:     previous.ScheduleID,
			previousOccurrenceDate: string(previous.OccurrenceDate),
		})
	}
	return nil
}

// deleteClaimsForRuleTx releases every claim on one rule, disabling each
// pending bank row that carried one.
func deleteClaimsForRuleTx(tx *userTx, source string, ruleID string) error {
	released, err := tx.Query(`SELECT transaction_id, fulfills_occurrence_date FROM transaction_claims WHERE fulfills_rule_id = ? AND user_id = ?`, ruleID)
	if err != nil {
		return fmt.Errorf("find claims for schedule %s: %w", ruleID, err)
	}
	var releasedClaims []claimChange
	for released.Next() {
		var event claimChange
		event.source, event.action = source, "release"
		event.previousScheduleID = ruleID
		if err := released.Scan(&event.transactionID, &event.previousOccurrenceDate); err != nil {
			released.Close()
			return fmt.Errorf("find claims for schedule %s: %w", ruleID, err)
		}
		releasedClaims = append(releasedClaims, event)
	}
	if err := released.Err(); err != nil {
		released.Close()
		return fmt.Errorf("find claims for schedule %s: %w", ruleID, err)
	}
	if err := released.Close(); err != nil {
		return fmt.Errorf("find claims for schedule %s: %w", ruleID, err)
	}
	rows, err := tx.Query(`SELECT c.transaction_id FROM transaction_claims c
		JOIN transactions t ON t.id = c.transaction_id AND t.user_id = c.user_id
		WHERE c.fulfills_rule_id = ? AND t.pending = 1 AND t.source != ? AND c.user_id = ?`, ruleID, store.SourceUser)
	if err != nil {
		return fmt.Errorf("find claims for schedule %s: %w", ruleID, err)
	}
	var pendingIDs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return fmt.Errorf("find claims for schedule %s: %w", ruleID, err)
		}
		pendingIDs = append(pendingIDs, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("find claims for schedule %s: %w", ruleID, err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("find claims for schedule %s: %w", ruleID, err)
	}
	if _, err := tx.Exec(`DELETE FROM transaction_claims WHERE fulfills_rule_id = ? AND user_id = ?`, ruleID); err != nil {
		return fmt.Errorf("release claims for schedule %s: %w", ruleID, err)
	}
	for _, id := range pendingIDs {
		if _, err := tx.Exec(`UPDATE transaction_sim SET enabled = 0 WHERE transaction_id = ? AND user_id = ?`, id); err != nil {
			return fmt.Errorf("disable released claim %s: %w", id, err)
		}
		if err := refreshVisibilityForTransactionTx(tx, id); err != nil {
			return err
		}
	}
	tx.claimEvents = append(tx.claimEvents, releasedClaims...)
	return nil
}

// claimOfTx reads one transaction's claim inside an open transaction.
func claimOfTx(tx *userTx, transactionID string) (types.TransactionClaim, bool, error) {
	if _, err := transactionLifecycleOf(tx, transactionID); err != nil {
		return types.TransactionClaim{}, false, err
	}
	var claim types.TransactionClaim
	err := tx.QueryRow(`SELECT fulfills_rule_id, fulfills_occurrence_date FROM transaction_claims WHERE transaction_id = ? AND user_id = ?`, transactionID).Scan(&claim.ScheduleID, &claim.OccurrenceDate)
	if err == sql.ErrNoRows {
		return types.TransactionClaim{}, false, nil
	}
	if err != nil {
		return types.TransactionClaim{}, false, fmt.Errorf("read transaction claim %s: %w", transactionID, err)
	}
	return claim, true, nil
}

// MergeHoldIntoTransaction merges a hold into its posted charge in one
// transaction: the hold's claim moves to the charge when the charge records
// none, then the hold is deleted through the ordinary delete path (so its
// bank keys stay suppressed on later feeds). When both sides claim
// different occurrences it reports ErrHoldMergeConflict and changes
// nothing; the API gate checks the same condition on its candidate model
// before this runs.
func (s *sqliteStore) MergeHoldIntoTransaction(holdID, postedTransactionID string) error {
	if holdID == postedTransactionID {
		return fmt.Errorf("%w: a hold cannot merge into itself", store.ErrHoldMergeConflict)
	}
	return withRowTx(s.db, func(tx *userTx) error {
		holdClaim, holdClaimed, err := claimOfTx(tx, holdID)
		if err != nil {
			return err
		}
		postedClaim, postedClaimed, err := claimOfTx(tx, postedTransactionID)
		if err != nil {
			return err
		}
		if holdClaimed && postedClaimed && holdClaim != postedClaim {
			return fmt.Errorf("%w: This hold and the posted charge record different occurrences. Release one claim before merging.", store.ErrHoldMergeConflict)
		}
		if holdClaimed && !postedClaimed {
			if err := upsertClaimTx(tx, "merge_hold", postedTransactionID, holdClaim); err != nil {
				return err
			}
		}
		if err := deleteTransactionTx(tx, holdID); err != nil {
			return err
		}
		return markProjectionDirtyTx(tx)
	})
}
