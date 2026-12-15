package simplefin

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/ingest"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
)

func rateLimitedCause(err error) *RateLimitedError {
	var rateLimited *RateLimitedError
	if err == nil || !errors.As(err, &rateLimited) {
		return nil
	}
	return rateLimited
}

// MinTriggerInterval is the default spacing for successful manual trigger
// runs. The Bridge allows 24 requests or fewer per day, replenished
// throughout; scheduled runs every 6 hours plus one manual run per 6 hours
// stay well under quota. Override with Config.MinTriggerInterval.
const MinTriggerInterval = 6 * time.Hour

// SyncInterval is the fixed scheduler cadence between scheduled Bridge
// syncs: four runs per day.
const SyncInterval = 6 * time.Hour

// SyncMaxJitter bounds the scheduler's random sub-hour offset after a
// 6-hour boundary (the scheduler picks a whole minute below one hour).
const SyncMaxJitter = time.Hour

// SyncDueBy returns a due-by bound after a success at lastSync: one
// interval plus the maximum jitter. It is a bound, not the exact next
// fire time — the scheduler's boundary-plus-offset cadence (and a reset
// by the bare interval after a run) usually fires sooner, while a DST
// fall-back day or a slow run can push a healthy run past the bound; the
// only consequence of exceeding it is an early stale warning in the UI.
func SyncDueBy(lastSync time.Time) time.Time {
	return lastSync.Add(SyncInterval + SyncMaxJitter)
}

// DefaultRateLimitCooldown is the default Bridge-fetch blackout after
// quota exhaustion. Override with Config.RateLimitCooldown.
const DefaultRateLimitCooldown = time.Hour

// A trigger refused by the interval guard or rate-limit blackout.
type TooSoonError struct {
	RetryAfter time.Duration
}

func (e *TooSoonError) Error() string {
	return fmt.Sprintf("sync ran recently; retry after %s", e.RetryAfter.Round(time.Minute))
}

type InProgressError struct{}

func (e *InProgressError) Error() string {
	return "sync already in progress"
}

// The runner is always constructed; configuration is per-plan data.
type NotConfiguredError struct{}

func (e *NotConfiguredError) Error() string {
	return "simplefin sync is not configured"
}

// Connecting, rotating, or disconnecting a key takes effect on the next
// run with no restart.
type CredentialProvider func() string

type Store interface {
	ingest.Store
	SetLastSyncTime(string) error
	SetSyncError(store.SyncError) error
	ClearSyncError() error
}

// The zero value is unusable; construct with NewRunner.
type Runner struct {
	store      Store
	config     Config
	fetch      func(ctx context.Context, start, end time.Time) (*AccountSet, error)
	credential CredentialProvider
	httpClient *http.Client
	now        func() time.Time

	mu sync.Mutex
	// lastTrigger stamps the last successful manual trigger; scheduler runs
	// do not stamp it so scheduled + one manual run per interval stays
	// under the Bridge 24/day quota.
	lastTrigger time.Time
	// limitedUntil blocks Bridge fetches after quota exhaustion, so a
	// frontend burst degrades to local 429s instead of further Bridge hits.
	limitedUntil time.Time
	inFlight     bool

	sleep func(ctx context.Context, d time.Duration) error
	// fetchAttempts logs each Bridge hit (UTC) for the 24-hour quota display.
	// Guarded by mu; pruned on record and read so a long run stays bounded.
	fetchAttempts []time.Time
}

func (r *Runner) effectiveTriggerInterval() time.Duration {
	if r.config.MinTriggerInterval > 0 {
		return r.config.MinTriggerInterval
	}
	return MinTriggerInterval
}

func (r *Runner) effectiveRateLimitCooldown() time.Duration {
	if r.config.RateLimitCooldown > 0 {
		return r.config.RateLimitCooldown
	}
	return DefaultRateLimitCooldown
}

// The Bridge Retry-After when present, otherwise the configured cooldown.
func (r *Runner) rateLimitWait(rateLimited *RateLimitedError) time.Duration {
	if rateLimited != nil && rateLimited.RetryAfter > 0 {
		return rateLimited.RetryAfter
	}
	return r.effectiveRateLimitCooldown()
}

