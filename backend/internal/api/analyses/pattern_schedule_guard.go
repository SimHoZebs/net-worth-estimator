package analyses

import (
	"errors"
	"sync"

	"github.com/danielgtaylor/huma/v2"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
)

// patternScheduleLocks serializes preview-then-mutate pattern actions
// within one server instance, per user scope and finding. Preview plus the
// finance write are separate store calls; without this, two concurrent
// actions for one pattern could both pass preview and each mint their own
// schedule or overlapping claims. Actions on different findings (or in
// different user scopes) hold different keys and overlap. The store
// contract already assumes one server and one instance, so a process-wide
// registry matches the deployment. Keys are "resource\x00findingID"; a
// handler constructed without a resource ID degenerates to the finding ID
// alone, which still serializes the same finding and never blocks a
// different one.
var patternScheduleLocks keyedMutex

func (s *handler) patternScheduleLockKey(findingID string) string {
	return s.resourceID + "\x00" + findingID
}

// keyedMutex is a refcounted per-key mutex registry. Entries are removed
// when their last holder releases, so the registry stays bounded by the
// keys currently held or awaited.
type keyedMutex struct {
	mu      sync.Mutex
	entries map[string]*keyedMutexEntry
}

type keyedMutexEntry struct {
	mu   sync.Mutex
	refs int
}

func (k *keyedMutex) lock(key string) func() {
	k.mu.Lock()
	if k.entries == nil {
		k.entries = map[string]*keyedMutexEntry{}
	}
	entry, ok := k.entries[key]
	if !ok {
		entry = &keyedMutexEntry{}
		k.entries[key] = entry
	}
	entry.refs++
	k.mu.Unlock()

	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		k.mu.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(k.entries, key)
		}
		k.mu.Unlock()
	}
}

// patternPreviewCacheControl is the single preview envelope for both
// pattern flows: previews never cache.
const patternPreviewCacheControl = "private, no-store"

// patternScheduleError maps store failures to the shared forecast-schedule
// contract, parameterized by the per-flow invalid/conflict sentinels.
func patternScheduleError(err error, invalid, conflict error, unavailable string) error {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return huma.Error404NotFound("Finding not found")
	case errors.Is(err, invalid):
		return huma.Error422UnprocessableEntity(err.Error())
	case errors.Is(err, conflict):
		return huma.Error409Conflict(err.Error())
	default:
		return huma.Error500InternalServerError(unavailable)
	}
}
