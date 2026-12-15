package simplefin

import (
	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/money"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// settleMatchWindowSeconds bounds settled-to-settled duplicate detection.
// Hold settlement uses the merchant profile's window instead.
const settleMatchWindowSeconds = 7 * 24 * 3600

// Settlement matching uses the posted date when the bridge supplies one,
// else the occurred date.
func reconciliationInstant(transaction types.Transaction) int64 {
	if transaction.PostedTime > 0 {
		return transaction.PostedTime
	}
	return transaction.TransactionTime
}

func preserveOccurredTime(candidate, stored types.Transaction) types.Transaction {
	if stored.TransactionTime > 0 {
		candidate.TransactionTime = stored.TransactionTime
	}
	return candidate
}

func transactionAmountCents(transaction types.Transaction) (int64, bool) {
	if transaction.Amount.Resolver != "expression" {
		return 0, false
	}
	raw, ok := transaction.Amount.Config["expression"].(string)
	if !ok {
		return 0, false
	}
	amount, err := domain.ParseNumericAmount(raw)
	if err != nil {
		return 0, false
	}
	// Skip (false) when the literal is outside money.Cents' domain; the
	// caller treats the row as unpriced, never as zero.
	return money.Cents(amount.Value)
}

// Bank rows never carry both sides; the source leg alone marks an outflow.
func rowOutflow(transaction types.Transaction) bool {
	return transaction.SourceAccountID != nil
}

// Settled-to-settled dedup uses strict containment, not the wider merchant
// key: two posted charges at the same chain but different store numbers can
// be genuine separate charges.
func settleStrictJoinKeys(stale types.Transaction, candidate types.Transaction) (staleCents, candidateCents int64, ok bool) {
	return settleJoinKeysWith(stale, candidate, settleMatchWindowSeconds, merchantNamesContain)
}

func settleJoinKeysWith(stale types.Transaction, candidate types.Transaction, windowSeconds int64, namesMatch func(string, string) bool) (staleCents, candidateCents int64, ok bool) {
	staleAccount, ok := rowAccount(stale)
	if !ok {
		return 0, 0, false
	}
	candidateAccount, ok := rowAccount(candidate)
	if !ok || staleAccount != candidateAccount {
		return 0, 0, false
	}
	if rowOutflow(stale) != rowOutflow(candidate) {
		return 0, 0, false
	}
	staleCents, ok = transactionAmountCents(stale)
	if !ok || staleCents <= 0 {
		return 0, 0, false
	}
	candidateCents, ok = transactionAmountCents(candidate)
	if !ok || candidateCents <= 0 {
		return 0, 0, false
	}
	gap := reconciliationInstant(candidate) - reconciliationInstant(stale)
	if gap < -windowSeconds || gap > windowSeconds {
		return 0, 0, false
	}
	if !namesMatch(candidate.Name, stale.Name) {
		return 0, 0, false
	}
	return staleCents, candidateCents, true
}

func settleMatch(stale types.Transaction, candidate types.Transaction) bool {
	staleCents, candidateCents, ok := settleStrictJoinKeys(stale, candidate)
	return ok && staleCents == candidateCents
}

func rowAccount(transaction types.Transaction) (string, bool) {
	if transaction.SourceAccountID != nil {
		return *transaction.SourceAccountID, true
	}
	if len(transaction.Destinations) > 0 {
		return transaction.Destinations[0], true
	}
	return "", false
}

// Buckets by account + outflow direction; amount, window, and name checks
// still run per candidate inside the bucket.
func settledGroupKey(account string, outflow bool) string {
	if outflow {
		return account + "\x001"
	}
	return account + "\x000"
}

func bankKey(provider, account, transaction string) store.BankKey {
	return store.BankKey{Provider: provider, AccountID: account, TransactionID: transaction}
}

func hasSimpleFINKey(row store.BankRow) bool {
	for _, key := range row.Keys {
		if key.Provider == store.ProviderSimpleFIN {
			return true
		}
	}
	return false
}

func candidateKey(item store.SyncTransaction) store.BankKey {
	// Pending authorizations and posted charges share one key namespace;
	// a posted charge converts the pending row it settles.
	return bankKey(store.ProviderSimpleFIN, item.ProviderAccountID, item.TransactionID)
}

// Reconcile translates one mapped snapshot plus loaded bank rows into store
// directives: pending items upsert by key; vanished pending rows void in
// place; unmatched posted charges insert as new rows; a posted charge
// settling a vanished hold converts it in place; changed same-key settled
// re-deliveries emit correction upserts; facts emit Observe directives.
// Only this provider's rows and keys participate, uncovered accounts are
// untouched, and the settled-to-settled duplicate check stays exact.
func Reconcile(pending, settled []store.SyncTransaction, bank []store.BankRow, covered map[string]bool) []store.BankDirective {
	byKey := map[store.BankKey]string{}
	byID := map[string]store.BankRow{}
	for _, row := range bank {
		if row.Transaction.Source != store.SourceBankSync {
			continue
		}
		byID[row.Transaction.ID] = row
		for _, key := range row.Keys {
			if key.Provider != store.ProviderSimpleFIN {
				continue
			}
			byKey[key] = row.Transaction.ID
		}
	}
	var directives []store.BankDirective
	seen := map[string]bool{}
	// Pending upserts are ungated by coverage; translation emits only resolved accounts.
	for _, item := range pending {
		transaction := item.Transaction
		if id, ok := byKey[candidateKey(item)]; ok {
			if row, exists := byID[id]; exists {
				transaction = preserveOccurredTime(transaction, row.Transaction)
			}
			seen[id] = true
		}
		directives = append(directives, store.BankDirective{
			Upsert: &store.BankUpsert{Transaction: transaction, Keys: []store.BankKey{candidateKey(item)}, Facts: item.Facts},
		})
	}
	type staleRow struct {
		id      string
		pending bool
	}
	var stale []staleRow
	for _, row := range bank {
		if seen[row.Transaction.ID] || row.Transaction.Source != store.SourceBankSync || !hasSimpleFINKey(row) {
			continue
		}
		if row.Transaction.Pending || row.Transaction.Void {
			stale = append(stale, staleRow{id: row.Transaction.ID, pending: row.Transaction.Pending})
		}
	}
	recordedSettled := func(item store.SyncTransaction) bool {
		id, ok := byKey[candidateKey(item)]
		if !ok {
			return false
		}
		row, ok := byID[id]
		if !ok {
			return true
		}
		return !row.Transaction.Pending && !row.Transaction.Void
	}
	coveredAccount := func(item store.SyncTransaction) bool {
		account, ok := rowAccount(item.Transaction)
		return ok && covered[account]
	}
	settledByAccount := map[string][]store.BankRow{}
	for _, row := range bank {
		if row.Transaction.Source != store.SourceBankSync || !hasSimpleFINKey(row) {
			continue
		}
		if row.Transaction.Pending || row.Transaction.Void {
			continue
		}
		// Claimed occurrences never suppress: a matching settlement joins
		// through convert instead of dropping as an already-imported repeat.
		if row.Transaction.Claim != nil {
			continue
		}
		account, ok := rowAccount(row.Transaction)
		if !ok {
			continue
		}
		key := settledGroupKey(account, rowOutflow(row.Transaction))
		settledByAccount[key] = append(settledByAccount[key], row)
	}
	duplicateSuppressed := func(candidate store.SyncTransaction) bool {
		// Exact check only: a near-amount repeat at the same merchant is a
		// genuine second charge, not a repost. Void rows never suppress.
		account, ok := rowAccount(candidate.Transaction)
		if !ok {
			return false
		}
		key := settledGroupKey(account, rowOutflow(candidate.Transaction))
		for _, row := range settledByAccount[key] {
			if settleMatch(row.Transaction, candidate.Transaction) {
				return true
			}
		}
		return false
	}
	// A posted charge settling a pending hold not in the feed converts it
	// in place (same UUID, occurrence claim kept) instead of
	// void-plus-insert. Needs a unique 1:1 pair on an auto-converting
	// covered profile; ambiguous pairs void-plus-insert. Settled rows are
	// never conversion targets.
	feedKeys := map[store.BankKey]bool{}
	for _, item := range pending {
		feedKeys[candidateKey(item)] = true
	}
	for _, candidate := range settled {
		feedKeys[candidateKey(candidate)] = true
	}
	type convertTarget struct {
		id          string
		transaction types.Transaction
	}
	var targets []convertTarget
	for _, row := range bank {
		if row.Transaction.Source != store.SourceBankSync || !hasSimpleFINKey(row) {
			continue
		}
		account, ok := rowAccount(row.Transaction)
		if !ok || !covered[account] {
			continue
		}
		live := false
		for _, key := range row.Keys {
			if feedKeys[key] {
				live = true
				break
			}
		}
		if live {
			continue
		}
		if row.Transaction.Pending {
			targets = append(targets, convertTarget{id: row.Transaction.ID, transaction: row.Transaction})
		}
	}
	consumable := func(candidate store.SyncTransaction) bool {
		if recordedSettled(candidate) || !coveredAccount(candidate) || duplicateSuppressed(candidate) {
			return false
		}
		if _, known := byKey[candidateKey(candidate)]; known {
			return false
		}
		return true
	}
	matches := make([][]int, len(settled))
	targetHits := make([]int, len(targets))
	for ci, candidate := range settled {
		if !consumable(candidate) {
			continue
		}
		for ti := range targets {
			if !profileForTransaction(targets[ti].transaction).AutoConvert {
				continue
			}
			if _, ok := settleCandidate(targets[ti].transaction, candidate.Transaction); ok {
				matches[ci] = append(matches[ci], ti)
				targetHits[ti]++
			}
		}
	}
	convertedCandidate := make([]bool, len(settled))
	convertedTarget := map[string]bool{}
	for ci, candidate := range settled {
		if len(matches[ci]) != 1 {
			continue
		}
		ti := matches[ci][0]
		if targetHits[ti] != 1 {
			continue
		}
		target := targets[ti]
		directives = append(directives, store.BankDirective{Convert: &store.BankConvert{
			ID:          target.id,
			Transaction: preserveOccurredTime(candidate.Transaction, target.transaction),
			AddKeys:     []store.BankKey{candidateKey(candidate)},
			Facts:       candidate.Facts,
		}})
		convertedCandidate[ci] = true
		convertedTarget[target.id] = true
	}
	// Void suppression derives from the conversions above and the settled
	// upserts emitted below: compute those upsert keys once, with the same
	// predicates the emission loop uses. A same-key settlement emits an
	// upsert under the hold's own key, so the hold is suppressed here and
	// settles in place instead of voiding first.
	emittedUpsertKeys := map[store.BankKey]bool{}
	for ci, candidate := range settled {
		if convertedCandidate[ci] {
			continue
		}
		if recordedSettled(candidate) || !coveredAccount(candidate) || duplicateSuppressed(candidate) {
			continue
		}
		emittedUpsertKeys[candidateKey(candidate)] = true
	}
	// Vanished holds void in place unless a posted charge converted them
	// above or a settled upsert carries one of the hold's keys.
	for _, entry := range stale {
		row := byID[entry.id]
		if account, ok := rowAccount(row.Transaction); !ok || !covered[account] {
			continue
		}
		if entry.pending {
			if convertedTarget[entry.id] {
				continue
			}
			suppressed := false
			for _, key := range row.Keys {
				if key.Provider != store.ProviderSimpleFIN {
					continue
				}
				if emittedUpsertKeys[key] {
					suppressed = true
					break
				}
			}
			if suppressed {
				continue
			}
			directives = append(directives, store.BankDirective{Void: entry.id})
		}
	}
	for ci, candidate := range settled {
		if convertedCandidate[ci] {
			continue
		}
		if recordedSettled(candidate) || !coveredAccount(candidate) || duplicateSuppressed(candidate) {
			continue
		}
		transaction := candidate.Transaction
		if id, ok := byKey[candidateKey(candidate)]; ok {
			if row, exists := byID[id]; exists {
				transaction = preserveOccurredTime(transaction, row.Transaction)
			}
		}
		directives = append(directives, store.BankDirective{
			Upsert: &store.BankUpsert{Transaction: transaction, Keys: []store.BankKey{candidateKey(candidate)}, Facts: candidate.Facts},
		})
	}
	// Same-key settled re-deliveries that are already imported still emit
	// correction upserts; the store applies only changed bank-owned fields.
	// Exact duplicates and unchanged repeats stay suppressed.
	for _, candidate := range settled {
		if !recordedSettled(candidate) || !coveredAccount(candidate) {
			continue
		}
		if candidate.Facts == nil || duplicateSuppressed(candidate) {
			continue
		}
		id, ok := byKey[candidateKey(candidate)]
		if !ok {
			continue
		}
		row, exists := byID[id]
		if !exists || row.Transaction.Pending || row.Transaction.Void {
			continue
		}
		incomingCents, ok := transactionAmountCents(candidate.Transaction)
		if !ok || incomingCents <= 0 {
			continue
		}
		storedCents, ok := transactionAmountCents(row.Transaction)
		if !ok || storedCents <= 0 {
			continue
		}
		if incomingCents == storedCents && candidate.Transaction.PostedTime == row.Transaction.PostedTime {
			continue
		}
		if candidate.Transaction.PostedTime <= 0 || row.Transaction.PostedTime <= 0 {
			continue
		}
		transaction := preserveOccurredTime(candidate.Transaction, row.Transaction)
		directives = append(directives, store.BankDirective{
			Upsert: &store.BankUpsert{Transaction: transaction, Keys: []store.BankKey{candidateKey(candidate)}, Facts: candidate.Facts},
		})
	}
	// Evidence refreshes apply to known keys independently of transaction
	// directives; metadata is preserved without overwriting owner edits.
	for _, items := range [][]store.SyncTransaction{pending, settled} {
		for _, item := range items {
			if item.Facts != nil {
				directives = append(directives, store.BankDirective{Observe: &store.BankObservation{Keys: []store.BankKey{candidateKey(item)}, Facts: *item.Facts}})
			}
		}
	}
	return directives
}
