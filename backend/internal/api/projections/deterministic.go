package projections

import (
	"context"
	"fmt"
	"log"
	"net/http"

	"github.com/simhozebs/net-worth-estimator/backend/internal/api/internal/apierror"
	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// resolveModel returns the request model or the stored one.
func (s *handler) resolveModel(requested *types.FinancialModel) (*types.FinancialModel, error) {
	if requested != nil {
		return requested, nil
	}
	model, err := s.store.LoadModel()
	if err != nil {
		return nil, err
	}
	if model == nil {
		return nil, fmt.Errorf("financial model is not initialized")
	}
	return model, nil
}

type projectionRequestBody struct {
	Model     *types.FinancialModel           `json:"model,omitempty"`
	Overrides types.ModelOverrides            `json:"overrides,omitempty"`
	Settings  types.ProjectionRuntimeSettings `json:"settings"`
	// Range selects response rows and transaction events by inclusive ISO dates.
	// At least one bound is required. Other result sections remain unchanged.
	Range *projectionRange `json:"range,omitempty" required:"true"`
}

type deterministicOutput struct {
	Status int `json:"-"`
	Body   struct {
		Result *types.ProjectionResult      `json:"result,omitempty"`
		Issues []types.ModelValidationIssue `json:"issues,omitempty"`
		Error  string                       `json:"error,omitempty"`
	}
}

func (s *handler) projectDeterministic(ctx context.Context, input *struct {
	Body projectionRequestBody
}) (*deterministicOutput, error) {
	if err := validateProjectionRange(input.Body.Range); err != nil {
		return nil, err
	}
	model, err := s.resolveModel(input.Body.Model)
	if err != nil {
		return nil, apierror.Internal(ctx, err)
	}

	// Unified read path: canonical requests assemble from stored slices.
	// Read-only mode skips the saved path entirely (no canonical-state
	// ensure, no publish) and computes inline below, still reading the
	// stored transfer links so confirmed pairs net exactly as the saved
	// build nets them.
	if !s.readOnly && savedProjectionEligible(input.Body.Model, input.Body.Overrides) {
		if _, canonical, err := s.ensureCanonicalState(&input.Body.Settings); err != nil {
			return nil, apierror.Internal(ctx, err)
		} else if canonical {
			if result, served, err := s.readDeterministic(model, &input.Body.Settings); err != nil {
				return nil, apierror.Internal(ctx, err)
			} else if served {
				output := &deterministicOutput{Status: http.StatusOK}
				output.Body.Result = clipProjectionRange(result, input.Body.Range)
				return output, nil
			}
			built, err := s.buildDeterministic(model, &input.Body.Settings)
			if err == nil && built != nil {
				// Serve the computed result the build assembled for
				// storage; do not reread storage for the cold path.
				output := &deterministicOutput{Status: http.StatusOK}
				output.Body.Result = clipProjectionRange(built, input.Body.Range)
				return output, nil
			} else if err == nil {
				// The build found the published payload already
				// satisfied and computed nothing new; read it back.
				if result, served, err := s.readDeterministic(model, &input.Body.Settings); err == nil && served {
					output := &deterministicOutput{Status: http.StatusOK}
					output.Body.Result = clipProjectionRange(result, input.Body.Range)
					return output, nil
				}
			} else {
				log.Printf("deterministic build failed, computing directly: %v", err)
			}
		}
	}

	log.Printf("deterministic compute accounts=%d transactions=%d checkpoints=%d horizon=%d range=%s",
		len(model.Accounts), len(model.Transactions), len(model.Checkpoints),
		input.Body.Settings.HorizonYears, formatProjectionRange(input.Body.Range))

	// The inline path mirrors the saved build's transfer netting for
	// canonical (saved-eligible) requests: the stored links are a read,
	// safe under the kill switch, and this also covers an eligible
	// request whose saved build failed or refused the canonical window
	// and fell through to inline compute. Supplied-model and override
	// requests keep the link-less hypothetical compute.
	var links []domain.TransferLinkPair
	if savedProjectionEligible(input.Body.Model, input.Body.Overrides) {
		storedLinks, linkErr := s.store.ListTransferLinks()
		if linkErr != nil {
			return nil, apierror.Internal(ctx, linkErr)
		}
		links = domain.TransferLinkPairs(storedLinks)
	}
	_, result, err := domain.ProjectCore(model, &input.Body.Settings, input.Body.Overrides, nil, links, true)
	if err == nil && savedProjectionEligible(input.Body.Model, input.Body.Overrides) {
		if iconErr := s.applyStoredFundingIconKinds(result); iconErr != nil {
			output := &deterministicOutput{Status: http.StatusInternalServerError}
			output.Body.Error = iconErr.Error()
			return output, nil
		}
	}
	// huma writes Status verbatim; leaving it zero panics the writer.
	output := &deterministicOutput{Status: http.StatusOK}
	if err != nil {
		output.Body.Error = err.Error()
		if preparationError, ok := err.(*domain.SimulationPreparationError); ok {
			// Validation failures stay HTTP 200: callers read the issue list from the
			// body and surface it as model diagnostics.
			output.Body.Issues = preparationError.Issues
			return output, nil
		}
		output.Status = http.StatusInternalServerError
		return output, nil
	}
	output.Body.Result = clipProjectionRange(result, input.Body.Range)
	return output, nil
}

// savedProjectionEligible is the shared canonical-model gate for stored
// deterministic and stochastic results. Supplied models and overrides compute
// directly from their own inputs and never read or replace saved output.
func savedProjectionEligible(requested *types.FinancialModel, overrides types.ModelOverrides) bool {
	return requested == nil && isEmptyOverrides(overrides)
}

func isEmptyOverrides(overrides types.ModelOverrides) bool {
	return len(overrides.AddedAccounts) == 0 && len(overrides.AddedTransactions) == 0 &&
		len(overrides.AddedRules) == 0 && len(overrides.DisabledAccountIDs) == 0 &&
		len(overrides.DisabledTransactionIDs) == 0 && len(overrides.DisabledScheduleIDs) == 0
}
