package analyses

import (
	"context"
	"errors"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/simhozebs/net-worth-estimator/backend/internal/analysis"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

type analysisStatus struct {
	Type            string             `json:"type"`
	Version         string             `json:"version"`
	State           string             `json:"state"`
	CurrentRevision int64              `json:"currentRevision"`
	Run             *types.AnalysisRun `json:"run,omitempty"`
	Changes         *analysisChanges   `json:"changes,omitempty" doc:"Bank facts this Analysis reads anew: changes after its latest succeeded run, through the revision it is reading, will read next, or last read"`
}

// analysisChanges is the bounded change window one Analysis run picks up.
type analysisChanges struct {
	AfterRevision   int64            `json:"afterRevision"`
	ThroughRevision int64            `json:"throughRevision"`
	Total           int              `json:"total" doc:"Every change in the window; items holds at most the newest 100"`
	Items           []analysisChange `json:"items" nullable:"false"`
}

type analysisChange struct {
	TransactionID string `json:"transactionId"`
	Revision      int64  `json:"revision"`
	Kind          string `json:"kind" enum:"added,facts-changed,amount-corrected,pending-flipped,void-flipped,deleted"`
}

// analysisChangeLimit bounds each type's listed changes per status read.
const analysisChangeLimit = 100

type handlerStore interface {
	LoadModel() (*types.FinancialModel, error)
	ListAnalysisRuns() ([]types.AnalysisRun, int64, error)
	ListAnalysisChanges(kind string, throughRevision int64, limit int) (store.AnalysisChangeWindow, error)
	ListAnalysisFindings(types.AnalysisFindingFilter) ([]types.AnalysisFinding, error)
	DismissAnalysisFinding(id string, dismissed bool, actor string) error
	ReviewAnalysisFinding(id string, input types.AnalysisFeedbackInput) (types.AnalysisFeedback, error)
	PreviewPatternToNewSchedule(findingID string) (types.PatternToNewSchedulePreview, error)
	CreatePatternSchedule(findingID, patternKey, merchantKey, actor string, schedule types.Schedule) (types.Schedule, error)
	PreviewPatternToExistingSchedule(findingID, ruleID string) (types.PatternToExistingSchedulePreview, error)
	SetPatternTransactionClaimsAndSchedule(findingID, actor string, claims []types.TransactionClaimUpdate, adjustment types.PatternScheduleAdjustment) ([]types.Transaction, error)
	ConfirmTransferPair(findingID, peerTransactionID, actor string) (types.TransferLink, error)
	RemoveTransferLinkByLeg(transactionID string) (types.TransferLink, error)
	ListTransferLinks() ([]types.TransferLink, error)
	ListStatementAllocations(statementID string) ([]types.StatementAllocation, error)
	GetSafeSpendingSettings() (*types.SafeSpendingSettings, error)
}

type handler struct {
	store    handlerStore
	canWrite func(context.Context) bool
	actor    func(context.Context) string
}

// Register adds passive Analysis reads and explicit review operations.
func Register(api huma.API, st handlerStore, canWrite func(context.Context) bool, actor func(context.Context) string) {
	s := &handler{store: st, canWrite: canWrite, actor: actor}
	huma.Register(api, huma.Operation{OperationID: "list-analyses", Method: "GET", Path: "/v1/analyses", Summary: "Read background analysis status without starting work"}, s.listAnalyses)
	huma.Register(api, huma.Operation{OperationID: "list-analysis-findings", Method: "GET", Path: "/v1/analysis-findings", Summary: "Read saved transaction findings"}, s.listAnalysisFindings)
	huma.Register(api, huma.Operation{OperationID: "dismiss-analysis-finding", Method: "PATCH", Path: "/v1/analysis-findings/{id}", Summary: "Dismiss or restore a transaction finding"}, s.dismissAnalysisFinding)
	huma.Register(api, huma.Operation{OperationID: "review-analysis-finding", Method: "POST", Path: "/v1/analysis-findings/{id}/feedback", Summary: "Confirm or reject a finding and record plan duration"}, s.reviewAnalysisFinding)
	huma.Register(api, huma.Operation{OperationID: "preview-pattern-to-new-schedule", Method: "GET", Path: "/v1/analysis-findings/{id}/pattern-to-new-schedule-preview", Summary: "Preview the schedule a confirmed repeating pattern would create"}, s.previewPatternToNewSchedule)
	huma.Register(api, huma.Operation{OperationID: "create-pattern-to-new-schedule", Method: "POST", Path: "/v1/analysis-findings/{id}/pattern-to-new-schedule", Summary: "Create the approved schedule for a confirmed repeating pattern"}, s.createPatternToNewSchedule)
	huma.Register(api, huma.Operation{OperationID: "preview-pattern-to-existing-schedule", Method: "GET", Path: "/v1/analysis-findings/{id}/pattern-to-existing-schedule-preview", Summary: "Preview adding a confirmed pattern's payments to an existing schedule"}, s.previewPatternToExistingSchedule)
	huma.Register(api, huma.Operation{OperationID: "add-pattern-to-existing-schedule", Method: "POST", Path: "/v1/analysis-findings/{id}/pattern-to-existing-schedule", Summary: "Add a confirmed pattern's payments to an existing schedule"}, s.addPatternToExistingSchedule)
	huma.Register(api, huma.Operation{OperationID: "confirm-transfer-pair", Method: "POST", Path: "/v1/analysis-findings/{id}/transfer-pair", Summary: "Confirm a detector-ranked pair as one transfer"}, s.confirmTransferPair)
	huma.Register(api, huma.Operation{OperationID: "remove-transfer-link", Method: "DELETE", Path: "/v1/transfer-links/by-leg/{transactionId}", Summary: "Remove the active transfer link touching one leg"}, s.removeTransferLink)
	huma.Register(api, huma.Operation{OperationID: "list-transfer-links", Method: "GET", Path: "/v1/transfer-links", Summary: "List confirmed transfer pairs"}, s.listTransferLinks)
}

func (s *handler) listAnalyses(_ context.Context, _ *struct{}) (*struct {
	CacheControl string `header:"Cache-Control"`
	Body         struct {
		Analyses []analysisStatus `json:"analyses"`
	}
}, error) {
	runs, revision, err := s.store.ListAnalysisRuns()
	if err != nil {
		return nil, huma.Error500InternalServerError("Analysis status is temporarily unavailable")
	}
	output := &struct {
		CacheControl string `header:"Cache-Control"`
		Body         struct {
			Analyses []analysisStatus `json:"analyses"`
		}
	}{CacheControl: "private, no-store"}
	output.Body.Analyses = []analysisStatus{}
	for _, definition := range analysis.Definitions() {
		status := analysisStatus{Type: definition.Type(), Version: definition.Version(), State: "idle", CurrentRevision: revision}
		if revision > 0 {
			status.State = "queued"
		}
		for _, run := range runs {
			if run.Type != status.Type {
				continue
			}
			status.Run, status.State = &run, run.State
			if run.InputRevision != revision || !analysis.MatchesVersion(definition, run.Version) || run.State == "superseded" {
				status.State = "queued"
			}
		}
		if through := changeRevision(status); through > 0 {
			window, err := s.store.ListAnalysisChanges(status.Type, through, analysisChangeLimit)
			if err != nil {
				return nil, huma.Error500InternalServerError("Analysis status is temporarily unavailable")
			}
			status.Changes = &analysisChanges{AfterRevision: window.AfterRevision, ThroughRevision: window.ThroughRevision, Total: window.Total, Items: make([]analysisChange, 0, len(window.Facts))}
			for _, fact := range window.Facts {
				status.Changes.Items = append(status.Changes.Items, analysisChange{TransactionID: fact.TransactionID, Revision: fact.Revision, Kind: fact.Kind})
			}
		}
		output.Body.Analyses = append(output.Body.Analyses, status)
	}
	return output, nil
}

// changeRevision names the input revision whose new changes describe what an
// Analysis is doing: the revision a running run reads, the current revision a
// queued type will read next, or the revision its finished run read.
func changeRevision(status analysisStatus) int64 {
	switch {
	case status.State == "idle":
		return 0
	case status.State == "queued" || status.Run == nil:
		return status.CurrentRevision
	default:
		return status.Run.InputRevision
	}
}

type listAnalysisFindingsInput struct {
	TransactionIDs string `query:"transactionIds" maxLength:"7500" doc:"Comma-separated saved transaction UUIDs, at most 200"`
	AccountIDs     string `query:"accountIds" maxLength:"7500" doc:"Comma-separated linked account IDs for account-scoped findings such as card-kind, at most 200"`
	Cursor         string `query:"cursor" maxLength:"100"`
	Limit          int    `query:"limit" default:"50" minimum:"1" maximum:"100"`
}

type analysisFindingsOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         struct {
		Findings   []types.AnalysisFinding `json:"findings"`
		NextCursor string                  `json:"nextCursor"`
	}
}

