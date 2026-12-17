package sqlite

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/money"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

type transactionSyncKey struct {
	// provider/accountID/bankTransactionID are the exact upstream identities.
	provider, accountID, bankTransactionID, transactionID string
}

func loadTransactionSyncKeys(tx *userTx) ([]transactionSyncKey, error) {
	rows, err := tx.Query(`SELECT provider, bridge_account_id, bank_transaction_id, transaction_id FROM transaction_sync_keys WHERE user_id = ?`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var keys []transactionSyncKey
	for rows.Next() {
		var key transactionSyncKey
		if err := rows.Scan(&key.provider, &key.accountID, &key.bankTransactionID, &key.transactionID); err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	return keys, rows.Err()
}

func insertTransactionSyncKey(tx *userTx, key transactionSyncKey) error {
	_, err := tx.Exec(`INSERT INTO transaction_sync_keys (provider, bridge_account_id, bank_transaction_id, transaction_id, user_id) VALUES (?, ?, ?, ?, ?)`,
		key.provider, key.accountID, key.bankTransactionID, key.transactionID)
	return err
}

// suppressTransactionKeys copies a row's bank ids onto the do-not-import list.
// Keyless owner rows suppress nothing. The trailing scope placeholder is
// supplied by the scoped transaction's appended user argument; the explicit
// user argument is the inserted row's scope.
func suppressTransactionKeys(tx *userTx, transactionID string, now int64) error {
	_, err := tx.Exec(`INSERT OR IGNORE INTO suppressed_sync_keys (provider, bridge_account_id, bank_transaction_id, suppressed_at, user_id)
		SELECT provider, bridge_account_id, bank_transaction_id, ?, ? FROM transaction_sync_keys WHERE transaction_id = ? AND user_id = ?`,
		now, tx.userID, transactionID)
	return err
}

func loadSuppressedKeys(tx *userTx) (map[store.BankKey]struct{}, error) {
	rows, err := tx.Query(`SELECT provider, bridge_account_id, bank_transaction_id FROM suppressed_sync_keys WHERE user_id = ?`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[store.BankKey]struct{}{}
	for rows.Next() {
		var key store.BankKey
		if err := rows.Scan(&key.Provider, &key.AccountID, &key.TransactionID); err != nil {
			return nil, err
		}
		out[key] = struct{}{}
	}
	return out, rows.Err()
}

// suppressedUpsert reports whether every key of an upsert sits on the
// do-not-import list. A removed charge stays removed: the feed keeps
// sending it, apply keeps skipping it.
func suppressedUpsert(suppressed map[store.BankKey]struct{}, upsert *store.BankUpsert) bool {
	if len(upsert.Keys) == 0 {
		return false
	}
	for _, key := range upsert.Keys {
		if _, ok := suppressed[key]; !ok {
			return false
		}
	}
	return true
}

// LoadBankTransactions returns every bank-reported transaction with the upstream
// identities pointing at it. Adapters reconcile snapshots against this.
func (s *sqliteStore) LoadBankTransactions() ([]store.BankRow, error) {
	rows, err := s.db.Query(`SELECT `+transactionSelect+` `+transactionJoins+` WHERE p.source != ? AND p.user_id = ? ORDER BY s.position`, store.SourceUser)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []store.BankRow
	for rows.Next() {
		var row store.BankRow
		var err error
		row.Transaction, err = scanTransactionRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	keys, err := s.db.Query(`SELECT provider, bridge_account_id, bank_transaction_id, transaction_id FROM transaction_sync_keys WHERE user_id = ?`)
	if err != nil {
		return nil, err
	}
	defer keys.Close()
	byTransaction := map[string][]store.BankKey{}
	for keys.Next() {
		var provider, account, transaction, transactionID string
		if err := keys.Scan(&provider, &account, &transaction, &transactionID); err != nil {
			return nil, err
		}
		byTransaction[transactionID] = append(byTransaction[transactionID], store.BankKey{Provider: provider, AccountID: account, TransactionID: transaction})
	}
	if err := keys.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Keys = byTransaction[out[i].Transaction.ID]
	}
	return out, nil
}

func validBankKey(key store.BankKey) bool {
	return key.Provider != "" && key.AccountID != "" && key.TransactionID != ""
}

func resolveBankKeys(tx *userTx, keys []store.BankKey) (string, error) {
	resolved := ""
	for _, key := range keys {
		if !validBankKey(key) {
			return "", fmt.Errorf("bank key requires provider, account, and transaction identities")
		}
		var transactionID string
		err := tx.QueryRow(`SELECT transaction_id FROM transaction_sync_keys WHERE provider = ? AND bridge_account_id = ? AND bank_transaction_id = ? AND user_id = ?`,
			key.Provider, key.AccountID, key.TransactionID).Scan(&transactionID)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return "", err
		}
		if resolved != "" && resolved != transactionID {
			return "", fmt.Errorf("bank keys identify different transactions")
		}
		resolved = transactionID
	}
	return resolved, nil
}

// batchResolveBankKeys loads every distinct upsert key in the directive batch
// with chunked tuple-IN queries instead of one point SELECT per key.
func batchResolveBankKeys(tx *userTx, directives []store.BankDirective) (map[store.BankKey]string, error) {
	unique := map[store.BankKey]struct{}{}
	for _, directive := range directives {
		if directive.Upsert == nil {
			continue
		}
		for _, key := range directive.Upsert.Keys {
			if !validBankKey(key) {
				return nil, fmt.Errorf("bank key requires provider, account, and transaction identities")
			}
			unique[key] = struct{}{}
		}
	}
	out := map[store.BankKey]string{}
	if len(unique) == 0 {
		return out, nil
	}
	keys := make([]store.BankKey, 0, len(unique))
	for key := range unique {
		keys = append(keys, key)
	}
	const chunkSize = 200
	for start := 0; start < len(keys); start += chunkSize {
		end := start + chunkSize
		if end > len(keys) {
			end = len(keys)
		}
		chunk := keys[start:end]
		tuples := make([]string, len(chunk))
		args := make([]any, 0, len(chunk)*3)
		for i, key := range chunk {
			tuples[i] = "(?,?,?)"
			args = append(args, key.Provider, key.AccountID, key.TransactionID)
		}
		rows, err := tx.Query(`SELECT provider, bridge_account_id, bank_transaction_id, transaction_id FROM transaction_sync_keys WHERE (provider, bridge_account_id, bank_transaction_id) IN (`+strings.Join(tuples, ",")+`) AND user_id = ?`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var key store.BankKey
			var transactionID string
			if err := rows.Scan(&key.Provider, &key.AccountID, &key.TransactionID, &transactionID); err != nil {
				rows.Close()
				return nil, err
			}
			out[key] = transactionID
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	return out, nil
}

func resolveBankKeysFromMap(keys []store.BankKey, byKey map[store.BankKey]string) (string, error) {
	resolved := ""
	for _, key := range keys {
		if !validBankKey(key) {
			return "", fmt.Errorf("bank key requires provider, account, and transaction identities")
		}
		transactionID, ok := byKey[key]
		if !ok {
			continue
		}
		if resolved != "" && resolved != transactionID {
			return "", fmt.Errorf("bank keys identify different transactions")
		}
		resolved = transactionID
	}
	return resolved, nil
}

func recordBankKeys(tx *userTx, transactionID string, keys []store.BankKey) error {
	if len(keys) == 0 {
		return nil
	}
	for _, key := range keys {
		if !validBankKey(key) {
			return fmt.Errorf("bank key requires provider, account, and transaction identities")
		}
	}
	placeholders := make([]string, len(keys))
	args := make([]any, 0, len(keys)*5)
	for i, key := range keys {
		placeholders[i] = "(?,?,?,?,?)"
		// The scope argument repeats per row: this multi-row insert cannot
		// use the scoped transaction's single trailing append, so it runs
		// on the raw transaction with every argument explicit.
		args = append(args, key.Provider, key.AccountID, key.TransactionID, transactionID, tx.userID)
	}
	_, err := tx.Tx.Exec(`INSERT INTO transaction_sync_keys (provider, bridge_account_id, bank_transaction_id, transaction_id, user_id) VALUES `+strings.Join(placeholders, ","),
		args...)
	return err
}

func bankFactsAmountCents(raw string) (int64, bool) {
	parsed, err := domain.ParseNumericAmount(raw)
	if err != nil {
		return 0, false
	}
	// Skip (false) outside money.Cents' domain; never a zeroed amount.
	return money.Cents(parsed.Value)
}

// Bank names use the shared domain.TruncateBankName rule so a claimed-row
// refresh compares the stored name against exactly what translation wrote.

// tryApplySettledBankCorrection applies a same-key settled bank correction
// without touching owner-owned fields. It compares the incoming bank values
// against the last bank-delivered facts in transaction_source_facts, never
// against the possibly owner-edited row. Only changed bank-owned fields
// (amount, posted time) update the row; the owner name, category, claim,
// enabled, and every other owner edit stay untouched. A changed bank
// description updates only the stored facts via the caller's Observe, never
// the row name. It reports handled when the stored row is a settled
// bank row (so the caller must skip writeBankValues), and
// changed when the row itself was updated (RowsAffected > 0).
func tryApplySettledBankCorrection(tx *userTx, id string, upsert *store.BankUpsert) (handled, changed bool, err error) {
	var pending, void int64
	if err := tx.QueryRow(`SELECT pending, void FROM transactions WHERE id = ? AND user_id = ?`, id).Scan(&pending, &void); err != nil {
		if err == sql.ErrNoRows {
			return false, false, nil
		}
		return false, false, err
	}
	if pending != 0 || void != 0 {
		return false, false, nil
	}
	if upsert.Transaction.Pending {
		// Pending lifecycle updates flow through writeBankValues.
		return false, false, nil
	}
	if upsert.Facts == nil {
		return true, false, nil
	}
	var factsRaw string
	if err := tx.QueryRow(`SELECT facts_json FROM transaction_source_facts WHERE transaction_id = ? AND user_id = ?`, id).Scan(&factsRaw); err != nil {
		if err == sql.ErrNoRows {
			return true, false, nil
		}
		return false, false, err
	}
	var stored types.TransactionFacts
	if err := json.Unmarshal([]byte(factsRaw), &stored); err != nil {
		return false, false, fmt.Errorf("decode stored bank facts %s: %w", id, err)
	}
	incoming := upsert.Facts
	amountChanged := false
	if incoming.Amount != "" && stored.Amount != "" {
		if incomingCents, ok := bankFactsAmountCents(incoming.Amount); ok {
			if storedCents, ok := bankFactsAmountCents(stored.Amount); ok {
				amountChanged = incomingCents != storedCents
			} else if incoming.Amount != stored.Amount {
				amountChanged = true
			}
		} else if incoming.Amount != stored.Amount {
			amountChanged = true
		}
	} else if incoming.Amount != stored.Amount {
		amountChanged = incoming.Amount != "" || stored.Amount != ""
	}
	postedChanged := incoming.PostedTime != stored.PostedTime && incoming.PostedTime > 0
	if !amountChanged && !postedChanged {
		return true, false, nil
	}
	amountJSON, err := json.Marshal(upsert.Transaction.Amount)
	if err != nil {
		return false, false, err
	}
	posted := upsert.Transaction.PostedTime
	if !postedChanged {
		var storedPosted int64
		if err := tx.QueryRow(`SELECT posted_time FROM transactions WHERE id = ? AND user_id = ?`, id).Scan(&storedPosted); err != nil {
			return false, false, err
		}
		posted = storedPosted
	} else if posted <= 0 {
		return true, false, nil
	}
	amountArg := string(amountJSON)
	if !amountChanged {
		var storedAmount string
		if err := tx.QueryRow(`SELECT amount_resolution_json FROM transactions WHERE id = ? AND user_id = ?`, id).Scan(&storedAmount); err != nil {
			return false, false, err
		}
		amountArg = storedAmount
	}
	// Only bank-source rows take corrections; owner-authored rows never move.
	result, err := tx.Exec(`UPDATE transactions SET amount_resolution_json = ?, posted_time = ? WHERE id = ? AND source = ? AND user_id = ?`,
		amountArg, posted, id, store.SourceBankSync)
	if err != nil {
		return false, false, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, false, err
	}
	if affected == 0 {
		// Nothing applied (non-bank source or already matching values): a no-op.
		return true, false, nil
	}
	if err := refreshVisibilityForTransactionTx(tx, id); err != nil {
		return false, false, err
	}
	return true, true, nil
}

func writeBankValues(tx *userTx, id string, transaction types.Transaction) error {
	// A claimed pending hold stays pending while the authorization lingers in
	// the feed; enabling alone lets it participate. A claimed settled row
	// never demotes on a stale pending re-report. The feed still delivers
	// values for same-key settles and converts, which land here.
	var claimed int
	_ = tx.QueryRow(`SELECT 1 FROM transaction_claims WHERE transaction_id = ? AND user_id = ?`, id).Scan(&claimed)
	pending, enabled := transaction.Pending, transaction.Enabled
	name := transaction.Name
	if claimed != 0 {
		enabled = true
		var storedPending int64
		var storedName string
		if err := tx.QueryRow(`SELECT pending, name FROM transactions WHERE id = ? AND user_id = ?`, id).Scan(&storedPending, &storedName); err == nil {
			pending = storedPending != 0 && transaction.Pending
			// Preserve an owner-renamed name; only update the name when it
			// still matches the last bank-delivered description.
			var factsRaw string
			if err := tx.QueryRow(`SELECT facts_json FROM transaction_source_facts WHERE transaction_id = ? AND user_id = ?`, id).Scan(&factsRaw); err == nil {
				var storedFacts types.TransactionFacts
				if err := json.Unmarshal([]byte(factsRaw), &storedFacts); err == nil {
					expected := domain.TruncateBankName(storedFacts.Description)
					if storedName != expected && storedName != storedFacts.Description {
						name = storedName
					}
				} else {
					name = storedName
				}
			} else {
				name = storedName
			}
		} else {
			pending = false
		}
	}
	posted := transaction.PostedTime
	if transaction.Pending || posted <= 0 {
		var storedPosted int64
		if err := tx.QueryRow(`SELECT posted_time FROM transactions WHERE id = ? AND user_id = ?`, id).Scan(&storedPosted); err == nil && storedPosted > 0 {
			posted = storedPosted
		}
	}
	amount, err := json.Marshal(transaction.Amount)
	if err != nil {
		return err
	}
	destinations, err := json.Marshal(transaction.Destinations)
	if err != nil {
		return err
	}
	// An unchanged re-delivery of a bank row writes nothing: the stored row
	// already carries every effective value, so neither the core row nor
	// the sim satellite is rewritten and the model revision does not move.
	// The skip is limited to bank-owned rows (source != user): an
	// owner-owned row that happens to match still falls through to the
	// update below, preserving its missing-or-owner-owned error contract.
	// A row the snapshot cannot read also falls through.
	if stored, snapErr := loadBankRowSnapshot(tx, id); snapErr == nil && stored.source != store.SourceUser {
		var sourceAccountID sql.NullString
		if transaction.SourceAccountID != nil {
			sourceAccountID = sql.NullString{String: *transaction.SourceAccountID, Valid: true}
		}
		want := bankRowSnapshot{
			source:          stored.source,
			name:            name,
			sourceAccountID: sourceAccountID,
			destinations:    string(destinations),
			amount:          string(amount),
			postedTime:      posted,
			transactionTime: transaction.TransactionTime,
			pending:         pending,
			void:            transaction.Void,
			enabled:         enabled,
		}
		if want == stored {
			return refreshVisibilityForTransactionTx(tx, id)
		}
	}
	result, err := tx.Exec(`UPDATE transactions SET name = ?, source_account_id = ?, destination_account_ids = ?, amount_resolution_json = ?, posted_time = ?, transaction_time = ?, pending = ?, void = ? WHERE id = ? AND source != ? AND user_id = ?`,
		name, nullable(transaction.SourceAccountID), string(destinations), string(amount), posted, transaction.TransactionTime, boolToInt(pending), boolToInt(transaction.Void), id, store.SourceUser)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return fmt.Errorf("bank row %s missing or owner-owned", id)
	}
	// Enabled lives in the sim satellite; the core update above never
	// touches it.
	if _, err := tx.Exec(`UPDATE transaction_sim SET enabled = ? WHERE transaction_id = ? AND user_id = ?`,
		boolToInt(enabled), id); err != nil {
		return err
	}
	// Settled conversions and bank refreshes reshape automatic visibility
	// in the same write, including pending-to-posted transitions and
	// backdated late inserts, which qualify exactly like pre-existing rows.
	return refreshVisibilityForTransactionTx(tx, id)
}

func checkBankTransaction(transaction types.Transaction) error {
	if transaction.Source == "" || transaction.Source == store.SourceUser {
		return fmt.Errorf("bank rows must carry a non-user source")
	}
	if _, ok := mirrorAccount(transaction); !ok {
		return fmt.Errorf("bank rows must touch a model account")
	}
	return nil
}

// mirrorAccount returns the single model account a bank-mirrored transaction
// touches: the source account for outflows, the first destination for
// inflows. Bank rows never carry both.
func mirrorAccount(transaction types.Transaction) (string, bool) {
	if transaction.SourceAccountID != nil {
		return *transaction.SourceAccountID, true
	}
	if len(transaction.Destinations) > 0 {
		return transaction.Destinations[0], true
	}
	return "", false
}

// bankRowSnapshot is the comparable stored state of one bank row across a
// writeBankValues refresh: every core column the refresh writes, the source
// ownership column the refresh's update guards on, and the sim-side enabled
// flag. Before/after equality decides whether an upsert changed anything,
// and the after lifecycle decides which counter moves.
type bankRowSnapshot struct {
	source          string
	name            string
	sourceAccountID sql.NullString
	destinations    string
	amount          string
	postedTime      int64
	transactionTime int64
	pending         bool
	void            bool
	enabled         bool
}

func loadBankRowSnapshot(tx *userTx, id string) (bankRowSnapshot, error) {
	var snapshot bankRowSnapshot
	var pending, voided, enabled int64
	err := tx.QueryRow(`SELECT t.name, t.source_account_id, t.destination_account_ids, t.amount_resolution_json, t.posted_time, t.transaction_time, t.pending, t.void, t.source, COALESCE(s.enabled, 0)
		FROM transactions t LEFT JOIN transaction_sim s ON s.transaction_id = t.id AND s.user_id = t.user_id
		WHERE t.id = ? AND t.user_id = ?`, id).Scan(
		&snapshot.name, &snapshot.sourceAccountID, &snapshot.destinations, &snapshot.amount,
		&snapshot.postedTime, &snapshot.transactionTime, &pending, &voided, &snapshot.source, &enabled)
	if err != nil {
		return snapshot, fmt.Errorf("read bank row %s: %w", id, err)
	}
	snapshot.pending, snapshot.void, snapshot.enabled = pending != 0, voided != 0, enabled != 0
	return snapshot, nil
}

// applyBankDirectives executes reconciled bank writes in the caller's
// transaction. Counters classify by before/after state, never by provider
// behavior: inserts split on the carried lifecycle flag, updates count by
// their after lifecycle only when the row actually changed, conversions
// count on the matched pair, and void flips count as voided-retained.
//
// It returns the directives actually applied (not emitted no-ops) and whether
// a same-key settled bank correction changed a row, so projection dirtying
// depends on applied changes rather than emitted directives.
func applyBankDirectives(tx *userTx, directives []store.BankDirective, summary *store.SyncApplySummary) (applied []store.BankDirective, appliedCorrection bool, err error) {
	position, err := nextTablePosition(tx, "transactions")
	if err != nil {
		return nil, false, err
	}
	var nextOrder int64
	if err := tx.QueryRow(`SELECT COALESCE(MAX(execution_order), 0) FROM transaction_sim WHERE user_id = ?`).Scan(&nextOrder); err != nil {
		return nil, false, fmt.Errorf("read max execution order: %w", err)
	}
	nextOrder++
	byKey, err := batchResolveBankKeys(tx, directives)
	if err != nil {
		return nil, false, err
	}
	for _, directive := range directives {
		switch {
		case directive.Observe != nil:
			if err := observeBankTransaction(tx, directive.Observe); err != nil {
				return nil, false, err
			}
		case directive.Void != "":
			// A voided authorization stops participating: translation
			// stores pending/void rows disabled, so the transition
			// clears Enabled alongside the lifecycle flags. Core flags
			// land in transactions, enabled in the sim satellite, in the
			// same transaction; the sim flip runs only when a pending
			// row actually transitioned. The visibility reference is
			// deliberately retained (lazy cleanup): every shared read
			// re-checks void at read time, so the retained row can never
			// serve a withdrawn transaction.
			result, err := tx.Exec(`UPDATE transactions SET pending = 0, void = 1 WHERE id = ? AND source != ? AND pending = 1 AND user_id = ?`, directive.Void, store.SourceUser)
			if err != nil {
				return nil, false, err
			}
			count, err := result.RowsAffected()
			if err != nil {
				return nil, false, err
			}
			if count == 1 {
				if _, err := tx.Exec(`UPDATE transaction_sim SET enabled = 0 WHERE transaction_id = ? AND user_id = ?`, directive.Void); err != nil {
					return nil, false, err
				}
				summary.PendingVoided++
				applied = append(applied, directive)
			}
		case directive.Convert != nil:
			conversion := directive.Convert
			if conversion.ID == "" {
				return nil, false, fmt.Errorf("bank conversion requires a transaction ID")
			}
			if err := checkBankTransaction(conversion.Transaction); err != nil {
				return nil, false, err
			}
			var present int
			err := tx.QueryRow(`SELECT 1 FROM transactions WHERE id = ? AND user_id = ?`, conversion.ID).Scan(&present)
			if err == sql.ErrNoRows {
				// The row was removed after the snapshot loaded: the
				// values have nowhere to land, and the removal stands.
				continue
			}
			if err != nil {
				return nil, false, err
			}
			if err := writeBankValues(tx, conversion.ID, conversion.Transaction); err != nil {
				return nil, false, err
			}
			if _, err := tx.Exec(`DELETE FROM transaction_sync_keys WHERE transaction_id = ? AND user_id = ?`, conversion.ID); err != nil {
				return nil, false, err
			}
			if err := recordBankKeys(tx, conversion.ID, conversion.AddKeys); err != nil {
				return nil, false, err
			}
			if conversion.Facts != nil {
				if err := observeBankTransaction(tx, &store.BankObservation{Keys: conversion.AddKeys, Facts: *conversion.Facts}); err != nil {
					return nil, false, err
				}
			}
			summary.SettledConverted++
			applied = append(applied, directive)
		case directive.Upsert != nil:
			upsert := directive.Upsert
			if err := checkBankTransaction(upsert.Transaction); err != nil {
				return nil, false, err
			}
			if len(upsert.Keys) == 0 {
				return nil, false, fmt.Errorf("bank upsert requires at least one key")
			}
			transactionID, err := resolveBankKeysFromMap(upsert.Keys, byKey)
			if err != nil {
				return nil, false, err
			}
			transaction := upsert.Transaction
			if transactionID == "" {
				// The adapter carries the resolved participation state
				// (settled on, pending off); the store never overrides it.
				// Execution order always allocates fresh from the batch
				// counter, ignoring any carried value.
				transaction.ExecutionOrder = nextOrder
				nextOrder++
				transaction.ID, err = newRowID()
				if err != nil {
					return nil, false, err
				}
				if err := claimRowID(tx, transaction.ID, "transaction"); err != nil {
					return nil, false, err
				}
				if err := insertTransaction(tx, position, &transaction, transaction.Source, "sync_insert"); err != nil {
					return nil, false, err
				}
				if err := recordBankKeys(tx, transaction.ID, upsert.Keys); err != nil {
					return nil, false, err
				}
				if upsert.Facts != nil {
					if err := observeBankTransaction(tx, &store.BankObservation{Keys: upsert.Keys, Facts: *upsert.Facts}); err != nil {
						return nil, false, err
					}
				}
				position++
				if transaction.Pending {
					summary.PendingInserted++
				} else {
					summary.SettledInserted++
				}
				applied = append(applied, directive)
				continue
			}
			transaction.ID = transactionID
			before, err := loadBankRowSnapshot(tx, transactionID)
			if err != nil {
				return nil, false, err
			}
			handled, changed, err := tryApplySettledBankCorrection(tx, transaction.ID, upsert)
			if err != nil {
				return nil, false, err
			}
			if handled {
				// Record facts here too: reconcile emits a separate Observe
				// with the same facts, but raw store callers may not, and
				// observe is idempotent. Facts order: read before update above.
				if upsert.Facts != nil {
					if err := observeBankTransaction(tx, &store.BankObservation{Keys: upsert.Keys, Facts: *upsert.Facts}); err != nil {
						return nil, false, err
					}
				}
				if changed {
					summary.SettledUpdated++
					appliedCorrection = true
					applied = append(applied, directive)
				}
				continue
			}
			if err := writeBankValues(tx, transaction.ID, transaction); err != nil {
				return nil, false, err
			}
			if upsert.Facts != nil {
				if err := observeBankTransaction(tx, &store.BankObservation{Keys: upsert.Keys, Facts: *upsert.Facts}); err != nil {
					return nil, false, err
				}
			}
			after, err := loadBankRowSnapshot(tx, transaction.ID)
			if err != nil {
				return nil, false, err
			}
			if after == before {
				// Unchanged re-delivery: the write landed identical
				// values, so no counter moves and the directive is
				// not applied work.
				continue
			}
			switch {
			case after.pending && !after.void:
				summary.PendingUpdated++
			case after.void && !after.pending:
				summary.PendingVoided++
			default:
				summary.SettledUpdated++
			}
			applied = append(applied, directive)
		default:
			return nil, false, fmt.Errorf("bank directive sets no action")
		}
	}
	return applied, appliedCorrection, nil
}
