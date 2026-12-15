package projections

import (
	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// applyFundingIconKinds re-derives every funding-gap ledger entry's icon
// kind from the stored category assignments, falling back to the served
// flow. Category changes never move the model revision or invalidate the
// stored projection, so the kind is applied at serve time (and before a
// build is stored) instead of only when the evidence is first built.
func applyFundingIconKinds(result *types.ProjectionResult, categories map[string]types.TransactionCategory) {
	if result == nil {
		return
	}
	for eventIndex := range result.TransactionEvents {
		gap := result.TransactionEvents[eventIndex].FundingGap
		if gap == nil {
			continue
		}
		for entryIndex := range gap.Entries {
			entry := &gap.Entries[entryIndex]
			entry.IconKind = domain.FundingLedgerIconKind(categories[entry.TransactionID].Category, entry.Flow)
		}
	}
}

// applyStoredFundingIconKinds loads the category assignments for the
// ledger entries in result and applies their icon kinds.
func (s *handler) applyStoredFundingIconKinds(result *types.ProjectionResult) error {
	if result == nil {
		return nil
	}
	seen := map[string]bool{}
	var ids []string
	for _, event := range result.TransactionEvents {
		if event.FundingGap == nil {
			continue
		}
		for _, entry := range event.FundingGap.Entries {
			if !seen[entry.TransactionID] {
				seen[entry.TransactionID] = true
				ids = append(ids, entry.TransactionID)
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	categories, err := s.store.LoadTransactionCategories(ids)
	if err != nil {
		return err
	}
	applyFundingIconKinds(result, categories)
	return nil
}
