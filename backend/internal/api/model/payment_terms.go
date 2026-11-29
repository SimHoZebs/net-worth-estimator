package model

import (
	"context"

	"github.com/danielgtaylor/huma/v2"
	"github.com/simhozebs/net-worth-estimator/backend/internal/api/internal/modelstate"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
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

func (s *handler) listPaymentTerms(_ context.Context, _ *struct{}) (*paymentTermsListOutput, error) {
	model, _, err := s.loadStoredModel()
	if err != nil {
		return nil, huma.Error500InternalServerError(err.Error())
	}
	terms := []types.PaymentTerms{}
	if model != nil {
		terms = append(terms, model.PaymentTerms...)
	}
	revision, err := store.ModelETag(model)
	if err != nil {
		return nil, huma.Error500InternalServerError(err.Error())
	}
	return &paymentTermsListOutput{Body: paymentTermsList{PaymentTerms: terms, Revision: revision}}, nil
}

func (s *handler) savePaymentTerms(_ context.Context, input *paymentTermsInput) (*paymentTermsOutput, error) {
	terms := input.Body.toTerms()
	row, issues, saved, revision, err := runFinanceRowWrite(s, func(model *types.FinancialModel) {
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

func (s *handler) deletePaymentTerms(_ context.Context, input *struct {
	AccountID string `path:"accountId"`
}) (*modelstate.ReorderOutput, error) {
	accountID := input.AccountID
	_, _, _, revision, err := runFinanceRowWrite(s, func(model *types.FinancialModel) {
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
