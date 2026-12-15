package model

import (
	"context"
	"errors"

	"github.com/danielgtaylor/huma/v2"
	"github.com/simhozebs/net-worth-estimator/backend/internal/api/internal/apierror"
	"github.com/simhozebs/net-worth-estimator/backend/internal/api/internal/modelstate"
	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/simplefin"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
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
	} `json:"body"`
}

// listSettleCandidates answers "which posted charges could this hold
// have become". The matcher runs on the server so the browser never keeps a
// second copy of the settlement policy. Eligibility is the matcher's own
// classification (simplefin.ClassifySettleHold): vanished holds and pending
// holds in profiles that never auto-convert receive ranked candidates;
// pending holds that convert on their own receive an empty list; settled
// and other non-hold rows are rejected. The response carries no revision:
// the browser fences stale pairs with the schedule-list revision it
// already keys on, so a second revision source would only invite skew.
func (s *handler) listSettleCandidates(ctx context.Context, input *struct {
	ID string `path:"id"`
}) (*settleCandidatesOutput, error) {
	bank, err := s.store.LoadBankTransactions()
	if err != nil {
		return nil, apierror.Internal(ctx, err)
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
	if simplefin.ClassifySettleHold(hold.Transaction) == simplefin.SettleHoldNotHold {
		return nil, huma.Error400BadRequest("transaction is not a vanished or pending hold")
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
	return output, nil
}

type mergeHoldBody struct {
	PostedTransactionID string `json:"postedTransactionId"`
}

type mergeHoldOutput struct {
	Body writeResult[types.Transaction] `json:"body"`
}

// mergeHoldConflictMessage is the one rejection an owner can act on: one of
// the two claims must be released before the merge can save.
const mergeHoldConflictMessage = "This hold and the posted charge record different occurrences. Release one claim before merging."

func claimsDiffer(left, right *types.TransactionClaim) bool {
	return left != nil && right != nil && *left != *right
}

// mergePersistError maps the store's merge refusal (a race the candidate
// gate already screens) onto the write contract.
func mergePersistError(ctx context.Context, err error) error {
	if errors.Is(err, store.ErrHoldMergeConflict) {
		return huma.Error422UnprocessableEntity(err.Error())
	}
	return modelstate.WriteError(ctx, err)
}

// mergeRejection reports why a pair cannot merge, or "" when it can. The
// hold must classify as a bank hold (pending or void) under the same
// simplefin classification the settle-candidates route uses — pending
// holds in auto-converting profiles classify as holds too, though they
// serve no candidates, and merging one is safe because the operation does
// not depend on the profile's conversion policy. The charge must be a
// settled bank row: not pending, not void. Candidate membership
// from simplefin.SettleCandidates is deliberately not required: it needs
// bank-row keys and would reject auto-converting pending holds the
// operation can merge soundly.
func mergeRejection(hold, posted *types.Transaction) string {
	if hold == nil || posted == nil {
		return ""
	}
	if simplefin.ClassifySettleHold(*hold) == simplefin.SettleHoldNotHold {
		return "Only a pending or vanished bank hold can merge into its posted charge."
	}
	if posted.Source != store.SourceBankSync || !domain.SettledParticipates(*posted) {
		return "A hold can only merge into its settled posted charge."
	}
	return ""
}

// mergeHold merges a hold into its posted charge in one validated save:
// the candidate moves the hold's claim to the charge when the charge
// records none and removes the hold, and the store repeats the move and
// the delete (with its bank-key suppression) atomically. An ineligible
// pair or competing claims keep both rows in the candidate and the extra
// issues reject the save, so nothing is persisted.
func (s *handler) mergeHold(ctx context.Context, input *struct {
	ID   string        `path:"id"`
	Body mergeHoldBody `json:"body"`
}) (*mergeHoldOutput, error) {
	holdID := input.ID
	postedID := input.Body.PostedTransactionID
	if postedID == "" {
		return nil, huma.Error422UnprocessableEntity("postedTransactionId is required")
	}
	if holdID == postedID {
		return nil, huma.Error422UnprocessableEntity("a hold cannot merge into itself")
	}
	row, issues, saved, revision, err := runRowWriteWithValidatorAndPersistError(ctx, s.store, func(model *types.FinancialModel) {
		var hold, posted *types.Transaction
		for index := range model.Transactions {
			switch model.Transactions[index].ID {
			case holdID:
				hold = &model.Transactions[index]
			case postedID:
				posted = &model.Transactions[index]
			}
		}
		if hold == nil || posted == nil || mergeRejection(hold, posted) != "" || claimsDiffer(hold.Claim, posted.Claim) {
			return
		}
		if hold.Claim != nil && posted.Claim == nil {
			claim := *hold.Claim
			posted.Claim = &claim
		}
		model.Transactions = removeByID(model.Transactions, holdID, transactionID)
	}, func() (types.Transaction, error) {
		if err := s.store.MergeHoldIntoTransaction(holdID, postedID); err != nil {
			return types.Transaction{}, err
		}
		model, err := s.store.LoadModel()
		if err != nil {
			return types.Transaction{}, err
		}
		if model != nil {
			for _, transaction := range model.Transactions {
				if transaction.ID == postedID {
					return transaction, nil
				}
			}
		}
		return types.Transaction{}, store.NotFound(postedID)
	}, func(candidate *types.FinancialModel) []types.ModelValidationIssue {
		issues := domain.ValidateFinanceWriteChange(candidate)
		var hold, posted *types.Transaction
		for index := range candidate.Transactions {
			switch candidate.Transactions[index].ID {
			case holdID:
				hold = &candidate.Transactions[index]
			case postedID:
				posted = &candidate.Transactions[index]
			}
		}
		if message := mergeRejection(hold, posted); message != "" {
			issues = append(issues, types.ModelValidationIssue{
				Severity: types.SeverityError,
				Code:     "transaction.merge.ineligible",
				Message:  message,
				Path:     []any{"transactions", holdID},
			})
		}
		if hold != nil && posted != nil && claimsDiffer(hold.Claim, posted.Claim) {
			issues = append(issues, types.ModelValidationIssue{
				Severity: types.SeverityError,
				Code:     "transaction.merge.claim.conflict",
				Message:  mergeHoldConflictMessage,
				Path:     []any{"transactions", holdID, "claim"},
			})
		}
		return issues
	}, domain.ValidateFinanceModel, mergePersistError, func(model *types.FinancialModel) error {
		var holdFound, postedFound bool
		for _, transaction := range model.Transactions {
			if transaction.ID == holdID {
				holdFound = true
			}
			if transaction.ID == postedID {
				postedFound = true
			}
		}
		if !holdFound || !postedFound {
			return huma.Error404NotFound("transaction not found")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &mergeHoldOutput{Body: writeResult[types.Transaction]{Result: row, Issues: issues, Saved: saved, Revision: revision}}, nil
}
