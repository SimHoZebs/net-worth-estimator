package model

import (
	"context"

	"github.com/simhozebs/net-worth-estimator/backend/internal/api/internal/apierror"
	"github.com/simhozebs/net-worth-estimator/backend/internal/api/internal/modelstate"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

type termsBody struct {
	AccountID      string   `json:"accountId"`
	MinimumFixed   float64  `json:"minimumFixed"`
	MinimumPercent *float64 `json:"minimumPercent,omitempty"`
	DueDay         int      `json:"dueDay"`
}

func (b termsBody) toTerms() types.PaymentTerms {
	return types.PaymentTerms{
		AccountID: b.AccountID, MinimumFixed: b.MinimumFixed,
		MinimumPercent: b.MinimumPercent, DueDay: b.DueDay,
	}
}

type paymentTermsInput struct {
	Body termsBody `json:"body"`
}

type paymentTermsOutput struct {
	Body writeResult[types.PaymentTerms] `json:"body"`
}

// paymentTermsList is the narrow read: current terms and the canonical model
// revision, without accounts, transactions, schedules, or evaluation artifacts.
type paymentTermsList struct {
	PaymentTerms []types.PaymentTerms `json:"paymentTerms"`
	Revision     string               `json:"revision,omitempty"`
}

type paymentTermsListOutput struct {
	Body paymentTermsList
}

func (s *handler) listPaymentTerms(ctx context.Context, _ *struct{}) (*paymentTermsListOutput, error) {
	terms, revision, err := s.store.ListPaymentTerms()
	if err != nil {
		return nil, apierror.Internal(ctx, err)
	}
	if terms == nil {
		terms = []types.PaymentTerms{}
	}
	return &paymentTermsListOutput{Body: paymentTermsList{PaymentTerms: terms, Revision: revision}}, nil
}

func (s *handler) savePaymentTerms(ctx context.Context, input *paymentTermsInput) (*paymentTermsOutput, error) {
	terms := input.Body.toTerms()
	row, issues, saved, revision, err := runFinanceRowWrite(ctx, s, func(model *types.FinancialModel) {
		replaced := false
		for i, existing := range model.PaymentTerms {
			if existing.AccountID == terms.AccountID {
				model.PaymentTerms[i] = terms
				replaced = true
			}
		}
		if !replaced {
			model.PaymentTerms = append(model.PaymentTerms, terms)
		}
	}, func() (types.PaymentTerms, error) {
		return s.store.SavePaymentTerms(terms)
	})
	if err != nil {
		return nil, err
	}
	return &paymentTermsOutput{Body: writeResult[types.PaymentTerms]{Result: row, Issues: issues, Saved: saved, Revision: revision}}, nil
}

func (s *handler) deletePaymentTerms(ctx context.Context, input *struct {
	AccountID string `path:"accountId"`
}) (*modelstate.ReorderOutput, error) {
	accountID := input.AccountID
	_, _, _, revision, err := runFinanceRowWrite(ctx, s, func(model *types.FinancialModel) {
		kept := model.PaymentTerms[:0]
		for _, terms := range model.PaymentTerms {
			if terms.AccountID != accountID {
				kept = append(kept, terms)
			}
		}
		model.PaymentTerms = kept
	}, func() (struct{}, error) {
		return struct{}{}, s.store.DeletePaymentTerms(accountID)
	})
	if err != nil {
		return nil, err
	}
	return &modelstate.ReorderOutput{Body: struct {
		Revision string `json:"revision"`
	}{Revision: revision}}, nil
}
