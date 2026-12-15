package model

import (
	"context"

	"github.com/simhozebs/net-worth-estimator/backend/internal/api/internal/apierror"
	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

type financialModelResponse struct {
	Model        *types.FinancialModel        `json:"model"`
	Issues       []types.ModelValidationIssue `json:"issues"`
	Revision     string                       `json:"revision,omitempty"`
	ReceiptLinks map[string][]string          `json:"receiptLinks,omitempty"`
}

type getModelOutput struct {
	Body financialModelResponse
}

func (s *handler) loadStoredModel() (*types.FinancialModel, []types.ModelValidationIssue, string, error) {
	model, revision, err := s.store.LoadModelWithRevision()
	if err != nil {
		return nil, nil, "", err
	}
	if model == nil {
		return nil, []types.ModelValidationIssue{}, revision, nil
	}
	issues := domain.ValidateFinancialModel(model)
	return model, issues, revision, nil
}

func (s *handler) getModel(ctx context.Context, _ *struct{}) (*getModelOutput, error) {
	model, issues, revision, err := s.loadStoredModel()
	if err != nil {
		return nil, apierror.Internal(ctx, err)
	}
	links, err := s.receipts.ListLinks()
	if err != nil {
		return nil, apierror.Internal(ctx, err)
	}
	return &getModelOutput{Body: financialModelResponse{Model: model, Issues: issues, Revision: revision, ReceiptLinks: links}}, nil
}
