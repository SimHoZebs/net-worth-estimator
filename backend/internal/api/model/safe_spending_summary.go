package model

import (
	"context"
	"math"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/simhozebs/net-worth-estimator/backend/internal/safespending"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

type safeSpendingSummaryOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         types.SafeSpendingSummary
}

func (s *handler) getSafeSpendingSummary(_ context.Context, _ *struct{}) (*safeSpendingSummaryOutput, error) {
	cut := time.Now().Unix()
	model, err := s.store.LoadModel()
	if err != nil {
		return nil, huma.Error500InternalServerError(err.Error())
	}
	revision, err := store.ModelETag(model)
	if err != nil {
		return nil, huma.Error500InternalServerError(err.Error())
	}
	settings, err := s.store.GetSafeSpendingSettings()
	if err != nil {
		return nil, huma.Error500InternalServerError(err.Error())
	}
	profile, err := s.store.GetFinancialProfile()
	if err != nil {
		return nil, huma.Error500InternalServerError(err.Error())
	}
	summary := safespending.BuildAtCut(model, settings, profile, cut)
	summary.Revision = revision
	return &safeSpendingSummaryOutput{CacheControl: "private, no-store", Body: summary}, nil
}

// safeSpendingPreviewInput applies one draft purchase without saving it.
type safeSpendingPreviewInput struct {
	Body struct {
		Purchase plannedPurchaseBody `json:"purchase"`
	}
}

// previewSafeSpendingSummary returns the full Safe Spending summary computed
// as if the draft purchase were saved: it replaces the row with the same id,
// or is appended at the end of the queue when the id is new or absent. It is
// read-only and never writes.
func (s *handler) previewSafeSpendingSummary(_ context.Context, input *safeSpendingPreviewInput) (*safeSpendingSummaryOutput, error) {
	cut := time.Now().Unix()
	model, err := s.store.LoadModel()
	if err != nil {
		return nil, huma.Error500InternalServerError(err.Error())
	}
	if model == nil {
		model = &types.FinancialModel{}
	}
	settings, err := s.store.GetSafeSpendingSettings()
	if err != nil {
		return nil, huma.Error500InternalServerError(err.Error())
	}
	profile, err := s.store.GetFinancialProfile()
	if err != nil {
		return nil, huma.Error500InternalServerError(err.Error())
	}
	body := input.Body.Purchase
	// Validation matches the saved row contract.
	if body.SetAsidePerPaycheck != nil {
		sa := *body.SetAsidePerPaycheck
		if math.IsNaN(sa) || math.IsInf(sa, 0) || sa <= 0 || sa > body.Cost {
			return nil, huma.Error422UnprocessableEntity("setAsidePerPaycheck must be null or finite with 0 < setAsidePerPaycheck <= cost.")
		}
	}
	// shallow-copy the model and its purchase slice; never mutate stored state.
	clone := *model
	clone.PlannedPurchases = append([]types.PlannedPurchase{}, model.PlannedPurchases...)
	id := body.ID
	p := types.PlannedPurchase{
		Name: body.Name, FundingAccountID: body.FundingAccountID, Cost: body.Cost,
		EarliestDate: body.EarliestDate, Enabled: body.Enabled, SetAsidePerPaycheck: body.SetAsidePerPaycheck,
	}
	if id != nil {
		p.ID = *id
	}
	replaced := false
	maxPriority := -1
	for _, existing := range clone.PlannedPurchases {
		if existing.Priority > maxPriority {
			maxPriority = existing.Priority
		}
	}
	if p.ID != "" {
		for i := range clone.PlannedPurchases {
			if clone.PlannedPurchases[i].ID == p.ID {
				if body.Priority != nil {
					p.Priority = *body.Priority
				} else {
					p.Priority = clone.PlannedPurchases[i].Priority
				}
				clone.PlannedPurchases[i] = p
				replaced = true
				break
			}
		}
	}
	if !replaced {
		// appended at the end of the queue.
		p.Priority = maxPriority + 1
		clone.PlannedPurchases = append(clone.PlannedPurchases, p)
	}
	revision, err := store.ModelETag(model)
	if err != nil {
		return nil, huma.Error500InternalServerError(err.Error())
	}
	summary := safespending.BuildAtCut(&clone, settings, profile, cut)
	summary.Revision = revision
	return &safeSpendingSummaryOutput{CacheControl: "private, no-store", Body: summary}, nil
}
