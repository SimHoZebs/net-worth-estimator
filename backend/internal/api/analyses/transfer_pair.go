package analyses

import (
	"context"
	"errors"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/simhozebs/net-worth-estimator/backend/internal/api/internal/modelstate"
	"github.com/simhozebs/net-worth-estimator/backend/internal/cardstatements"
	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/safespending"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func transferPairError(err error) error {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return huma.Error404NotFound("Finding not found")
	case errors.Is(err, store.ErrTransferLinkInvalid):
		return huma.Error422UnprocessableEntity(err.Error())
	case errors.Is(err, store.ErrAnalysisFeedbackConflict):
		return huma.Error409Conflict("The finding changed. Review it again.")
	default:
		return huma.Error500InternalServerError("The transfer pair could not be saved.")
	}
}

func (s *handler) confirmTransferPair(ctx context.Context, input *struct {
	ID   string `path:"id"`
	Body struct {
		PeerTransactionID string `json:"peerTransactionId" maxLength:"100"`
	}
}) (*struct {
	Body struct {
		Link     types.TransferLink `json:"link"`
		Revision string             `json:"revision"`
	}
}, error) {
	if s.canWrite != nil && !s.canWrite(ctx) {
		return nil, huma.Error403Forbidden("Write permission is required")
	}
	if input.Body.PeerTransactionID == "" {
		return nil, huma.Error422UnprocessableEntity("peerTransactionId is required")
	}
	actor := ""
	if s.actor != nil {
		actor = s.actor(ctx)
	}
	link, err := s.store.ConfirmTransferPair(input.ID, input.Body.PeerTransactionID, actor)
	if err != nil {
		return nil, transferPairError(err)
	}
	stored, err := s.store.LoadModel()
	if err != nil {
		return nil, huma.Error500InternalServerError("The transfer pair could not be saved.")
	}
	revision, err := store.ModelETag(stored)
	if err != nil {
		return nil, huma.Error500InternalServerError("The transfer pair could not be saved.")
	}
	output := &struct {
		Body struct {
			Link     types.TransferLink `json:"link"`
			Revision string             `json:"revision"`
		}
	}{}
	output.Body.Link, output.Body.Revision = link, revision
	return output, nil
}

func (s *handler) removeTransferLink(ctx context.Context, input *struct {
	TransactionID string `path:"transactionId"`
}) (*struct {
	Body struct {
		Revision string `json:"revision"`
	}
}, error) {
	if s.canWrite != nil && !s.canWrite(ctx) {
		return nil, huma.Error403Forbidden("Write permission is required")
	}
	// Removing a confirmed link must not strand a live statement allocation
	// whose card identity came from that link.
	links, err := s.store.ListTransferLinks()
	if err != nil {
		return nil, huma.Error500InternalServerError("The transfer link could not be removed.")
	}
	found := false
	remaining := make([]types.TransferLink, 0, len(links))
	for _, link := range links {
		if link.LegA == input.TransactionID || link.LegB == input.TransactionID {
			found = true
			continue
		}
		remaining = append(remaining, link)
	}
	if !found {
		return nil, huma.Error404NotFound("Transfer link not found")
	}
	model, err := s.store.LoadModel()
	if err != nil {
		return nil, huma.Error500InternalServerError("The transfer link could not be removed.")
	}
	allocations, err := s.store.ListStatementAllocations("")
	if err != nil {
		return nil, huma.Error500InternalServerError("The transfer link could not be removed.")
	}
	settings, err := s.store.GetSafeSpendingSettings()
	if err != nil {
		return nil, huma.Error500InternalServerError("The transfer link could not be removed.")
	}
	cut := time.Now().Unix()
	statements := cardstatements.DeriveStatements(model, settings, safespending.StatementEvidence(model, settings, cut))
	if !domain.ConfirmedAllocationCardsResolvable(model, remaining, allocations, statements) {
		return nil, huma.Error409Conflict("This transfer link still backs a confirmed statement allocation. Dismiss it before removing the link.")
	}
	if _, err := s.store.RemoveTransferLinkByLeg(input.TransactionID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, huma.Error404NotFound("Transfer link not found")
		}
		return nil, huma.Error500InternalServerError("The transfer link could not be removed.")
	}
	stored, err := s.store.LoadModel()
	if err != nil {
		return nil, huma.Error500InternalServerError("The transfer link could not be removed.")
	}
	revision, err := store.ModelETag(stored)
	if err != nil {
		return nil, huma.Error500InternalServerError("The transfer link could not be removed.")
	}
	output := &struct {
		Body struct {
			Revision string `json:"revision"`
		}
	}{}
	output.Body.Revision = revision
	return output, nil
}

func (s *handler) listTransferLinks(_ context.Context, _ *struct{}) (*struct {
	CacheControl string `header:"Cache-Control"`
	Body         struct {
		Links []types.TransferLink `json:"links"`
	}
}, error) {
	links, err := s.store.ListTransferLinks()
	if err != nil {
		return nil, modelstate.WriteError(err)
	}
	output := &struct {
		CacheControl string `header:"Cache-Control"`
		Body         struct {
			Links []types.TransferLink `json:"links"`
		}
	}{CacheControl: "private, no-store"}
	output.Body.Links = links
	return output, nil
}
