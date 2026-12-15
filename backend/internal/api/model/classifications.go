package model

import (
	"context"
	"errors"

	"github.com/danielgtaylor/huma/v2"
	"github.com/simhozebs/net-worth-estimator/backend/internal/api/internal/apierror"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Account classification notices: sync provisioning classified some
// accounts as credit cards automatically. The Inbox shows the active,
// non-dismissed ones grouped by sync batch; the owner can dismiss a notice
// or revert the classification, which hands kind provenance to the owner.

type classificationNoticesOutput struct {
	Body struct {
		Batches []types.AccountClassificationNoticeBatch `json:"batches"`
	} `json:"body"`
}

func (s *handler) listAccountClassificationNotices(ctx context.Context, _ *struct{}) (*classificationNoticesOutput, error) {
	batches, err := s.store.ListAccountClassificationNotices()
	if err != nil {
		return nil, apierror.Internal(ctx, err)
	}
	if batches == nil {
		batches = []types.AccountClassificationNoticeBatch{}
	}
	output := &classificationNoticesOutput{}
	output.Body.Batches = batches
	return output, nil
}

type classificationOutput struct {
	Body struct {
		Classification types.AccountClassification `json:"classification"`
	} `json:"body"`
}

func classificationError(ctx context.Context, err error) error {
	switch {
	case store.IsNotFound(err):
		return huma.Error404NotFound("account classification not found")
	case errors.Is(err, store.ErrAccountClassificationConflict):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, store.ErrAccountClassificationInvalid):
		return huma.Error422UnprocessableEntity(err.Error())
	default:
		return apierror.Internal(ctx, err)
	}
}

func (s *handler) dismissAccountClassification(ctx context.Context, input *struct {
	ID string `path:"id"`
}) (*classificationOutput, error) {
	c, err := s.store.DismissAccountClassification(input.ID)
	if err != nil {
		return nil, classificationError(ctx, err)
	}
	output := &classificationOutput{}
	output.Body.Classification = c
	return output, nil
}

type classificationBatchDismissOutput struct {
	Body struct {
		SyncBatchID string                        `json:"syncBatchId"`
		Dismissed   []types.AccountClassification `json:"dismissed"`
	} `json:"body"`
}

func (s *handler) dismissAccountClassificationBatch(ctx context.Context, input *struct {
	SyncBatchID string `path:"syncBatchId"`
}) (*classificationBatchDismissOutput, error) {
	dismissed, err := s.store.DismissAccountClassificationBatch(input.SyncBatchID)
	if err != nil {
		return nil, classificationError(ctx, err)
	}
	if dismissed == nil {
		dismissed = []types.AccountClassification{}
	}
	output := &classificationBatchDismissOutput{}
	output.Body.SyncBatchID = input.SyncBatchID
	output.Body.Dismissed = dismissed
	return output, nil
}

func (s *handler) revertAccountClassification(ctx context.Context, input *struct {
	ID string `path:"id"`
}) (*classificationOutput, error) {
	// Leaving a card for a non-card kind carries the same live-allocation
	// guard as the account editor: confirmed statement allocations must
	// be dismissed first. The guard reads derived-statement evidence this
	// handler owns; the store revert below re-checks the outcome state.
	classification, err := s.store.GetAccountClassification(input.ID)
	if err != nil {
		return nil, classificationError(ctx, err)
	}
	target := types.AccountKindCash
	if classification.FromKind != nil {
		target = *classification.FromKind
	}
	if target != types.AccountKindCreditCard {
		live, err := s.cardHasLiveAllocations(classification.AccountID)
		if err != nil {
			return nil, apierror.Internal(ctx, err)
		}
		if live {
			return nil, huma.Error409Conflict("This card still has confirmed statement allocations. Dismiss them before changing its account kind.")
		}
	}
	c, err := s.store.RevertAccountClassification(input.ID, s.actorFrom(ctx))
	if err != nil {
		return nil, classificationError(ctx, err)
	}
	output := &classificationOutput{}
	output.Body.Classification = c
	return output, nil
}
