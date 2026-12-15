package ingest

import (
	"context"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Notice is one provider condition worth reporting without failing the run.
// Connection and account scopes are provider spellings; callers must not
// treat them as local row identities.
type Notice struct {
	Code         string `json:"code"`
	Message      string `json:"message"`
	Scope        string `json:"scope"`
	ConnectionID string `json:"connectionId,omitempty"`
	AccountID    string `json:"accountId,omitempty"`
}

// Notifier is an optional adapter capability. Adapters that can report
// non-fatal provider conditions implement it; the orchestrator copies the
// notices into the run result.
type Notifier interface {
	Notices(native any) []Notice
}

// TranslationStore is the persisted bank snapshot one adapter reads while
// translating a provider response.
type TranslationStore interface {
	LoadBankTransactions() ([]store.BankRow, error)
}

// Store is the persistence the provider-neutral sync orchestration needs.
type Store interface {
	TranslationStore
	GetLastSyncTime() (string, error)
	ProvisionSyncAccounts([]store.SyncProvision) (map[string]string, int, []string, error)
	LoadModel() (*types.FinancialModel, error)
	ApplySync([]store.SyncCheckpoint, []store.BankDirective) (store.SyncApplySummary, error)
	DeleteSyncCheckpoints([]store.SyncCheckpointKey) (int, error)
	// DeleteSyncCheckpointsUnmarked deletes without a projection dirty
	// mark. Pruning uses it: the rows it removes were inserted by the
	// apply that just committed, which already made the sync's single
	// dirty decision.
	DeleteSyncCheckpointsUnmarked([]store.SyncCheckpointKey) (int, error)
}

// Adapter is one bank provider behind the TransactionProvider interface.
// Native snapshots stay opaque to the orchestrator: only the adapter
// interprets them. The orchestrator owns provisioning, apply, last-sync
// stamping, and dirty marking identically for every provider.
type Adapter interface {
	// Fetch returns the provider-native snapshot for the window.
	Fetch(ctx context.Context, start, end time.Time) (any, error)
	// Provisions lists bridge accounts from the snapshot for linking.
	Provisions(native any) []store.SyncProvision
	// WithoutStale returns the snapshot minus stale bridge accounts.
	WithoutStale(native any, stale []string) any
	// Translate maps the snapshot plus resolved model links to sync
	// checkpoints and bank directives. Skip counts stay provider-spelled.
	Translate(ctx context.Context, st TranslationStore, native any, resolved map[string]string, now time.Time) ([]store.SyncCheckpoint, []store.BankDirective, map[string]int, error)
}

// Result is one provider-neutral sync run.
type Result struct {
	Applied     store.SyncApplySummary
	Provisioned int
	Skipped     map[string]int
	Notices     []Notice
}

// Sync runs fetch, link resolution, provisioning, translation, and apply
// for one adapter. Stale links never reach translation.
func Sync(ctx context.Context, st Store, adapter Adapter, now time.Time) (Result, error) {
	var out Result
	lastSync, err := st.GetLastSyncTime()
	if err != nil {
		return out, fmt.Errorf("read last sync time: %w", err)
	}
	lookback := 90 * 24 * time.Hour
	if lastSync != "" {
		lookback = 30 * 24 * time.Hour
	}
	// Keep the full request within the Bridge's 90-day range limit.
	end := now
	start := now.Add(-lookback)
	native, err := adapter.Fetch(ctx, start, end)
	if err != nil {
		return out, err
	}
	if notifier, ok := adapter.(Notifier); ok {
		out.Notices = notifier.Notices(native)
	}
	resolved, provisioned, stale, err := st.ProvisionSyncAccounts(adapter.Provisions(native))
	if err != nil {
		return out, err
	}
	out.Provisioned = provisioned
	if len(stale) > 0 {
		native = adapter.WithoutStale(native, stale)
	}
	checkpoints, directives, skipped, err := adapter.Translate(ctx, st, native, resolved, now)
	if err != nil {
		return out, err
	}
	if len(stale) > 0 {
		skipped["linked-account-missing"] += len(stale)
	}
	out.Skipped = skipped
	before, err := st.LoadModel()
	if err != nil {
		return out, fmt.Errorf("load model before sync: %w", err)
	}
	// Forward no-op checkpoints are dropped before apply when the
	// pre-sync model already proves them redundant, so a sync carrying
	// only an advanced balance date with an unchanged balance applies
	// nothing and does not bump the projection revision. The post-apply
	// prune below remains the backstop for checkpoints a settled
	// directive in this same batch repriced; it deletes unmarked.
	kept := filterNoopCheckpoints(before, checkpoints, directives)
	droppedNoop := len(checkpoints) - len(kept)
	applied, err := st.ApplySync(kept, directives)
	if err != nil {
		return out, err
	}
	out.Applied = applied
	out.Applied.CheckpointsSkipped += droppedNoop
	deleted, err := pruneNoOpCheckpoints(st, before, kept)
	if err != nil {
		return out, err
	}
	if deleted > 0 {
		out.Applied.CheckpointsInserted = max(0, out.Applied.CheckpointsInserted-deleted)
		out.Applied.CheckpointsSkipped += deleted
	}
	return out, nil
}

// filterNoopCheckpoints drops forward checkpoints that the pre-sync model
// already proves redundant: a later instant than the account's latest
// observation whose balance matches the recorded-actual balance there and
// whose available figure is unchanged. First observations, same-instant
// refreshes, and backdated observations are kept, as are checkpoints any
// repricing touch could move (a settled directive in this batch, an
// unclaimed pending hold in the before-model or this batch's pending
// directives that the post-commit sweep may claim and enable, or an
// earlier kept forward checkpoint for the same account) — the post-apply
// prune decides those against the applied model. Dropped checkpoints
// never reach apply, so a net-zero sync bumps no revision.
func filterNoopCheckpoints(before *types.FinancialModel, checkpoints []store.SyncCheckpoint, directives []store.BankDirective) []store.SyncCheckpoint {
	if before == nil || len(checkpoints) == 0 {
		return checkpoints
	}
	latestByAccount := make(map[string]types.Checkpoint, len(before.Checkpoints))
	for _, checkpoint := range before.Checkpoints {
		existing, ok := latestByAccount[checkpoint.AccountID]
		if !ok || checkpoint.ObservedAt > existing.ObservedAt {
			latestByAccount[checkpoint.AccountID] = checkpoint
		}
	}
	// repricingTouch is a transaction this sync (or the post-commit
	// auto-claim sweep) can enable at or before a checkpoint instant,
	// changing the recorded replay the post-apply prune judges against.
	// Settled directives reprice directly. An unclaimed pending hold —
	// already stored, or arriving in this batch's pending directives —
	// reprices when the sweep claims and enables it after apply, so the
	// pre-apply filter conservatively keeps checkpoints it touches and
	// lets the after-model prune decide.
	type repricingTouch struct {
		account string
		instant int64
	}
	mirrorAccount := func(transaction *types.Transaction) string {
		if transaction.SourceAccountID != nil {
			return *transaction.SourceAccountID
		}
		if len(transaction.Destinations) > 0 {
			return transaction.Destinations[0]
		}
		return ""
	}
	var touches []repricingTouch
	for i := range before.Transactions {
		transaction := &before.Transactions[i]
		if !transaction.Pending || transaction.Void || transaction.Claim != nil {
			continue
		}
		account := mirrorAccount(transaction)
		if account == "" {
			continue
		}
		instant := transaction.TransactionTime
		if instant <= 0 {
			instant = transaction.PostedTime
		}
		touches = append(touches, repricingTouch{account: account, instant: instant})
	}
	for _, directive := range directives {
		var transaction *types.Transaction
		occurred := false
		switch {
		case directive.Convert != nil:
			transaction = &directive.Convert.Transaction
		case directive.Upsert != nil && !directive.Upsert.Transaction.Pending:
			transaction = &directive.Upsert.Transaction
		case directive.Upsert != nil && directive.Upsert.Transaction.Claim == nil:
			// A pending directive from translation: unclaimed on arrival,
			// sweep-claimable after apply.
			transaction = &directive.Upsert.Transaction
			occurred = true
		default:
			continue
		}
		account := mirrorAccount(transaction)
		if account == "" {
			continue
		}
		instant := transaction.PostedTime
		if occurred {
			instant = transaction.TransactionTime
		}
		if instant <= 0 {
			instant = transaction.TransactionTime
		}
		if instant <= 0 {
			instant = transaction.PostedTime
		}
		touches = append(touches, repricingTouch{account: account, instant: instant})
	}
	// Recorded balances are replayed once per distinct forward instant.
	recordedByInstant := make(map[int64]map[string]float64)
	keptForward := make(map[string]bool)
	kept := make([]store.SyncCheckpoint, 0, len(checkpoints))
	for _, checkpoint := range checkpoints {
		existing, observed := latestByAccount[checkpoint.AccountID]
		forward := observed && checkpoint.ObservedAt > existing.ObservedAt
		keep := true
		switch {
		case !forward:
			// First observation, same-instant refresh, backdated: kept.
		case keptForward[checkpoint.AccountID]:
			// An earlier forward checkpoint for this account is kept in
			// this batch; judging this one against recorded balances
			// that exclude the first could drop a real reset. Keep it
			// and let the post-apply prune decide both.
		default:
			recorded, computed := recordedByInstant[checkpoint.ObservedAt]
			if !computed {
				balances, err := domain.RecordedBalancesAt(before, checkpoint.ObservedAt)
				if err != nil {
					// A model whose recorded history cannot be replayed
					// must not block sync. Keep the checkpoint rather
					// than risk dropping evidence.
					return checkpoints
				}
				recorded = balances
				recordedByInstant[checkpoint.ObservedAt] = balances
			}
			recordedBalance, present := recorded[checkpoint.AccountID]
			if present && math.Abs(checkpoint.Balance-recordedBalance) < 1e-9 &&
				!(checkpoint.AvailableBalance != nil && (existing.AvailableBalance == nil || *checkpoint.AvailableBalance != *existing.AvailableBalance)) {
				repriced := false
				for _, touch := range touches {
					if touch.account == checkpoint.AccountID && touch.instant <= checkpoint.ObservedAt {
						repriced = true
						break
					}
				}
				if !repriced {
					keep = false
				}
			}
		}
		if keep {
			kept = append(kept, checkpoint)
			if forward {
				keptForward[checkpoint.AccountID] = true
			}
		}
	}
	return kept
}

// pruneNoOpCheckpoints removes forward bank observations whose posted balance
// matches the recorded-actual balance at their instant. Such a checkpoint sets
// the balance to the value it already has and need not occupy a row. Scheduled
// guesses do not participate in this comparison. First observations,
// same-instant refreshes, and backdated observations are kept: they establish
// coverage or anchor history. A forward
// observation that carries a changed available balance is also kept because
// that figure is separate evidence.
func pruneNoOpCheckpoints(st Store, before *types.FinancialModel, checkpoints []store.SyncCheckpoint) (int, error) {
	if before == nil || len(checkpoints) == 0 {
		return 0, nil
	}
	after, err := st.LoadModel()
	if err != nil {
		return 0, fmt.Errorf("load model after sync: %w", err)
	}
	if after == nil {
		return 0, nil
	}
	latest := int64(0)
	for _, checkpoint := range checkpoints {
		if checkpoint.ObservedAt > latest {
			latest = checkpoint.ObservedAt
		}
	}
	if latest <= 0 {
		return 0, nil
	}
	noop, err := domain.NoopCheckpointKeys(after, time.Unix(latest, 0).UTC().Format(time.RFC3339))
	if err != nil {
		// A model whose recorded history cannot be applied must not block sync. Keep the
		// checkpoint rather than risk dropping evidence.
		return 0, nil
	}
	latestByAccount := make(map[string]types.Checkpoint, len(before.Checkpoints))
	for _, checkpoint := range before.Checkpoints {
		existing, ok := latestByAccount[checkpoint.AccountID]
		if !ok || checkpoint.ObservedAt > existing.ObservedAt {
			latestByAccount[checkpoint.AccountID] = checkpoint
		}
	}
	afterByKey := make(map[domain.ObservationKey]types.Checkpoint, len(after.Checkpoints))
	for _, checkpoint := range after.Checkpoints {
		afterByKey[domain.ObservationKey{AccountID: checkpoint.AccountID, ObservedAt: checkpoint.ObservedAt}] = checkpoint
	}
	ordered := append([]store.SyncCheckpoint(nil), checkpoints...)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].AccountID != ordered[j].AccountID {
			return ordered[i].AccountID < ordered[j].AccountID
		}
		return ordered[i].ObservedAt < ordered[j].ObservedAt
	})
	keys := make([]store.SyncCheckpointKey, 0, len(ordered))
	for _, checkpoint := range ordered {
		key := domain.ObservationKey{AccountID: checkpoint.AccountID, ObservedAt: checkpoint.ObservedAt}
		stored, present := afterByKey[key]
		existing, observed := latestByAccount[checkpoint.AccountID]
		if !observed {
			if present {
				latestByAccount[checkpoint.AccountID] = stored
			}
			continue
		}
		if checkpoint.ObservedAt < existing.ObservedAt {
			continue
		}
		if checkpoint.ObservedAt == existing.ObservedAt {
			if present {
				latestByAccount[checkpoint.AccountID] = stored
			}
			continue
		}
		if _, isNoop := noop[key]; !isNoop {
			if present {
				latestByAccount[checkpoint.AccountID] = stored
			}
			continue
		}
		if !present || stored.Source == store.SourceUser {
			continue
		}
		if stored.AvailableBalance != nil && (existing.AvailableBalance == nil || *stored.AvailableBalance != *existing.AvailableBalance) {
			latestByAccount[checkpoint.AccountID] = stored
			continue
		}
		keys = append(keys, store.SyncCheckpointKey{AccountID: checkpoint.AccountID, ObservedAt: checkpoint.ObservedAt, Provider: checkpoint.Provider})
	}
	if len(keys) == 0 {
		return 0, nil
	}
	// Unmarked: these rows were inserted by the apply that just committed,
	// whose dirty decision already counted this sync exactly once.
	return st.DeleteSyncCheckpointsUnmarked(keys)
}
