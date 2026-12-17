package sqlite

import (
	"fmt"

	"github.com/google/uuid"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// ImportReviewedModel executes the reviewed-document diff in one
// transaction: the plan runs against a transaction-bound target built
// from the same tx-scoped row helpers the public row writers use, then
// the model-present mark and a single projection dirty bump ride the
// same transaction. Any failure rolls the whole import back, leaving
// the stored model and projection revision unchanged. Merge semantics
// are exactly store.ApplyImportPlan's (lifecycle fields were merged by
// the caller), so this differs from the seed ImportModel wholesale
// replace only in transaction shape, never in outcome.
func (s *sqliteStore) ImportReviewedModel(current, next *types.FinancialModel) error {
	if next == nil {
		return fmt.Errorf("import model is required")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("reviewed import begin: %w", err)
	}
	defer tx.Rollback()
	target := &reviewedImportTarget{tx: tx, claimed: claimedComponents(next)}
	if current != nil {
		err = store.ApplyImportPlan(target, current, next)
	} else {
		err = store.CreateImportModel(target, next)
	}
	if err != nil {
		return err
	}
	if err := markModelPresent(tx); err != nil {
		return err
	}
	if err := markProjectionDirtyTx(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("reviewed import commit: %w", err)
	}
	logClaimChanges(tx.claimEvents)
	return nil
}

// claimedComponents is the set of account IDs a grouped display in the
// candidate model lists as components, mirroring replaceModel. Computed
// from the candidate up front so component handling does not depend on
// account write order within the import (for example converting an
// existing account into a grouped principal whose interest account is
// written first).
func claimedComponents(model *types.FinancialModel) map[string]bool {
	claimed := map[string]bool{}
	if model == nil {
		return claimed
	}
	for _, account := range model.Accounts {
		if account.Display != nil && len(account.Display.Components) == 2 {
			for _, c := range account.Display.Components {
				claimed[c.AccountID] = true
			}
		}
	}
	return claimed
}

// reviewedImportTarget binds store.ModelImportTarget to one open
// transaction. Its methods mirror the public row writers' validation
// and ID generation but never open a transaction and never mark the
// projection dirty per row; the import transaction bumps dirty once.
// claimed holds the candidate model's grouped-display components: they
// carry no display row of their own, so neither create nor update may
// synthesize a passthrough display for them.
type reviewedImportTarget struct {
	tx      *userTx
	claimed map[string]bool
}

var _ store.ModelImportTarget = (*reviewedImportTarget)(nil)

func (t *reviewedImportTarget) DeleteTransaction(id string) error {
	return deleteTransactionTx(t.tx, id)
}

func (t *reviewedImportTarget) DeleteCheckpointAt(accountID string, observedAt int64) error {
	return deleteCheckpoints(t.tx, accountID, observedAt)
}

func (t *reviewedImportTarget) DeletePlannedPurchase(id string) error {
	return deletePlannedPurchaseTx(t.tx, id)
}

func (t *reviewedImportTarget) DeleteEvaluation(instanceID string) error {
	return deleteEvaluationTx(t.tx, instanceID)
}

func (t *reviewedImportTarget) UpdateAccount(account types.Account) (types.Account, error) {
	account.DisplayBasis = types.NormalizeDisplayBasis(account.DisplayBasis)
	if account.Display == nil && t.claimed[account.ID] {
		// A claimed component carries no display row of its own. Update
		// the row and delete any stale display (for example a passthrough
		// synthesized by an older import) instead of synthesizing one.
		if err := updateAccountTx(t.tx, &account); err != nil {
			return types.Account{}, err
		}
		if err := saveAccountDisplay(t.tx, account); err != nil {
			return types.Account{}, err
		}
		return account, nil
	}
	if err := updateAccountWithDisplayTx(t.tx, account); err != nil {
		return types.Account{}, err
	}
	if account.Display == nil {
		account.Display = types.PassthroughDisplay(account.ID, account.Name)
	}
	return account, nil
}

func (t *reviewedImportTarget) CreateAccount(account types.Account) (types.Account, error) {
	if account.ID == "" {
		id, err := newRowID()
		if err != nil {
			return types.Account{}, err
		}
		account.ID = id
	}
	account.DisplayBasis = types.NormalizeDisplayBasis(account.DisplayBasis)
	claimed := account.Display == nil && t.claimed[account.ID]
	if account.Display == nil && !claimed {
		account.Display = types.PassthroughDisplay(account.ID, account.Name)
	}
	if err := createAccountTx(t.tx, account); err != nil {
		return types.Account{}, err
	}
	if claimed {
		// createAccountTx synthesizes a passthrough display for a nil
		// display; a claimed component must store no display row.
		if err := saveAccountDisplay(t.tx, types.Account{ID: account.ID}); err != nil {
			return types.Account{}, err
		}
	}
	return account, nil
}

func (t *reviewedImportTarget) UpdateSchedule(rule types.Schedule) (types.Schedule, error) {
	if err := replaceRuleTx(t.tx, &rule); err != nil {
		return types.Schedule{}, err
	}
	return rule, nil
}

func (t *reviewedImportTarget) CreateSchedule(rule types.Schedule) (types.Schedule, error) {
	if rule.ID == "" {
		id, err := newRowID()
		if err != nil {
			return types.Schedule{}, err
		}
		rule.ID = id
	}
	if err := createScheduleTx(t.tx, rule); err != nil {
		return types.Schedule{}, err
	}
	return rule, nil
}

func (t *reviewedImportTarget) UpdateTransaction(transaction types.Transaction) (types.Transaction, error) {
	if err := updateTransactionTx(t.tx, &transaction, "model_import"); err != nil {
		return types.Transaction{}, err
	}
	return transaction, nil
}

func (t *reviewedImportTarget) CreateTransaction(transaction types.Transaction) (types.Transaction, error) {
	if transaction.ID == "" {
		id, err := newRowID()
		if err != nil {
			return types.Transaction{}, err
		}
		transaction.ID = id
	}
	parsed, err := uuid.Parse(transaction.ID)
	if err != nil || parsed.String() != transaction.ID {
		return types.Transaction{}, store.InvalidID(transaction.ID)
	}
	transaction.Source, transaction.Pending, transaction.ExecutionOrder = store.SourceUser, false, 0
	transaction.Void = false
	if err := createTransactionTx(t.tx, &transaction, "model_import"); err != nil {
		return types.Transaction{}, err
	}
	return transaction, nil
}

func (t *reviewedImportTarget) DeleteSchedule(id string) error {
	return deleteRuleTx(t.tx, "model_import", id)
}

func (t *reviewedImportTarget) SaveCheckpoint(checkpoint types.Checkpoint) (types.Checkpoint, error) {
	checkpoint.Source = store.SourceUser
	if err := upsertCheckpointTx(t.tx, checkpoint); err != nil {
		return types.Checkpoint{}, err
	}
	return checkpoint, nil
}

func (t *reviewedImportTarget) DeleteAccount(id string) error {
	return deleteAccountTx(t.tx, id, false)
}

func (t *reviewedImportTarget) UpdatePlannedPurchase(purchase types.PlannedPurchase) (types.PlannedPurchase, error) {
	if err := updatePlannedPurchaseTx(t.tx, purchase); err != nil {
		return types.PlannedPurchase{}, err
	}
	return purchase, nil
}

func (t *reviewedImportTarget) CreatePlannedPurchase(purchase types.PlannedPurchase) (types.PlannedPurchase, error) {
	if purchase.ID == "" {
		id, err := newRowID()
		if err != nil {
			return types.PlannedPurchase{}, err
		}
		purchase.ID = id
	}
	if id, err := uuid.Parse(purchase.ID); err != nil || id.String() != purchase.ID {
		return types.PlannedPurchase{}, store.InvalidID(purchase.ID)
	}
	if err := createPlannedPurchaseTx(t.tx, purchase); err != nil {
		return types.PlannedPurchase{}, err
	}
	return purchase, nil
}

func (t *reviewedImportTarget) UpdateEvaluation(item store.EvaluationUpdate) (store.EvaluationUpdate, error) {
	if item.Config == nil {
		item.Config = map[string]any{}
	}
	if err := updateEvaluationTx(t.tx, item); err != nil {
		return store.EvaluationUpdate{}, err
	}
	return item, nil
}

func (t *reviewedImportTarget) CreateEvaluation(item store.EvaluationUpdate) (store.EvaluationUpdate, error) {
	if !validEvaluationType(item.Type) {
		return store.EvaluationUpdate{}, fmt.Errorf("unknown evaluation type %q", item.Type)
	}
	if item.InstanceID == "" {
		id, err := newRowID()
		if err != nil {
			return store.EvaluationUpdate{}, err
		}
		item.InstanceID = id
	}
	if item.Config == nil {
		item.Config = map[string]any{}
	}
	if err := createEvaluationTx(t.tx, item); err != nil {
		return store.EvaluationUpdate{}, err
	}
	return item, nil
}

func (t *reviewedImportTarget) MoveAccount(id, beforeID string) error {
	return moveRow(t.tx, RowAccount, "", id, beforeID)
}

func (t *reviewedImportTarget) MoveTransaction(id, beforeID string) error {
	return moveRow(t.tx, RowTransaction, "", id, beforeID)
}

func (t *reviewedImportTarget) MoveSchedule(id, beforeID string) error {
	return moveRow(t.tx, RowRule, "", id, beforeID)
}

func (t *reviewedImportTarget) MovePlannedPurchase(id, beforeID string) error {
	return movePlannedPurchaseTx(t.tx, id, beforeID)
}

func (t *reviewedImportTarget) MoveEvaluation(evalType, instanceID, beforeID string) error {
	if !validEvaluationType(evalType) {
		return fmt.Errorf("unknown evaluation type %q", evalType)
	}
	return moveRow(t.tx, RowEvaluation, evalType, instanceID, beforeID)
}
