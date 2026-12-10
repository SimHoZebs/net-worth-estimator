package store

import (
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Shared model apply ordering and lifecycle-merge rules. Reviewed-model
// import executes through ApplyImportPlan below; bank sync remerge shares
// the checkpoint merge key (CheckpointMergeKey). Deeper sync wiring stays
// separate by design: sync works at the reconciled-directive level (bank
// keys, facts-compare corrections, suppressed keys, provider-scoped
// checkpoint upserts, in-transaction dirty marking), while import works at
// the document-diff level, so forcing either through the other's shape
// would couple unrelated machinery. What is genuinely shared — phase order,
// lifecycle field survival, checkpoint keying — lives here.
//
// The rules, in order:
//  1. Deletions run children-first: transactions, checkpoints, planned
//     purchases, and evaluations before schedules, and schedules before
//     accounts, so an account removal cannot strand referencing rows.
//  2. Upserts run parents-first: accounts exist before rows that reference
//     them, and schedules exist before transaction claims.
//  3. Document order is restored last with end-anchored moves.
//  4. Server-owned lifecycle fields survive: authorship, settlement state,
//     and execution order stay authoritative and are never overwritten by
//     authored documents.

// ModelImportTarget is the row-write boundary an import apply plan executes
// against. Every handler-local narrow port that performs imports satisfies it;
// SQLite implements it.
type ModelImportTarget interface {
	DeleteTransaction(id string) error
	DeleteCheckpointAt(accountID string, observedAt int64) error
	DeletePlannedPurchase(id string) error
	DeleteEvaluation(instanceID string) error
	UpdateAccount(account types.Account) (types.Account, error)
	CreateAccount(account types.Account) (types.Account, error)
	UpdateSchedule(rule types.Schedule) (types.Schedule, error)
	CreateSchedule(rule types.Schedule) (types.Schedule, error)
	UpdateTransaction(transaction types.Transaction) (types.Transaction, error)
	CreateTransaction(transaction types.Transaction) (types.Transaction, error)
	DeleteSchedule(id string) error
	SaveCheckpoint(checkpoint types.Checkpoint) (types.Checkpoint, error)
	DeleteAccount(id string) error
	UpdatePlannedPurchase(purchase types.PlannedPurchase) (types.PlannedPurchase, error)
	CreatePlannedPurchase(purchase types.PlannedPurchase) (types.PlannedPurchase, error)
	UpdateEvaluation(item EvaluationUpdate) (EvaluationUpdate, error)
	CreateEvaluation(item EvaluationUpdate) (EvaluationUpdate, error)
	MoveAccount(id, beforeID string) error
	MoveTransaction(id, beforeID string) error
	MoveSchedule(id, beforeID string) error
	MovePlannedPurchase(id, beforeID string) error
	MoveEvaluation(evalType, instanceID, beforeID string) error
}

// MergeStoredLifecycle keeps server-owned fields for rows that already exist:
// authorship, settlement state, and execution order on transactions, and
// authorship on checkpoints. Authored documents never overwrite them.
func MergeStoredLifecycle(candidate *types.FinancialModel, current *types.FinancialModel) {
	if current == nil {
		return
	}
	transactions := map[string]types.Transaction{}
	for _, transaction := range current.Transactions {
		transactions[transaction.ID] = transaction
	}
	for index := range candidate.Transactions {
		stored, ok := transactions[candidate.Transactions[index].ID]
		if !ok {
			continue
		}
		candidate.Transactions[index].Source = stored.Source
		candidate.Transactions[index].Pending = stored.Pending
		candidate.Transactions[index].Void = stored.Void
		candidate.Transactions[index].ExecutionOrder = stored.ExecutionOrder
	}
	checkpoints := map[string]types.Checkpoint{}
	for _, checkpoint := range current.Checkpoints {
		checkpoints[importCheckpointKey(checkpoint)] = checkpoint
	}
	for index := range candidate.Checkpoints {
		if stored, ok := checkpoints[importCheckpointKey(candidate.Checkpoints[index])]; ok {
			candidate.Checkpoints[index].Source = stored.Source
		}
	}
}

func importCheckpointKey(checkpoint types.Checkpoint) string {
	return CheckpointMergeKey(checkpoint.AccountID, checkpoint.ObservedAt)
}

// CheckpointMergeKey is the canonical merge key for one owner/sync
// checkpoint row: the account and exact observation instant. Import
// lifecycle-merge and sync remerge share it so a key collision means the
// same row on both sides: several observations per account/day survive, and
// an owner row wins only at its own instant. The NUL separator cannot occur
// in an account ID or a decimal instant.
func CheckpointMergeKey(accountID string, observedAt int64) string {
	return accountID + "\x00" + strconv.FormatInt(observedAt, 10)
}

// ApplyImportPlan reconciles the reviewed document against the stored model
// through a ModelImportTarget. Production executes it inside one store
// transaction (SQLite ImportReviewedModel) with a single dirty bump, so a
// failure anywhere rolls the whole import back; every row was validated
// against the candidate before any write starts.
func ApplyImportPlan(target ModelImportTarget, current *types.FinancialModel, next *types.FinancialModel) error {
	// Deletions run children-first so account removal cannot strand rows.
	for _, transaction := range current.Transactions {
		if !containsImportID(next.Transactions, transaction.ID, func(row types.Transaction) string { return row.ID }) {
			if err := target.DeleteTransaction(transaction.ID); err != nil && !IsNotFound(err) {
				return err
			}
		}
	}
	for _, checkpoint := range current.Checkpoints {
		if !containsImportCheckpoint(next.Checkpoints, checkpoint) {
			if err := target.DeleteCheckpointAt(checkpoint.AccountID, checkpoint.ObservedAt); err != nil && !IsNotFound(err) {
				return err
			}
		}
	}
	for _, purchase := range current.PlannedPurchases {
		if !containsImportID(next.PlannedPurchases, purchase.ID, func(row types.PlannedPurchase) string { return row.ID }) {
			if err := target.DeletePlannedPurchase(purchase.ID); err != nil && !IsNotFound(err) {
				return err
			}
		}
	}
	if err := deleteMissingImportEvaluations(target, current, next); err != nil {
		return err
	}

	// Upserts keep authored fields. Accounts exist before rows that
	// reference them, and schedules before transaction claims.
	for _, account := range next.Accounts {
		if containsImportID(current.Accounts, account.ID, func(row types.Account) string { return row.ID }) {
			if _, err := target.UpdateAccount(account); err != nil {
				return err
			}
		} else if _, err := target.CreateAccount(account); err != nil {
			return err
		}
	}
	for _, schedule := range next.Schedules {
		if containsImportID(current.Schedules, schedule.ID, func(row types.Schedule) string { return row.ID }) {
			if _, err := target.UpdateSchedule(schedule); err != nil {
				return err
			}
		} else if _, err := target.CreateSchedule(schedule); err != nil {
			return err
		}
	}
	for _, transaction := range next.Transactions {
		if containsImportID(current.Transactions, transaction.ID, func(row types.Transaction) string { return row.ID }) {
			if _, err := target.UpdateTransaction(transaction); err != nil {
				return err
			}
		} else if _, err := target.CreateTransaction(transaction); err != nil {
			return err
		}
	}

	// Remove schedules after transaction writes release or move their claims.
	for _, schedule := range current.Schedules {
		if !containsImportID(next.Schedules, schedule.ID, func(row types.Schedule) string { return row.ID }) {
			if err := target.DeleteSchedule(schedule.ID); err != nil && !IsNotFound(err) {
				return err
			}
		}
	}
	// Remove accounts after the rows that reference them are gone.
	for _, account := range current.Accounts {
		if !containsImportID(next.Accounts, account.ID, func(row types.Account) string { return row.ID }) {
			if err := target.DeleteAccount(account.ID); err != nil && !IsNotFound(err) {
				return err
			}
		}
	}
	for _, checkpoint := range next.Checkpoints {
		// A checkpoint byte-identical to the stored sync row stays
		// sync-owned with its available balance, exactly as the seed
		// re-merge leaves it; only a genuinely differing checkpoint is
		// written as an owner row.
		if identicalStoredSyncCheckpoint(current, checkpoint) {
			continue
		}
		if _, err := target.SaveCheckpoint(checkpoint); err != nil {
			return err
		}
	}
	for _, purchase := range next.PlannedPurchases {
		if containsImportID(current.PlannedPurchases, purchase.ID, func(row types.PlannedPurchase) string { return row.ID }) {
			if _, err := target.UpdatePlannedPurchase(purchase); err != nil {
				return err
			}
		} else if _, err := target.CreatePlannedPurchase(purchase); err != nil {
			return err
		}
	}
	if err := upsertImportEvaluations(target, next); err != nil {
		return err
	}

	// Restore the document's ordering.
	accountIDs := make([]string, len(next.Accounts))
	for index, account := range next.Accounts {
		accountIDs[index] = account.ID
	}
	transactionIDs := make([]string, len(next.Transactions))
	for index, transaction := range next.Transactions {
		transactionIDs[index] = transaction.ID
	}
	scheduleIDs := make([]string, len(next.Schedules))
	for index, schedule := range next.Schedules {
		scheduleIDs[index] = schedule.ID
	}
	purchaseIDs := make([]string, len(next.PlannedPurchases))
	for index, purchase := range next.PlannedPurchases {
		purchaseIDs[index] = purchase.ID
	}
	if err := RestoreDocumentOrder(accountIDs, func(id, beforeID string) error { return target.MoveAccount(id, beforeID) }); err != nil {
		return err
	}
	if err := RestoreDocumentOrder(transactionIDs, func(id, beforeID string) error { return target.MoveTransaction(id, beforeID) }); err != nil {
		return err
	}
	if err := RestoreDocumentOrder(scheduleIDs, func(id, beforeID string) error { return target.MoveSchedule(id, beforeID) }); err != nil {
		return err
	}
	if err := RestoreDocumentOrder(purchaseIDs, func(id, beforeID string) error { return target.MovePlannedPurchase(id, beforeID) }); err != nil {
		return err
	}
	// Evaluations restore within each kind's table, mirroring how the rows
	// are stored and upserted above.
	for _, table := range importEvaluationTables(next) {
		evaluationIDs := make([]string, len(table.rows))
		for index, instance := range table.rows {
			evaluationIDs[index] = instance.InstanceID
		}
		kind := table.kind
		if err := RestoreDocumentOrder(evaluationIDs, func(id, beforeID string) error {
			return target.MoveEvaluation(kind, id, beforeID)
		}); err != nil {
			return err
		}
	}
	return nil
}

// CreateImportModel writes a fresh document when no stored model exists.
func CreateImportModel(target ModelImportTarget, next *types.FinancialModel) error {
	for _, account := range next.Accounts {
		if _, err := target.CreateAccount(account); err != nil {
			return err
		}
	}
	for _, checkpoint := range next.Checkpoints {
		if _, err := target.SaveCheckpoint(checkpoint); err != nil {
			return err
		}
	}
	for _, schedule := range next.Schedules {
		if _, err := target.CreateSchedule(schedule); err != nil {
			return err
		}
	}
	for _, transaction := range next.Transactions {
		if _, err := target.CreateTransaction(transaction); err != nil {
			return err
		}
	}
	for _, purchase := range next.PlannedPurchases {
		if _, err := target.CreatePlannedPurchase(purchase); err != nil {
			return err
		}
	}
	return upsertImportEvaluations(target, next)
}

func deleteMissingImportEvaluations(target ModelImportTarget, current, next *types.FinancialModel) error {
	for _, table := range importEvaluationTables(current) {
		for _, instance := range table.rows {
			if !containsImportInstance(importEvaluationTables(next), table.kind, instance.InstanceID) {
				if err := target.DeleteEvaluation(instance.InstanceID); err != nil && !IsNotFound(err) {
					return err
				}
			}
		}
	}
	return nil
}

func upsertImportEvaluations(target ModelImportTarget, next *types.FinancialModel) error {
	for _, table := range importEvaluationTables(next) {
		for _, instance := range table.rows {
			config, err := DecodeEvaluationConfigMap(table.kind, instance.Config)
			if err != nil {
				return fmt.Errorf("%w: evaluation %s config: %w", ErrEvaluationConfigInvalid, instance.InstanceID, err)
			}
			update := EvaluationUpdate{
				Type:       table.kind,
				InstanceID: instance.InstanceID,
				Name:       instance.Name,
				Enabled:    instance.Enabled,
				Config:     config,
			}
			if _, err := target.UpdateEvaluation(update); err != nil {
				if !IsNotFound(err) {
					return err
				}
				if _, err := target.CreateEvaluation(update); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// DecodeEvaluationConfigMap converts one authored evaluation config to the
// store's generic object form through the kind-dispatched parser the write
// path validates with, so malformed configs error identically on write and
// import. Unknown kinds are rejected first; a nil config of a known kind
// stays an empty object.
func DecodeEvaluationConfigMap(kind string, value types.JsonValue) (map[string]any, error) {
	if _, ok := domain.RegisteredEvaluationDefinition(kind); !ok {
		return nil, fmt.Errorf("unknown evaluation type %q", kind)
	}
	if value == nil {
		return map[string]any{}, nil
	}
	if err := domain.ValidateEvaluationConfig(kind, value); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	var config map[string]any
	if err := json.Unmarshal(raw, &config); err != nil {
		return nil, fmt.Errorf("config must be a JSON object")
	}
	return config, nil
}

type importEvaluationTable struct {
	kind string
	rows []types.EvaluationInstance[types.JsonValue]
}

func importEvaluationTables(model *types.FinancialModel) []importEvaluationTable {
	if model == nil {
		return nil
	}
	tables := make([]importEvaluationTable, 0, len(types.EvaluationTypeOrder))
	for _, kind := range types.EvaluationTypeOrder {
		tables = append(tables, importEvaluationTable{kind: kind, rows: model.Evaluations.Rows[kind]})
	}
	return tables
}

func containsImportInstance(tables []importEvaluationTable, kind, instanceID string) bool {
	for _, table := range tables {
		if table.kind != kind {
			continue
		}
		for _, instance := range table.rows {
			if instance.InstanceID == instanceID {
				return true
			}
		}
	}
	return false
}

func containsImportID[T any](rows []T, id string, getID func(T) string) bool {
	for _, row := range rows {
		if getID(row) == id {
			return true
		}
	}
	return false
}

// RestoreDocumentOrder walks the document from the end so each move anchors
// before its successor. The store's move appends when beforeID is empty.
func RestoreDocumentOrder(ids []string, move func(id, beforeID string) error) error {
	for index := len(ids) - 1; index >= 0; index-- {
		beforeID := ""
		if index+1 < len(ids) {
			beforeID = ids[index+1]
		}
		if err := move(ids[index], beforeID); err != nil {
			return err
		}
	}
	return nil
}

// identicalStoredSyncCheckpoint reports whether checkpoint is
// byte-identical (balance and available balance) to the stored sync-owned
// row at the same account/instant, mirroring the seed re-merge rule in
// the SQLite sync path.
func identicalStoredSyncCheckpoint(current *types.FinancialModel, checkpoint types.Checkpoint) bool {
	if current == nil {
		return false
	}
	for _, stored := range current.Checkpoints {
		if stored.AccountID != checkpoint.AccountID || stored.ObservedAt != checkpoint.ObservedAt {
			continue
		}
		return stored.Source != SourceUser && stored.Balance == checkpoint.Balance &&
			equalAvailableBalance(stored.AvailableBalance, checkpoint.AvailableBalance)
	}
	return false
}

func equalAvailableBalance(left, right *float64) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

func containsImportCheckpoint(rows []types.Checkpoint, target types.Checkpoint) bool {
	for _, row := range rows {
		if row.AccountID == target.AccountID && row.ObservedAt == target.ObservedAt {
			return true
		}
	}
	return false
}