// client may be nil only when Fetch is stubbed. When client is non-nil
// the provider resolves its AccessURL so status and fetch never disagree.
func NewRunner(database Store, config Config, client *Client) *Runner {
	var provider CredentialProvider
	if client != nil {
		accessURL := client.AccessURL
		provider = func() string { return accessURL }
	}
	runner := &Runner{store: database, config: config, credential: provider, now: time.Now, sleep: sleepContext}
	if client != nil {
		httpClient := client.HTTPClient
		runner.httpClient = httpClient
		accessURL := client.AccessURL
		runner.fetch = func(ctx context.Context, start, end time.Time) (*AccountSet, error) {
			return (&Client{AccessURL: accessURL, HTTPClient: httpClient}).Fetch(ctx, start, end)
		}
	}
	if runner.fetch == nil {
		runner.fetch = runner.fetchWithCredential
	}
	return runner
}

func NewRunnerWithProvider(database Store, config Config, provider CredentialProvider, httpClient *http.Client) *Runner {
	runner := &Runner{store: database, config: config, credential: provider, httpClient: httpClient, now: time.Now, sleep: sleepContext}
	runner.fetch = runner.fetchWithCredential
	return runner
}

// Resolves the current access URL at call time so a newly connected key
// takes effect without a restart.
func (r *Runner) fetchWithCredential(ctx context.Context, start, end time.Time) (*AccountSet, error) {
	accessURL := r.resolveCredential()
	if accessURL == "" {
		return nil, &NotConfiguredError{}
	}
	return (&Client{AccessURL: accessURL, HTTPClient: r.httpClient}).Fetch(ctx, start, end)
}

func (r *Runner) resolveCredential() string {
	if r.credential != nil {
		return r.credential()
	}
	return ""
}

func (r *Runner) IsConfigured() bool {
	if r == nil {
		return false
	}
	accessURL := r.resolveCredential()
	return accessURL != "" && r.store != nil
}

func (r *Runner) BridgeHost() string {
	if r == nil {
		return ""
	}
	accessURL := r.resolveCredential()
	return BridgeHost(accessURL)
}

// Scheduler and first-live-run flows call Sync directly; manual triggers
// go through Trigger for interval guarding. Sync shares the singleflight
// guard with Trigger so a scheduled run and a manual trigger never hit
// the Bridge concurrently, and honors the post-429 blackout.
func (r *Runner) Sync(ctx context.Context) error {
	r.mu.Lock()
	if r.inFlight {
		r.mu.Unlock()
		return &InProgressError{}
	}
	if now := r.now(); now.Before(r.limitedUntil) {
		retryAfter := r.limitedUntil.Sub(now)
		r.mu.Unlock()
		return &TooSoonError{RetryAfter: retryAfter}
	}
	r.inFlight = true
	r.mu.Unlock()

	err := r.fetchAndApply(ctx)

	r.mu.Lock()
	r.inFlight = false
	if rateLimited := rateLimitedCause(err); rateLimited != nil {
		wait := r.rateLimitWait(rateLimited)
		r.limitedUntil = r.now().Add(wait)
		r.mu.Unlock()
		return &TooSoonError{RetryAfter: wait}
	}
	r.mu.Unlock()
	return err
}

// No guard checks; callers own singleflight and blackout handling.
func (r *Runner) fetchAndApply(ctx context.Context) error {
	out, err := ingest.Sync(ctx, r.store, bridgeAdapter{runner: r}, r.now())
	if err != nil {
		condition := syncErrorFromError(err, r.now())
		r.recordSyncError(condition)
		slog.WarnContext(ctx, "simplefin sync failed", "code", condition.Code)
		return err
	}
	// Stamp successful runs so /v1/status can report last sync time;
	// failed runs return above unstamped and stay retryable.
	if err := r.store.SetLastSyncTime(r.now().UTC().Format(time.RFC3339)); err != nil {
		return fmt.Errorf("record sync time: %w", err)
	}
	if len(out.Notices) > 0 {
		first := out.Notices[0]
		for _, notice := range out.Notices {
			if notice.Scope == "connection" || notice.Scope == "account" {
				first = notice
				break
			}
		}
		r.recordSyncError(store.SyncError{
			Code:         first.Code,
			Message:      first.Message,
			Scope:        first.Scope,
			ConnectionID: first.ConnectionID,
			AccountID:    first.AccountID,
			ObservedAt:   r.now().UTC().Format(time.RFC3339),
		})
	} else {
		_ = r.store.ClearSyncError()
	}
	skipped := out.Skipped
	if skipped == nil {
		skipped = map[string]int{}
	}
	slog.InfoContext(ctx, "simplefin sync applied",
		"accounts_provisioned", out.Provisioned,
		"checkpoints_inserted", out.Applied.CheckpointsInserted,
		"checkpoints_updated", out.Applied.CheckpointsUpdated,
		"checkpoints_skipped", out.Applied.CheckpointsSkipped,
		"pending_inserted", out.Applied.PendingInserted,
		"pending_updated", out.Applied.PendingUpdated,
		"pending_voided", out.Applied.PendingVoided,
		"settled_inserted", out.Applied.SettledInserted,
		"settled_converted", out.Applied.SettledConverted,
		"settled_updated", out.Applied.SettledUpdated,
		"notices", len(out.Notices), "skipped", skipped)
	return nil
}

