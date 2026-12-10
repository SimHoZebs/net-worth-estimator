package model

import (
	"context"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/safespending"
	"github.com/simhozebs/net-worth-estimator/backend/internal/spending"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

type spendingReviewOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         types.SpendingReview
}

type spendingReviewInput struct {
	Anchor string `query:"anchor" doc:"Period anchor date in YYYY-MM-DD form; defaults to cashAsOf, the current period"`
}

// getSpendingReview reads one anchored spending period plus the
// server-selected received-period activity. It is read-only and
// user-scoped through the store: model, settings, categories, and transfer
// links all load inside the caller's scope. Amounts resolve through the
// Safe Spending evidence cut at the same instant as the summary, returned
// from the same single evidence pass, with a static-descriptor fallback
// for rows the replayed cut does not record (for example a hold dated
// later today); anything else stays unknown.
func (s *handler) getSpendingReview(_ context.Context, input *spendingReviewInput) (*spendingReviewOutput, error) {
	if input.Anchor != "" && !domain.IsValidIsoDate(input.Anchor) {
		return nil, huma.Error422UnprocessableEntity("anchor must be a YYYY-MM-DD date.")
	}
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
	summary, recordedAmounts := safespending.BuildWithRecordedAmounts(model, settings, profile, cut)

	rows := []spending.Row{}
	var accounts []types.Account
	var schedules []types.Schedule
	if model != nil {
		accounts = model.Accounts
		schedules = model.Schedules
		ids := make([]string, 0, len(model.Transactions))
		for _, tx := range model.Transactions {
			ids = append(ids, tx.ID)
		}
		categories, err := s.store.LoadTransactionCategories(ids)
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		for _, tx := range model.Transactions {
			amount, known := recordedAmounts[tx.ID]
			if !known {
				amount, known = staticAmount(tx.Amount)
			}
			if !known {
				amount = 0
			}
			row := spending.Row{
				Transaction: tx,
				Amount:      amount,
				AmountKnown: known,
			}
			if item, ok := categories[tx.ID]; ok {
				row.Category = item.Category
				row.CategorySource = item.Source
			}
			rows = append(rows, row)
		}
	}
	links, err := s.store.ListTransferLinks()
	if err != nil {
		return nil, huma.Error500InternalServerError(err.Error())
	}
	review, err := spending.Build(spending.Input{
		Rows:          rows,
		Accounts:      accounts,
		Schedules:     schedules,
		Summary:       summary,
		TransferLinks: links,
		Anchor:        input.Anchor,
	})
	if err != nil {
		return nil, huma.Error500InternalServerError(err.Error())
	}
	review.Revision = revision
	return &spendingReviewOutput{CacheControl: "private, no-store", Body: review}, nil
}

// staticAmount resolves a descriptor whose inputs are all literals, so a
// recorded row the replayed evidence cut did not reach still prices from
// its own static amount. Provider-backed amounts stay unknown here.
func staticAmount(amount types.TransactionAmountResolution) (float64, bool) {
	for _, binding := range amount.Inputs {
		if binding.Source != types.AmountInputSourceLiteral {
			return 0, false
		}
	}
	value, err := domain.ResolveTransactionAmountDescriptor(amount, &domain.AmountProviderContext{})
	if err != nil {
		return 0, false
	}
	return value, true
}