func (s *handler) listAnalysisFindings(_ context.Context, input *listAnalysisFindingsInput) (*analysisFindingsOutput, error) {
	filter := types.AnalysisFindingFilter{Cursor: input.Cursor, Limit: input.Limit + 1}
	if input.TransactionIDs != "" {
		filter.TransactionIDs = strings.Split(input.TransactionIDs, ",")
		if len(filter.TransactionIDs) > 200 {
			return nil, huma.Error422UnprocessableEntity("At most 200 transaction IDs are allowed")
		}
	}
	if input.AccountIDs != "" {
		filter.AccountIDs = strings.Split(input.AccountIDs, ",")
		if len(filter.AccountIDs) > 200 {
			return nil, huma.Error422UnprocessableEntity("At most 200 account IDs are allowed")
		}
	}
	items, err := s.store.ListAnalysisFindings(filter)
	if err != nil {
		return nil, huma.Error500InternalServerError("Analysis findings are temporarily unavailable")
	}
	output := &analysisFindingsOutput{CacheControl: "private, no-store"}
	if len(items) > input.Limit {
		items = items[:input.Limit]
		output.Body.NextCursor = items[len(items)-1].ID
	}
	definitions := make(map[string]analysis.Definition, len(analysis.Definitions()))
	for _, definition := range analysis.Definitions() {
		definitions[definition.Type()] = definition
	}
	for i := range items {
		if items[i].Status != "active" {
			continue
		}
		if definition, ok := definitions[items[i].AnalysisType]; ok && !analysis.MatchesVersion(definition, items[i].AnalyzerVersion) {
			items[i].Stale = true
		}
	}
	output.Body.Findings = items
	return output, nil
}

func (s *handler) dismissAnalysisFinding(ctx context.Context, input *struct {
	ID   string `path:"id"`
	Body struct {
		Dismissed bool `json:"dismissed"`
	}
}) (*struct {
	Body struct {
		ID        string `json:"id"`
		Dismissed bool   `json:"dismissed"`
	}
}, error) {
	if s.canWrite != nil && !s.canWrite(ctx) {
		return nil, huma.Error403Forbidden("Write permission is required")
	}
	actor := ""
	if s.actor != nil {
		actor = s.actor(ctx)
	}
	if err := s.store.DismissAnalysisFinding(input.ID, input.Body.Dismissed, actor); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, huma.Error404NotFound("Finding not found")
		}
		return nil, huma.Error500InternalServerError("Finding review is temporarily unavailable")
	}
	output := &struct {
		Body struct {
			ID        string `json:"id"`
			Dismissed bool   `json:"dismissed"`
		}
	}{}
	output.Body.ID, output.Body.Dismissed = input.ID, input.Body.Dismissed
	return output, nil
}
