package sqlite

import (
	"database/sql"
	"fmt"

	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// SetTransactionClaims replaces occurrence claims for the named transactions in one
// transaction. It touches only transaction_claims plus enabling a claimed
// pending hold so concurrent name or amount edits never lose data.
func (s *sqliteStore) SetTransactionClaims(claims []types.TransactionClaimUpdate) ([]types.Transaction, error) {
	return s.setTransactionClaims(claims, nil)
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
			if err := insertClaimTx(tx, item); err != nil {
				return err
			}
		}
		return nil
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
			return nil, NotFound(item.TransactionID)
		}
		updated = append(updated, transaction)
	}
	// Claims dirty from projection start: a claim enables a pending row
	// whose own dates can predate the occurrence, and only a stored read
	// would reveal that. The uniform rule needs no reads.
	if err := s.markDirty(); err != nil {
		return nil, err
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
	if err := tx.QueryRow(`SELECT enabled, start_date, end_date FROM recurrence_rules WHERE id = ? AND user_id = :user_id`, adjustment.RuleID).Scan(&enabled, &startDate, &endDate); err != nil {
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
	// Placeholder order is load-bearing: :user_id binds to the LAST
	// placeholder, so it comes after ? rule id and any NOT IN list.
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
	query += " AND c.user_id = :user_id"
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
		if _, err := tx.Exec(`UPDATE recurrence_rules SET start_date = ? WHERE id = ? AND user_id = :user_id`, *adjustment.StartDate, adjustment.RuleID); err != nil {
			return fmt.Errorf("move rule start %s: %w", adjustment.RuleID, err)
		}
	}
	if adjustment.SetEnd {
		var value any
		if adjustment.EndDate != nil {
			value = *adjustment.EndDate
		}
		if _, err := tx.Exec(`UPDATE recurrence_rules SET end_date = ? WHERE id = ? AND user_id = :user_id`, value, adjustment.RuleID); err != nil {
			return fmt.Errorf("move rule end %s: %w", adjustment.RuleID, err)
		}
	}
	return nil
}

func (s *sqliteStore) setTransactionClaims(claims []types.TransactionClaimUpdate, accept func(*userTx) error) ([]types.Transaction, error) {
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
			if err := insertClaimTx(tx, item); err != nil {
				return err
			}
		}
		return nil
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
			return nil, NotFound(item.TransactionID)
		}
		updated = append(updated, transaction)
	}
	// Claims dirty from projection start: a claim enables a pending row
	// whose own dates can predate the occurrence, and only a stored read
	// would reveal that. The uniform rule needs no reads.
	if err := s.markDirty(); err != nil {
		return nil, err
	}
	return updated, nil
}

// insertClaimTx upserts one occurrence claim, enabling a claimed pending hold,
// inside an open transaction.
func insertClaimTx(tx *userTx, item types.TransactionClaimUpdate) error {
	if item.TransactionID == "" {
		return store.InvalidID(item.TransactionID)
	}
	if item.Claim.ScheduleID == "" || item.Claim.OccurrenceDate == "" {
		return fmt.Errorf("%w: transaction claim requires a rule and date", store.ErrPatternToExistingScheduleInvalid)
	}
	lifecycle, err := transactionLifecycleOf(tx, item.TransactionID)
	if err != nil {
		return err
	}
	if !lifecycle.ownerEditable() {
		return SyncOwned(item.TransactionID)
	}
	claiming := lifecycle.source != SourceUser && lifecycle.pending
	if claiming {
		// A claimed pending hold stays pending with no fabricated posted
		// time. Enabling alone lets it participate in projections and
		// Safe Spending; the normal same-key settlement fills the real
		// posted time.
		if _, err := tx.Exec(`UPDATE transaction_sim SET enabled = 1 WHERE transaction_id = ? AND user_id = :user_id`, item.TransactionID); err != nil {
			return fmt.Errorf("enable claim %s: %w", item.TransactionID, err)
		}
	}
	if _, err := tx.Exec(`INSERT INTO transaction_claims (transaction_id, fulfills_rule_id, fulfills_occurrence_date, user_id) VALUES (?, ?, ?, :user_id)
		ON CONFLICT(user_id, transaction_id) DO UPDATE SET fulfills_rule_id = excluded.fulfills_rule_id, fulfills_occurrence_date = excluded.fulfills_occurrence_date`,
		item.TransactionID, item.Claim.ScheduleID, item.Claim.OccurrenceDate); err != nil {
		return fmt.Errorf("set transaction claim %s: %w", item.TransactionID, err)
	}
	return refreshVisibilityForTransactionTx(tx, item.TransactionID)
}
