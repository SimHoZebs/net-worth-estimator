package model

import (
	"context"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/safespending"
	"github.com/simhozebs/net-worth-estimator/backend/internal/spending"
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
// later today); anything else stays unknown. Receipts load only for
// linked transactions, and the spending package decides whether a
// confirmed receipt allocates its items.
func (s *handler) getSpendingReview(_ context.Context, input *spendingReviewInput) (*spendingReviewOutput, error) {
	if input.Anchor != "" && !domain.IsValidIsoDate(input.Anchor) {
		return nil, huma.Error422UnprocessableEntity("anchor must be a YYYY-MM-DD date.")
	}
	cut := time.Now().Unix()
	model, revision, err := s.store.LoadModelWithRevision()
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
		rows = spending.RecordedRows(model, recordedAmounts, categories)
		// Receipt item allocations read only transactions that carry a
		// receipt link; the receipts service derives each view's
		// staleness against its stored transaction.
		if s.receipts != nil {
			receiptLinks, err := s.receipts.ListLinks()
			if err != nil {
				return nil, huma.Error500InternalServerError(err.Error())
			}
			for i := range rows {
				if len(receiptLinks[rows[i].Transaction.ID]) > 0 {
					receiptList, err := s.receipts.List(rows[i].Transaction.ID)
					if err != nil {
						return nil, huma.Error500InternalServerError(err.Error())
					}
					rows[i].Receipts = receiptList
				}
			}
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
