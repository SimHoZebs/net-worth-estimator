package sqlite

import (
	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// autoClaimSweep claims unclaimed transactions that unambiguously record a
// schedule occurrence. It runs after bank sync commits so feed rows pick up
// schedules without a separate review step. The matcher is strict and
// single-winner only; ambiguous rows stay unclaimed for manual review.
// False positives tighten the matcher, never the automatic assignment.
func (s *sqliteStore) autoClaimSweep() error {
	return s.autoClaimSweepMarked(false)
}

// autoClaimSweepMarked runs the sweep after a sync apply. alreadyMarked
// reports that the sync transaction already bumped the projection revision,
// so claims made here must not bump it a second time; when the sync applied
// nothing, the sweep's own mark is the sync's single bump.
func (s *sqliteStore) autoClaimSweepMarked(alreadyMarked bool) error {
	model, err := s.LoadModel()
	if err != nil {
		return err
	}
	if model == nil || len(model.Schedules) == 0 {
		return nil
	}
	promotions, err := s.ListPatternToNewSchedules()
	if err != nil {
		return err
	}
	promotionKeys := make(map[string]string, len(promotions))
	for _, promotion := range promotions {
		promotionKeys[promotion.ScheduleID] = promotion.MerchantKey
	}
	merchantKeys := domain.MerchantKeysForAutoClaim(model.Transactions, promotionKeys)
	updates := domain.FindAutoClaims(model.Transactions, model.Schedules, merchantKeys)
	if len(updates) == 0 {
		return nil
	}
	claims := make([]types.TransactionClaimUpdate, 0, len(updates))
	for _, update := range updates {
		claims = append(claims, types.TransactionClaimUpdate{
			TransactionID: update.TransactionID,
			Claim:         update.Claim,
		})
	}
	_, err = s.setTransactionClaimsMarked(claims, nil, !alreadyMarked, "auto_claim_sweep")
	return err
}
