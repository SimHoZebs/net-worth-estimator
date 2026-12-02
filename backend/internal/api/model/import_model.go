package model

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/simhozebs/net-worth-estimator/backend/internal/api/internal/modelstate"
	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// importModel replaces the reviewed model. The server owns the diff:
// authored fields come from the document, server-owned lifecycle fields stay
// as stored, and row order follows the document. Every row is validated
// against the resulting candidate before any write starts. Writes are per
// row, so a store failure after the first write leaves the applied prefix;
// callers must reload authoritative state after an error.
type importModelBody struct {
	Model types.FinancialModel `json:"model"`
}

type importModelOutput struct {
	Body struct {
		Issues   []types.ModelValidationIssue `json:"issues"`
		Saved    bool                         `json:"saved"`
		Revision string                       `json:"revision"`
	} `json:"body"`
}

func (s *handler) importModel(_ context.Context, input *struct {
	Body importModelBody `json:"body"`
}) (*importModelOutput, error) {
	current, err := s.store.LoadModel()
	if err != nil {
		return nil, huma.Error500InternalServerError(err.Error())
	}
	candidate := input.Body.Model
	store.MergeStoredLifecycle(&candidate, current)
	if err := rejectLinkedAccountOmission(s.store, current, &candidate); err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}
	issues := domain.ValidateFinancialModel(&candidate)
	for _, issue := range issues {
		if issue.Severity == types.SeverityError {
			output := &importModelOutput{}
			output.Body.Issues = issues
			output.Body.Saved = false
			output.Body.Revision, _ = modelstate.CurrentRevision(s.store)
			return output, nil
		}
	}
	if current != nil {
		if err := rejectSelectedCashEvidenceRemoval(s.store, &candidate); err != nil {
			if errors.Is(err, errCashEvidenceUnavailable) {
				return nil, huma.Error500InternalServerError("Cannot load Safe Spending settings; the model was not changed")
			}
			return nil, huma.Error422UnprocessableEntity(err.Error())
		}
		if err := store.ApplyImportPlan(s.store, current, &candidate); err != nil {
			return nil, huma.Error422UnprocessableEntity(err.Error())
		}
	} else {
		if err := store.CreateImportModel(s.store, &candidate); err != nil {
			return nil, huma.Error422UnprocessableEntity(err.Error())
		}
	}
	revision, revErr := modelstate.CurrentRevision(s.store)
	if revErr != nil {
		return nil, huma.Error500InternalServerError(revErr.Error())
	}
	output := &importModelOutput{}
	output.Body.Issues = issues
	output.Body.Saved = true
	output.Body.Revision = revision
	return output, nil
}

// rejectSelectedCashEvidenceRemoval keeps the Safe Spending invariant: an
// explicitly selected cash account must keep recorded balance evidence. An
// import that drops its last applicable checkpoint is rejected before any row
// is written. A null or empty selection keeps the automatic fallback and is
// unaffected.
var errCashEvidenceUnavailable = errors.New("safe spending settings unavailable")

func rejectSelectedCashEvidenceRemoval(st modelStore, candidate *types.FinancialModel) error {
	settings, err := st.GetSafeSpendingSettings()
	if err != nil {
		return fmt.Errorf("%w: %v", errCashEvidenceUnavailable, err)
	}
	if settings == nil || len(settings.CashAccountIDs) == 0 {
		return nil
	}
	observed := map[string]bool{}
	cut := time.Now().Unix()
	for _, checkpoint := range candidate.Checkpoints {
		if checkpoint.ObservedAt <= cut {
			observed[checkpoint.AccountID] = true
		}
	}
	for _, id := range settings.CashAccountIDs {
		if !observed[id] {
			return fmt.Errorf("import would remove the recorded balance for selected spending account %s", id)
		}
	}
	return nil
}

// rejectLinkedAccountOmission preflights the reviewed document before any row
// write. Linked accounts are synced state even when they currently have no bank
// rows, so replacement must retain them rather than fail halfway through apply.
func rejectLinkedAccountOmission(st modelStore, current, next *types.FinancialModel) error {
	if current == nil {
		return nil
	}
	currentIDs := make(map[string]bool, len(current.Accounts))
	for _, account := range current.Accounts {
		currentIDs[account.ID] = true
	}
	nextIDs := make(map[string]bool, len(next.Accounts))
	for _, account := range next.Accounts {
		nextIDs[account.ID] = true
	}
	links, err := st.ListAccountLinks()
	if err != nil {
		return err
	}
	for _, link := range links {
		if currentIDs[link.ModelAccountID] && !nextIDs[link.ModelAccountID] {
			return fmt.Errorf("linked accounts cannot be omitted from an import")
		}
	}
	return nil
}