// Trigger runs fetchAndApply unless a sync is in flight, a trigger ran
// within the configured interval, or the rate-limit blackout is active.
// Only successful runs are stamped; failed attempts stay retryable, except
// upstream 429s which arm the blackout and return TooSoon so the frontend
// backs off without another Bridge hit.
func (r *Runner) Trigger(ctx context.Context) error {
	r.mu.Lock()
	if r.inFlight {
		r.mu.Unlock()
		return &InProgressError{}
	}
	now := r.now()
	if now.Before(r.limitedUntil) {
		retryAfter := r.limitedUntil.Sub(now)
		r.mu.Unlock()
		return &TooSoonError{RetryAfter: retryAfter}
	}
	interval := r.effectiveTriggerInterval()
	if !r.lastTrigger.IsZero() && now.Sub(r.lastTrigger) < interval {
		retryAfter := interval - now.Sub(r.lastTrigger)
		r.mu.Unlock()
		return &TooSoonError{RetryAfter: retryAfter}
	}
	r.inFlight = true
	r.mu.Unlock()

	err := r.fetchAndApply(ctx)

	r.mu.Lock()
	r.inFlight = false
	if err == nil {
		r.lastTrigger = r.now()
		r.mu.Unlock()
		return nil
	}
	if rateLimited := rateLimitedCause(err); rateLimited != nil {
		wait := r.rateLimitWait(rateLimited)
		r.limitedUntil = r.now().Add(wait)
		r.mu.Unlock()
		return &TooSoonError{RetryAfter: wait}
	}
	r.mu.Unlock()
	return err
}

// recordSyncError stores the display-only condition. A persistence failure
// never changes the sync outcome.
func (r *Runner) recordSyncError(item store.SyncError) {
	if r == nil || r.store == nil {
		return
	}
	_ = r.store.SetSyncError(item)
}

// Unknown transport failures stay generic so a wrapped request URL never
// reaches the status payload.
func syncErrorFromError(err error, now time.Time) store.SyncError {
	observedAt := now.UTC().Format(time.RFC3339)
	if err == nil {
		return store.SyncError{}
	}
	var auth *AuthError
	if errors.As(err, &auth) {
		return store.SyncError{Code: "gen.auth", Message: auth.Error(), ObservedAt: observedAt}
	}
	var payment *PaymentRequiredError
	if errors.As(err, &payment) {
		return store.SyncError{Code: "gen.payment", Message: payment.Error(), ObservedAt: observedAt}
	}
	var protocol *ProtocolErrorsError
	if errors.As(err, &protocol) {
		code := "gen."
		if len(protocol.Errors) > 0 && protocol.Errors[0].Code != "" {
			code = protocol.Errors[0].Code
		}
		return store.SyncError{Code: code, Message: protocol.Error(), Scope: "general", ObservedAt: observedAt}
	}
	var rateLimited *RateLimitedError
	if errors.As(err, &rateLimited) {
		return store.SyncError{Code: "gen.ratelimit", Message: rateLimited.Error(), ObservedAt: observedAt}
	}
	var status *StatusError
	if errors.As(err, &status) {
		return store.SyncError{
			Code:       "gen.status",
			Message:    fmt.Sprintf("simplefin bridge returned status %d from %s", status.StatusCode, status.Host),
			ObservedAt: observedAt,
		}
	}
	return store.SyncError{Code: "gen.sync", Message: "simplefin sync failed", ObservedAt: observedAt}
}
