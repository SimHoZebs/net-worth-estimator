package sync

import (
	"context"

	"github.com/simhozebs/net-worth-estimator/backend/internal/api/internal/apierror"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
)

type linkListOutput struct {
	Body struct {
		Links []store.AccountLink `json:"links"`
	} `json:"body"`
}

func (s *handler) listAccountLinks(ctx context.Context, _ *struct{}) (*linkListOutput, error) {
	links, err := s.store.ListAccountLinks()
	if err != nil {
		return nil, apierror.Internal(ctx, err)
	}
	if links == nil {
		links = []store.AccountLink{}
	}
	output := &linkListOutput{}
	output.Body.Links = links
	return output, nil
}
