package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

type queryer interface {
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

func deleteModelRows(tx *userTx) error {
	if _, err := tx.Exec(`DELETE FROM planned_purchases WHERE user_id = ?`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM accounts WHERE user_id = ?`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM checkpoint_available_balances WHERE user_id = ?`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM checkpoints WHERE user_id = ?`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM statement_allocation_events WHERE user_id = ?`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM statement_allocations WHERE user_id = ?`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM transactions WHERE user_id = ?`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM recurrence_rules WHERE user_id = ?`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM evaluations WHERE user_id = ?`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM payment_terms WHERE user_id = ?`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM pinned_evaluations WHERE user_id = ?`); err != nil {
		return err
	}
	// Model replacement invalidates explicit consent for the replaced rows:
	// post-import IDs are new rows, and old grants must not attach to them.
	if err := clearSharingForUser(tx); err != nil {
		return err
	}
	return nil
}

func clearModel(tx *userTx) error {
	if _, err := tx.Exec(`DELETE FROM account_classifications WHERE user_id = ?`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM analysis_findings WHERE user_id = ?`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM analysis_runs WHERE user_id = ?`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM analysis_promotions WHERE user_id = ?`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM analysis_transfer_link_members WHERE user_id = ?`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM analysis_transfer_links WHERE user_id = ?`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM safe_spending_settings WHERE user_id = ?`); err != nil {
		return err
	}
	if err := deleteModelRows(tx); err != nil {
		return err
	}
	// Clearing the model drops every fact (cascading through the dirty
	// tombstones just written), so wipe the incremental state too: an empty
	// model rebuilds every stream from scratch.
	if _, err := tx.Exec(`DELETE FROM analysis_payment_streams WHERE user_id = ?`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM analysis_fact_dirty WHERE user_id = ?`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM entity_ids WHERE user_id = ?`); err != nil {
		return fmt.Errorf("clear entity ids: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM account_links WHERE user_id = ?`); err != nil {
		return fmt.Errorf("clear account links: %w", err)
	}
	if _, err := tx.Exec(`UPDATE sync_state SET last_sync_at = '' WHERE user_id = ?`); err != nil {
		return fmt.Errorf("clear sync state: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM sync_credentials WHERE user_id = ?`); err != nil {
		return fmt.Errorf("clear sync credentials: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM gmail_credentials WHERE user_id = ?`); err != nil {
		return fmt.Errorf("clear gmail credentials: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM email_receipts WHERE user_id = ?`); err != nil {
		return fmt.Errorf("clear email receipts: %w", err)
	}
	if err := purgeProjectionArtifactsTx(tx); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM projection_states WHERE user_id = ?`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM provider_connections WHERE user_id = ?`); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE model_metadata SET source_path = '', document_present = 0 WHERE id = 1 AND user_id = ?`); err != nil {
		return fmt.Errorf("clear model metadata: %w", err)
	}
	return nil
}

// replaceModel is the seed/import path: it wholesale replaces owner
// rows while preserving sync-owned rows. Runtime writes use row CRUD.
func replaceModel(tx *userTx, model *types.FinancialModel) error {
	restoreAnalysis, err := preserveAnalysisEvidence(tx)
	if err != nil {
		return err
	}
	// Invariant: bank lines survive your saves. Sync-owned rows are managed
	// only by the sync, never by seed payloads: snapshot them, ignore
	// incoming copies of those identities, then re-merge. Incoming
	// owner checkpoints win key collisions, so owners always keep an override
	// path. Accounts referenced only by sync rows are preserved so history
	// never orphans.
	syncedCheckpoints, err := loadSyncedCheckpoints(tx)
	if err != nil {
		return err
	}
	syncedTransactions, err := loadSyncedTransactions(tx)
	if err != nil {
		return err
	}
	// Receipts can attach to settled bank rows, so evidence for preserved
	// rows is snapshotted here and restored after the re-merge; row
	// deletion would otherwise cascade to it.
	bankReceipts, err := loadReceiptsForTransactions(tx, bankTransactionIDs(syncedTransactions))
	if err != nil {
		return err
	}
	syncKeys, err := loadTransactionSyncKeys(tx)
	if err != nil {
		return err
	}
	storedModel, err := loadModel(tx)
	if err != nil {
		return err
	}
	accounts := append([]types.Account(nil), model.Accounts...)
	accountIDs := make(map[string]struct{}, len(accounts))
	for _, account := range accounts {
		accountIDs[account.ID] = struct{}{}
	}
	storedByID := make(map[string]types.Account, len(accounts))
	if storedModel != nil {
		for _, account := range storedModel.Accounts {
			if _, ok := storedByID[account.ID]; !ok {
				storedByID[account.ID] = account
			}
		}
	}
	// Preserved accounts are stored rows kept only because synced rows
	// still reference them; their stored provenance is restored after
	// creation below (creation helpers force owner provenance, which is
	// right for document accounts but must not rewrite preserved rows).
	preservedIDs := map[string]struct{}{}
	preserveAccount := func(id string) {
		if _, ok := accountIDs[id]; ok || storedModel == nil {
			return
		}
		if account, ok := storedByID[id]; ok {
			accounts = append(accounts, account)
			accountIDs[id] = struct{}{}
			preservedIDs[id] = struct{}{}
		}
	}
	for _, checkpoint := range syncedCheckpoints {
		preserveAccount(checkpoint.AccountID)
	}
	for _, transaction := range syncedTransactions {
		if transaction.SourceAccountID != nil {
			preserveAccount(*transaction.SourceAccountID)
		}
		for _, destinationID := range transaction.Destinations {
			preserveAccount(destinationID)
		}
	}
	if err := deleteModelRows(tx); err != nil {
		return err
	}
	// The row creates below claim IDs in entity_ids like the reviewed
	// import helpers do; clear the stale claims of the deleted rows
	// first (ImportModel re-derives the registry from the tables later in
	// the same transaction, before commit, so nothing is lost).
	if _, err := tx.Exec(`DELETE FROM entity_ids WHERE user_id = ?`); err != nil {
		return fmt.Errorf("clear entity ids: %w", err)
	}
	// Model replacement re-keys owner rows, so cached stream membership
	// cannot survive: force a full rebuild on the next worker pass.
	if _, err := tx.Exec(`DELETE FROM analysis_payment_streams WHERE user_id = ?`); err != nil {
		return err
	}

	// Accounts go through the same creation helper reviewed import and
	// manual creation use, so seeded rows carry the same provenance:
	// statement closing day and its source from the account, and kind
	// source forced to owner (a document cannot forge system). Accounts
	// claimed as components of a two-component display stay display-less,
	// exactly as before; every other account gets its passthrough or
	// authored display from the helper.
	claimed := map[string]bool{}
	for _, account := range accounts {
		if account.Display != nil && len(account.Display.Components) == 2 {
			for _, c := range account.Display.Components {
				claimed[c.AccountID] = true
			}
		}
	}
	for _, account := range accounts {
		if account.Display == nil && claimed[account.ID] {
			created := account
			if err := insertAccountTx(tx, &created); err != nil {
				return err
			}
		} else if err := createAccountTx(tx, account); err != nil {
			return err
		}
		if _, preserved := preservedIDs[account.ID]; preserved {
			if _, err := tx.Exec(`UPDATE accounts SET kind_source = ? WHERE id = ? AND user_id = ?`, nullable(storedByID[account.ID].KindSource), account.ID); err != nil {
				return fmt.Errorf("restore preserved account %s provenance: %w", account.ID, err)
			}
		}
	}
	if _, err := remergeCheckpoints(tx, model.Checkpoints, syncedCheckpoints, 0); err != nil {
		return err
	}
	if _, err := remergeTransactions(tx, model.Transactions, syncedTransactions, 0); err != nil {
		return err
	}
	for _, purchase := range model.PlannedPurchases {
		if err := createPlannedPurchaseTx(tx, purchase); err != nil {
			return err
		}
	}
	for _, key := range syncKeys {
		if err := insertTransactionSyncKey(tx, key); err != nil {
			return err
		}
	}
	if err := restoreReceipts(tx, bankReceipts); err != nil {
		return err
	}
	if err := restoreAnalysis(); err != nil {
		return err
	}
	for _, rule := range model.Schedules {
		if err := createScheduleTx(tx, rule); err != nil {
			return err
		}
	}
	for _, kind := range types.EvaluationTypeOrder {
		for _, item := range model.Evaluations.Rows[kind] {
			// Seed writes evaluation configs verbatim like the row
			// writers do; unlike reviewed import it does not re-validate
			// them, so a stored model always round-trips through a
			// reseed. Only the object shape is required, which every
			// loadable config already has.
			config := map[string]any{}
			if item.Config != nil {
				raw, err := json.Marshal(item.Config)
				if err != nil {
					return fmt.Errorf("marshal evaluation %s config: %w", item.InstanceID, err)
				}
				if err := json.Unmarshal(raw, &config); err != nil {
					return fmt.Errorf("evaluation %s config must be a JSON object", item.InstanceID)
				}
			}
			if err := createEvaluationTx(tx, store.EvaluationUpdate{
				Type: kind, InstanceID: item.InstanceID, Name: item.Name, Enabled: item.Enabled, Config: config,
			}); err != nil {
				return err
			}
		}
	}
	if err := savePaymentTerms(tx, model.PaymentTerms); err != nil {
		return err
	}
	if _, err := tx.Exec(
		`UPDATE model_metadata SET source_path = ?, document_present = 1 WHERE id = 1 AND user_id = ?`,
		model.SourcePath,
	); err != nil {
		return fmt.Errorf("save model metadata: %w", err)
	}
	return nil
}

// transactionSelect lists the columns that build a types.Transaction: core fields
// from transactions, order/enabled/execution state from transaction_sim, and the
// optional claim from transaction_claims. Every transactions read that builds a
// wire Transaction must use this fragment with transactionJoins so all three stay
// in sync. types.Transaction.Destinations keeps its wire name; it reads from
// the destination_account_ids column.
const transactionSelect = `p.id, p.name, p.source_account_id, p.destination_account_ids, p.amount_resolution_json, p.posted_time, p.transaction_time, c.fulfills_rule_id, c.fulfills_occurrence_date, s.enabled, p.source, p.pending, p.void, s.execution_order`

// transactionJoins attaches the transaction satellites to a transactions alias p.
const transactionJoins = `FROM transactions p LEFT JOIN transaction_sim s ON s.user_id = p.user_id AND s.transaction_id = p.id LEFT JOIN transaction_claims c ON c.user_id = p.user_id AND c.transaction_id = p.id`

func insertTransaction(tx *userTx, position int, transaction *types.Transaction, source string, claimSource string) error {
	if transaction.ExecutionOrder == 0 {
		if err := tx.QueryRow(`SELECT COALESCE(MAX(execution_order), 0) + 1 FROM transaction_sim WHERE user_id = ?`).Scan(&transaction.ExecutionOrder); err != nil {
			return fmt.Errorf("allocate transaction execution order: %w", err)
		}
	}
	destinationsJSON := []byte("null")
	if transaction.Destinations != nil {
		var err error
		destinationsJSON, err = json.Marshal(transaction.Destinations)
		if err != nil {
			return fmt.Errorf("marshal destinations %s: %w", transaction.ID, err)
		}
	}
	amountJSON, err := json.Marshal(transaction.Amount)
	if err != nil {
		return fmt.Errorf("marshal amount %s: %w", transaction.ID, err)
	}
	if _, err := tx.Exec(
		`INSERT INTO transactions (id, name, source_account_id, destination_account_ids, amount_resolution_json, posted_time, transaction_time, source, pending, void, user_id)
		 VALUES (?,?,?,?,?,?,?,?,?,?, ?)`,
		transaction.ID, transaction.Name, nullable(transaction.SourceAccountID), string(destinationsJSON), string(amountJSON),
		transaction.PostedTime, transaction.TransactionTime, source, boolToInt(source != store.SourceUser && transaction.Pending), boolToInt(transaction.Void),
	); err != nil {
		return fmt.Errorf("insert transaction %s: %w", transaction.ID, err)
	}
	// A pending bank row is enabled exactly when it carries a claim:
	// force an unclaimed pending bank row disabled here (mirroring
	// upsertClaimTx below, which enables a claimed one), so the sim row
	// never stores enabled-without-a-claim from a verbatim restore.
	if source != store.SourceUser && transaction.Pending && transaction.Claim == nil {
		transaction.Enabled = false
	}
	if _, err := tx.Exec(
		`INSERT INTO transaction_sim (transaction_id, position, enabled, execution_order, user_id) VALUES (?, ?, ?, ?, ?)`,
		transaction.ID, position, boolToInt(transaction.Enabled), transaction.ExecutionOrder,
	); err != nil {
		return fmt.Errorf("insert transaction sim %s: %w", transaction.ID, err)
	}
	// The claim row is written verbatim with the row: insertTransaction is
	// the fresh-row and restore inserter (sync insert, owner create, seed
	// import re-merge), so it carries the claim exactly as supplied rather
	// than requiring a validated assignment like insertClaimTx. Together
	// with the force-disable above, the shared upsert keeps a pending bank
	// row enabled exactly when claimed for restored holds too.
	if transaction.Claim != nil {
		if err := upsertClaimTx(tx, claimSource, transaction.ID, *transaction.Claim); err != nil {
			return fmt.Errorf("insert transaction claim %s: %w", transaction.ID, err)
		}
	}
	// store.Group-share discovery stays consistent in the same write: every
	// insert path (owner create, rule conversion, bank sync, seed import)
	// funnels here, so late-imported and backdated rows qualify exactly
	// like pre-existing ones with no extra review step.
	return refreshVisibilityForTransactionTx(tx, transaction.ID)
}

func insertRule(tx *userTx, position int, rule *types.Schedule) error {
	destinationsJSON := []byte("null")
	if rule.Destinations != nil {
		var err error
		destinationsJSON, err = json.Marshal(rule.Destinations)
		if err != nil {
			return fmt.Errorf("marshal rule destinations %s: %w", rule.ID, err)
		}
	}
	amountJSON, err := json.Marshal(rule.Amount)
	if err != nil {
		return fmt.Errorf("marshal rule amount %s: %w", rule.ID, err)
	}
	weekdays := rule.Recurrence.Weekdays
	if weekdays == nil {
		weekdays = []int{}
	}
	weekdaysJSON, err := json.Marshal(weekdays)
	if err != nil {
		return fmt.Errorf("marshal rule weekdays %s: %w", rule.ID, err)
	}
	var monthMode any
	if rule.Recurrence.MonthlyMode != "" {
		monthMode = rule.Recurrence.MonthlyMode
	}
	sourceAccountID := nullable(rule.SourceAccountID)
	endDate := nullable(rule.EndDate)
	annualCap := nullable(rule.AnnualCap)
	if _, err := tx.Exec(
		`INSERT INTO recurrence_rules (id, position, name, source_account_id, destinations, amount_resolution_json, recurrence_unit, recurrence_interval, recurrence_weekdays, recurrence_month_mode, start_date, end_date, annual_cap, priority, enabled, user_id)
		 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?, ?)`,
		rule.ID, position, rule.Name, sourceAccountID, string(destinationsJSON), string(amountJSON),
		string(rule.Recurrence.Unit), rule.Recurrence.Interval, string(weekdaysJSON), monthMode,
		rule.StartDate, endDate, annualCap, rule.Priority, boolToInt(rule.Enabled),
	); err != nil {
		return fmt.Errorf("insert recurrence rule %s: %w", rule.ID, err)
	}
	return nil
}

func savePaymentTerms(tx *userTx, terms []types.PaymentTerms) error {
	for position, term := range terms {
		minimumPercent := nullable(term.MinimumPercent)
		if _, err := tx.Exec(
			`INSERT INTO payment_terms (model_account_id, position, minimum_fixed, minimum_percent, due_day, user_id) VALUES (?,?,?,?,?, ?)`,
			term.AccountID, position, term.MinimumFixed, minimumPercent, term.DueDay,
		); err != nil {
			return fmt.Errorf("insert payment terms %s: %w", term.AccountID, err)
		}
	}
	return nil
}

func scanCheckpointRow(rows *sql.Rows) (types.Checkpoint, error) {
	var checkpoint types.Checkpoint
	var available sql.NullFloat64
	if err := rows.Scan(&checkpoint.AccountID, &checkpoint.Balance, &checkpoint.Source, &checkpoint.ObservedAt, &available); err != nil {
		return types.Checkpoint{}, err
	}
	checkpoint.AvailableBalance = scanAvailableBalance(available)
	return checkpoint, nil
}

func scanTransactionRow(rows *sql.Rows) (types.Transaction, error) {
	// Receipt links live in the receipts table now; scanTransactionRow only
	// assembles the wire Transaction from transactions plus its sim and claim
	// satellites. Callers must select transactionSelect with transactionJoins so
	// the column order below holds.
	var transaction types.Transaction
	var sourceAccountID, claimScheduleID, claimOccurrenceDate sql.NullString
	var destinationsJSON, amountJSON string
	var enabled, executionOrder sql.NullInt64
	var pending, voided int64
	var source sql.NullString
	if err := rows.Scan(&transaction.ID, &transaction.Name, &sourceAccountID, &destinationsJSON, &amountJSON, &transaction.PostedTime, &transaction.TransactionTime, &claimScheduleID, &claimOccurrenceDate, &enabled, &source, &pending, &voided, &executionOrder); err != nil {
		return types.Transaction{}, err
	}
	if sourceAccountID.Valid {
		value := sourceAccountID.String
		transaction.SourceAccountID = &value
	}
	if destinationsJSON != "null" {
		if err := json.Unmarshal([]byte(destinationsJSON), &transaction.Destinations); err != nil {
			return types.Transaction{}, fmt.Errorf("parse destinations %s: %w", transaction.ID, err)
		}
	} else {
		transaction.Destinations = nil
	}
	if err := json.Unmarshal([]byte(amountJSON), &transaction.Amount); err != nil {
		return types.Transaction{}, fmt.Errorf("parse amount %s: %w", transaction.ID, err)
	}
	if claimScheduleID.Valid && claimOccurrenceDate.Valid {
		transaction.Claim = &types.TransactionClaim{ScheduleID: claimScheduleID.String, OccurrenceDate: claimOccurrenceDate.String}
	}
	transaction.Enabled = enabled.Valid && enabled.Int64 != 0
	transaction.Pending = pending != 0
	transaction.Void = voided != 0
	if executionOrder.Valid {
		transaction.ExecutionOrder = executionOrder.Int64
	}
	if source.Valid {
		transaction.Source = source.String
	}
	return transaction, nil
}

func scanRuleRow(rows *sql.Rows) (types.Schedule, error) {
	var rule types.Schedule
	var sourceAccountID, endDate sql.NullString
	var destinationsJSON, amountJSON string
	var unit string
	var interval int
	var weekdaysJSON string
	var monthMode sql.NullString
	var enabled int64
	var capNull sql.NullFloat64
	if err := rows.Scan(&rule.ID, &rule.Name, &sourceAccountID, &destinationsJSON, &amountJSON, &unit, &interval, &weekdaysJSON, &monthMode, &rule.StartDate, &endDate, &capNull, &rule.Priority, &enabled); err != nil {
		return types.Schedule{}, err
	}
	if sourceAccountID.Valid {
		value := sourceAccountID.String
		rule.SourceAccountID = &value
	}
	if destinationsJSON != "null" {
		if err := json.Unmarshal([]byte(destinationsJSON), &rule.Destinations); err != nil {
			return types.Schedule{}, fmt.Errorf("parse rule destinations %s: %w", rule.ID, err)
		}
	} else {
		rule.Destinations = nil
	}
	if err := json.Unmarshal([]byte(amountJSON), &rule.Amount); err != nil {
		return types.Schedule{}, fmt.Errorf("parse rule amount %s: %w", rule.ID, err)
	}
	rule.Recurrence.Unit = types.RecurrenceUnit(unit)
	rule.Recurrence.Interval = interval
	if weekdaysJSON != "" {
		var weekdays []int
		if err := json.Unmarshal([]byte(weekdaysJSON), &weekdays); err != nil {
			return types.Schedule{}, fmt.Errorf("parse rule weekdays %s: %w", rule.ID, err)
		}
		rule.Recurrence.Weekdays = weekdays
	}
	if monthMode.Valid {
		rule.Recurrence.MonthlyMode = monthMode.String
	}
	if endDate.Valid {
		value := endDate.String
		rule.EndDate = &value
	}
	if capNull.Valid {
		value := capNull.Float64
		rule.AnnualCap = &value
	}
	rule.Enabled = enabled != 0
	return rule, nil
}

func evaluationRowsOf(items []types.EvaluationInstance[types.JsonValue]) []evaluationRow {
	rows := make([]evaluationRow, 0, len(items))
	for position, item := range items {
		rows = append(rows, evaluationRow{instanceID: item.InstanceID, position: position, name: item.Name, enabled: item.Enabled, configValue: item.Config})
	}
	return rows
}

type evaluationRow struct {
	instanceID  string
	position    int
	name        string
	enabled     bool
	configValue types.JsonValue
}

func saveEvaluationTable(tx *userTx, evaluationType string, rows []evaluationRow) error {
	for _, row := range rows {
		configJSON, err := json.Marshal(row.configValue)
		if err != nil {
			return fmt.Errorf("marshal config %s: %w", row.instanceID, err)
		}
		if _, err := tx.Exec(
			`INSERT INTO evaluations (type, instance_id, position, name, enabled, config_json, user_id) VALUES (?,?,?,?,?,?, ?)`,
			evaluationType, row.instanceID, row.position, row.name, boolToInt(row.enabled), string(configJSON),
		); err != nil {
			return fmt.Errorf("insert evaluation %s: %w", row.instanceID, err)
		}
	}
	return nil
}

// LoadModel reads the canonical model; returns nil if absent.
func (s *sqliteStore) LoadModel() (*types.FinancialModel, error) {
	tx, err := s.db.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("load model begin: %w", err)
	}
	defer tx.Rollback()
	model, err := loadModel(tx)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("load model commit: %w", err)
	}
	return model, nil
}

func loadModel(q queryer) (*types.FinancialModel, error) {
	var sourcePath string
	var modelPresent int
	if err := q.QueryRow(`SELECT source_path, document_present FROM model_metadata WHERE id = 1 AND user_id = ?`).Scan(&sourcePath, &modelPresent); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("load model metadata: %w", err)
	}
	if modelPresent == 0 {
		return nil, nil
	}
	model := &types.FinancialModel{
		SourcePath:  sourcePath,
		Evaluations: types.EmptyEvaluationTables(),
	}
	accountRows, err := q.Query(`SELECT id, name, kind, min_balance, max_balance, color, display_basis, statement_closing_day, statement_closing_day_source, kind_source, enabled FROM accounts WHERE user_id = ? ORDER BY position`)
	if err != nil {
		return nil, err
	}
	defer accountRows.Close()
	for accountRows.Next() {
		var account types.Account
		var kind string
		var minBalance, maxBalance sql.NullFloat64
		var color sql.NullString
		var basis string
		var enabled int64
		var closingDay sql.NullInt64
		var closingSource sql.NullString
		var kindSource sql.NullString
		if err := accountRows.Scan(&account.ID, &account.Name, &kind, &minBalance, &maxBalance, &color, &basis, &closingDay, &closingSource, &kindSource, &enabled); err != nil {
			return nil, err
		}
		if closingDay.Valid {
			value := int(closingDay.Int64)
			account.StatementClosingDay = &value
		}
		if closingSource.Valid {
			value := closingSource.String
			account.StatementClosingDaySource = &value
		}
		if kindSource.Valid {
			value := kindSource.String
			account.KindSource = &value
		}
		account.Kind = types.AccountKind(kind)
		account.DisplayBasis = types.NormalizeDisplayBasis(types.DisplayBasis(basis))
		if minBalance.Valid {
			value := minBalance.Float64
			account.MinBalance = &value
		} else {
			value := types.NoFloor
			account.MinBalance = &value
		}
		if maxBalance.Valid {
			value := maxBalance.Float64
			account.MaxBalance = &value
		} else {
			value := types.NoCeiling
			account.MaxBalance = &value
		}
		if color.Valid {
			value := color.String
			account.Color = &value
		}
		account.Enabled = enabled != 0
		model.Accounts = append(model.Accounts, account)
	}
	if err := accountRows.Err(); err != nil {
		accountRows.Close()
		return nil, fmt.Errorf("iterate accounts: %w", err)
	}
	if err := accountRows.Close(); err != nil {
		return nil, fmt.Errorf("close accounts: %w", err)
	}
	if err := loadAccountDisplays(q, model.Accounts); err != nil {
		return nil, err
	}

	model.Checkpoints, err = loadCheckpoints(q, "", "", "")
	if err != nil {
		return nil, err
	}
	model.Transactions, err = loadTransactions(q, "")
	if err != nil {
		return nil, err
	}
	model.PlannedPurchases, err = loadPlannedPurchases(q)
	if err != nil {
		return nil, err
	}
	model.Schedules, err = loadSchedules(q, "")
	if err != nil {
		return nil, err
	}
	model.Evaluations, err = loadEvaluations(q)
	if err != nil {
		return nil, err
	}
	model.PaymentTerms, err = loadPaymentTerms(q)
	if err != nil {
		return nil, err
	}

	if model.Accounts == nil {
		model.Accounts = []types.Account{}
	}
	if model.Checkpoints == nil {
		model.Checkpoints = []types.Checkpoint{}
	}
	if model.Transactions == nil {
		model.Transactions = []types.Transaction{}
	}
	if model.Schedules == nil {
		model.Schedules = []types.Schedule{}
	}
	if model.PaymentTerms == nil {
		model.PaymentTerms = []types.PaymentTerms{}
	}
	return model, nil
}

// loadCheckpoints reads checkpoints in stored order, optionally narrowed to
// one account and an inclusive UTC day window. The scope placeholder stays
// last for the scoped query wrappers, so filter arguments precede it.
func loadCheckpoints(q queryer, accountID, since, until string) ([]types.Checkpoint, error) {
	query := `SELECT c.model_account_id, c.balance, c.source, c.observed_at, a.available_balance
		FROM checkpoints c LEFT JOIN checkpoint_available_balances a
		ON a.user_id = c.user_id AND a.model_account_id = c.model_account_id AND a.observed_at = c.observed_at
		WHERE `
	var args []any
	if accountID != "" {
		query += `c.model_account_id = ? AND `
		args = append(args, accountID)
	}
	if since != "" {
		query += `strftime('%Y-%m-%d', c.observed_at, 'unixepoch') >= ? AND `
		args = append(args, since)
	}
	if until != "" {
		query += `strftime('%Y-%m-%d', c.observed_at, 'unixepoch') <= ? AND `
		args = append(args, until)
	}
	query += `c.user_id = ? ORDER BY c.position`
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	checkpoints := []types.Checkpoint{}
	for rows.Next() {
		checkpoint, err := scanCheckpointRow(rows)
		if err != nil {
			return nil, err
		}
		checkpoints = append(checkpoints, checkpoint)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate checkpoints: %w", err)
	}
	return checkpoints, rows.Close()
}

// loadTransactions reads transactions in stored order, optionally narrowed to
// the ones touching one account as source or destination.
func loadTransactions(q queryer, accountID string) ([]types.Transaction, error) {
	query := `SELECT ` + transactionSelect + ` ` + transactionJoins + ` WHERE `
	var args []any
	if accountID != "" {
		query += `(p.source_account_id = ? OR EXISTS (SELECT 1 FROM json_each(p.destination_account_ids) WHERE value = ?)) AND `
		args = append(args, accountID, accountID)
	}
	query += `p.user_id = ? ORDER BY s.position`
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	transactions := []types.Transaction{}
	for rows.Next() {
		transaction, err := scanTransactionRow(rows)
		if err != nil {
			return nil, err
		}
		transactions = append(transactions, transaction)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate transactions: %w", err)
	}
	return transactions, rows.Close()
}

// scheduleColumns lists the recurrence_rules columns that build a schedule.
const scheduleColumns = `id, name, source_account_id, destinations, amount_resolution_json, recurrence_unit, recurrence_interval, recurrence_weekdays, recurrence_month_mode, start_date, end_date, annual_cap, priority, enabled`

// loadSchedules reads schedules in stored order, optionally narrowed to the
// ones touching one account as source or destination.
func loadSchedules(q queryer, accountID string) ([]types.Schedule, error) {
	query := `SELECT ` + scheduleColumns + ` FROM recurrence_rules WHERE `
	var args []any
	if accountID != "" {
		query += `(source_account_id = ? OR EXISTS (SELECT 1 FROM json_each(destinations) WHERE value = ?)) AND `
		args = append(args, accountID, accountID)
	}
	query += `user_id = ? ORDER BY position`
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	schedules := []types.Schedule{}
	for rows.Next() {
		rule, err := scanRuleRow(rows)
		if err != nil {
			return nil, err
		}
		schedules = append(schedules, rule)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate recurrence rules: %w", err)
	}
	return schedules, rows.Close()
}

func loadEvaluations(q queryer) (types.EvaluationTables, error) {
	tables := types.EmptyEvaluationTables()
	rows, err := q.Query(`SELECT type, instance_id, name, enabled, config_json FROM evaluations WHERE user_id = ? ORDER BY type, position`)
	if err != nil {
		return tables, err
	}
	defer rows.Close()
	for rows.Next() {
		var evaluationType, instanceID, name, configJSON string
		var enabled int64
		if err := rows.Scan(&evaluationType, &instanceID, &name, &enabled, &configJSON); err != nil {
			return tables, err
		}
		if _, known := tables.Rows[evaluationType]; known {
			config := map[string]any{}
			if err := json.Unmarshal([]byte(configJSON), &config); err != nil {
				return tables, fmt.Errorf("parse %s config %s: %w", evaluationType, instanceID, err)
			}
			tables.Rows[evaluationType] = append(tables.Rows[evaluationType], types.EvaluationInstance[types.JsonValue]{
				InstanceID: instanceID, Name: name, Enabled: enabled != 0, Config: config,
			})
		}
	}
	if err := rows.Err(); err != nil {
		return tables, fmt.Errorf("iterate evaluations: %w", err)
	}
	return tables, rows.Close()
}

func loadPaymentTerms(q queryer) ([]types.PaymentTerms, error) {
	rows, err := q.Query(`SELECT model_account_id, minimum_fixed, minimum_percent, due_day FROM payment_terms WHERE user_id = ? ORDER BY position`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	terms := []types.PaymentTerms{}
	for rows.Next() {
		var term types.PaymentTerms
		var minimumPercent sql.NullFloat64
		if err := rows.Scan(&term.AccountID, &term.MinimumFixed, &minimumPercent, &term.DueDay); err != nil {
			return nil, err
		}
		if minimumPercent.Valid {
			value := minimumPercent.Float64
			term.MinimumPercent = &value
		}
		terms = append(terms, term)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate payment terms: %w", err)
	}
	return terms, rows.Close()
}

// ModelExists reports whether any canonical rows are present.
func (s *sqliteStore) ModelExists() (bool, error) {
	var present int
	row := s.db.QueryRow(`SELECT document_present FROM model_metadata WHERE id = 1 AND user_id = ?`)
	if err := row.Scan(&present); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	return present != 0, nil
}

func boolToInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

// nullable maps a pointer to a SQL nullable argument: nil becomes NULL.
func nullable[T any](ptr *T) any {
	if ptr == nil {
		return nil
	}
	return *ptr
}

// valueOr returns the pointed-to value or the fallback (for sentinel columns
// that never store NULL, such as account bounds).
func valueOr[T any](ptr *T, fallback T) T {
	if ptr == nil {
		return fallback
	}
	return *ptr
}
