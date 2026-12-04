package sqlite

import (
	"errors"
	"fmt"

	"github.com/simhozebs/net-worth-estimator/backend/internal/analysis"
	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// PreviewPatternToExistingSchedule describes how one confirmed recurring pattern would
// claim occurrences of one existing rule. It reads evidence, findings, and
// saved rows only; it never writes.
func (s *sqliteStore) PreviewPatternToExistingSchedule(findingID, ruleID string) (types.PatternToExistingSchedulePreview, error) {
	var preview types.PatternToExistingSchedulePreview
	data, err := s.loadPatternPreviewData(findingID)
	if err != nil {
		return preview, err
	}
	anchor := data.anchor
	occurrenceIDs := data.occurrenceIDs
	model := data.model
	facts := data.facts
	if !analysis.IsSchedulePatternKind(anchor.Kind) {
		return preview, fmt.Errorf("%w: finding is %s", store.ErrPatternToExistingScheduleInvalid, anchor.Kind)
	}
	var rule *types.Schedule
	for i := range model.Schedules {
		if model.Schedules[i].ID == ruleID {
			rule = &model.Schedules[i]
			break
		}
	}
	if rule == nil {
		return preview, fmt.Errorf("%w: rule %s not found", store.ErrPatternToExistingScheduleInvalid, ruleID)
	}
	preview = types.PatternToExistingSchedulePreview{
		PatternPreviewHeader: types.PatternPreviewHeader{
			FindingID:  anchor.ID,
			PatternKey: analysis.RecurringPatternKey(anchor.Kind, anchor.Product, occurrenceIDs),
			Merchant:   anchor.Provider,
			Cadence:    anchor.Product,
			AccountID:  accountOfPattern(model.Transactions, occurrenceIDs),
		},
		ScheduleID:   rule.ID,
		ScheduleName: rule.Name,
		Assignments:  []types.PatternOccurrence{},
	}
	if anchor.Status != "active" {
		preview.Claimable = false
		preview.Reason = "This pattern changed since confirmation. Review it again."
		return preview, nil
	}
	if anchor.Dismissed || (anchor.Review != nil && anchor.Review.Decision == "rejected") {
		preview.Claimable = false
		preview.Reason = "Review this pattern again before linking its payments to a forecast schedule."
		return preview, nil
	}
	result, err := analysis.BuildPatternToExistingSchedule(analysis.PatternToExistingScheduleInput{
		Anchor: anchor, Transactions: model.Transactions, Facts: facts, Rule: *rule, OccurrenceIDs: occurrenceIDs,
	})
	if err != nil {
		preview.Claimable = false
		switch {
		case errors.Is(err, analysis.ErrRuleDisabled):
			preview.Reason = "That forecast rule is disabled. Enable it before adding payments to it."
		case errors.Is(err, analysis.ErrRoutingMismatch):
			preview.Reason = "The recorded payments use different accounts than that forecast rule."
		case errors.Is(err, analysis.ErrScheduleClaimed):
			// Conflict: another enabled transaction already claims this rule.
			// Preview stays non-error; the add endpoint rejects with 409.
			preview.Reason = analysis.ScheduleClaimedReason
			preview.Conflict = true
		case errors.Is(err, analysis.ErrNoScheduleMatch):
			preview.Reason = "That schedule cannot match every recorded payment to a distinct occurrence: " + err.Error()
		case errors.Is(err, analysis.ErrRuleNotFound):
			return preview, fmt.Errorf("%w: %v", store.ErrPatternToExistingScheduleInvalid, err)
		case errors.Is(err, analysis.ErrPatternStale):
			return preview, fmt.Errorf("%w: %v", store.ErrPatternToExistingScheduleConflict, err)
		case errors.Is(err, analysis.ErrPatternIncoherent):
			return preview, fmt.Errorf("%w: %v", store.ErrPatternToExistingScheduleInvalid, err)
		case errors.Is(err, analysis.ErrNotRecurring):
			return preview, fmt.Errorf("%w: %v", store.ErrPatternToExistingScheduleInvalid, err)
		default:
			return preview, fmt.Errorf("%w: %v", store.ErrPatternToExistingScheduleInvalid, err)
		}
		return preview, nil
	}
	preview.Assignments = result.Assignments
	preview.Claimable = true
	preview.ScheduleStartDate = result.StartDate
	preview.ScheduleStartDateMoved = domain.CompareIsoDates(result.StartDate, rule.StartDate) != 0
	preview.ScheduleEndDate = result.EndDate
	preview.ScheduleEndDateMoved = endDateChanged(rule.EndDate, result.EndDate)
	return preview, nil
}

// endDateChanged reports whether linking moves the rule end date.
func endDateChanged(stored *types.IsoDate, adjusted *string) bool {
	if stored == nil || adjusted == nil {
		return stored != nil || adjusted != nil
	}
	return *stored != *adjusted
}

func accountOfPattern(transactions []types.Transaction, ids []string) string {
	for _, transaction := range transactions {
		for _, id := range ids {
			if transaction.ID == id {
				if transaction.SourceAccountID != nil {
					return *transaction.SourceAccountID
				}
				if len(transaction.Destinations) > 0 {
					return transaction.Destinations[0]
				}
				return ""
			}
		}
	}
	return ""
}
