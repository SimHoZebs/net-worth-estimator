package model

import (
	"context"

	"github.com/danielgtaylor/huma/v2"
	"github.com/simhozebs/net-worth-estimator/backend/internal/simplefin"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
)

type settleCandidateRow struct {
	TransactionID       string  `json:"transactionId"`
	Name                string  `json:"name"`
	Amount              float64 `json:"amount"`
	Date                string  `json:"date"`
	ClaimScheduleID     *string `json:"claimScheduleId,omitempty"`
	ClaimOccurrenceDate *string `json:"claimOccurrenceDate,omitempty"`
}

type settleCandidatesOutput struct {
	Body struct {
		TransactionID string               `json:"transactionId"`
		Candidates    []settleCandidateRow `json:"candidates"`
		Revision      string               `json:"revision"`
	} `json:"body"`
}

// listSettleCandidates answers "which posted charges could this hold
// have become". The matcher runs on the server so the browser never keeps a
// second copy of the settlement policy. Vanished holds and pending holds in
// profiles that never auto-convert receive ranked candidates; pending holds
// that convert on their own receive an empty list.
func (s *handler) listSettleCandidates(_ context.Context, input *struct {
	ID string `path:"id"`
}) (*settleCandidatesOutput, error) {
	bank, err := s.store.LoadBankTransactions()
	if err != nil {
		return nil, huma.Error500InternalServerError(err.Error())
	}
	var hold *store.BankRow
	for index := range bank {
		if bank[index].Transaction.ID == input.ID {
			hold = &bank[index]
			break
		}
	}
	if hold == nil {
		return nil, huma.Error404NotFound("transaction not found")
	}
	pendingHold := hold.Transaction.Pending && !hold.Transaction.Void
	if !simplefin.SettleHoldEligible(hold.Transaction) && !pendingHold {
		return nil, huma.Error400BadRequest("transaction is not a vanished or pending hold")
	}
	model, err := s.store.LoadModel()
	if err != nil {
		return nil, huma.Error500InternalServerError(err.Error())
	}
	revision, err := store.ModelETag(model)
	if err != nil {
		return nil, huma.Error500InternalServerError(err.Error())
	}
	candidates := simplefin.SettleCandidates(*hold, bank)
	rows := make([]settleCandidateRow, 0, len(candidates))
	for _, candidate := range candidates {
		row := settleCandidateRow{
			TransactionID: candidate.Transaction.ID,
			Name:          candidate.Transaction.Name,
			Amount:        float64(candidate.Cents) / 100,
			Date:          simplefin.SettleCandidateDate(candidate),
		}
		if candidate.Transaction.Claim != nil {
			ruleID := candidate.Transaction.Claim.ScheduleID
			occurrenceDate := candidate.Transaction.Claim.OccurrenceDate
			row.ClaimScheduleID = &ruleID
			row.ClaimOccurrenceDate = &occurrenceDate
		}
		rows = append(rows, row)
	}
	output := &settleCandidatesOutput{}
	output.Body.TransactionID = input.ID
	output.Body.Candidates = rows
	output.Body.Revision = revision
	return output, nil
}
