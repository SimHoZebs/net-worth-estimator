package analyses

import (
	"context"
	"testing"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// gatedPatternStore blocks every preview on the release channel after
// signalling entry, so tests can hold one handler inside its preview (and
// therefore inside its pattern lock) while starting others. The preview is
// not creatable, so handlers return at the preview gate without touching
// any other store method.
type gatedPatternStore struct {
	handlerStore
	entered chan string
	release chan struct{}
	started chan struct{}
}

func (s *gatedPatternStore) PreviewPatternToNewSchedule(findingID string) (types.PatternToNewSchedulePreview, error) {
	s.entered <- findingID
	<-s.release
	return types.PatternToNewSchedulePreview{Creatable: false, Reason: "preview gate"}, nil
}

func callCreatePatternToNewSchedule(h *handler, findingID string, started chan<- struct{}, done chan<- error) {
	if started != nil {
		close(started)
	}
	_, err := h.createPatternToNewSchedule(context.Background(), &struct {
		ID string `path:"id"`
	}{ID: findingID})
	done <- err
}

func waitEntered(t *testing.T, entered <-chan string, want string) {
	t.Helper()
	select {
	case got := <-entered:
		if got != want {
			t.Fatalf("preview entered for %q, want %q", got, want)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("preview for %q never entered", want)
	}
}

// TestPatternScheduleActionsSerializePerFindingAndOverlapAcrossFindings
// pins the keyed pattern lock through the handler: a second action for the
// same finding in the same scope cannot enter preview while the first is
// gated, while a different finding and a different scope (same finding ID)
// both enter preview concurrently. Synchronization is channel-based; no
// sleeps decide ordering.
func TestPatternScheduleActionsSerializePerFindingAndOverlapAcrossFindings(t *testing.T) {
	fake := &gatedPatternStore{
		entered: make(chan string, 8),
		release: make(chan struct{}),
	}
	userA := &handler{store: fake, resourceID: "users/a"}
	userB := &handler{store: fake, resourceID: "users/b"}

	firstDone := make(chan error, 1)
	go callCreatePatternToNewSchedule(userA, "finding-1", nil, firstDone)
	waitEntered(t, fake.entered, "finding-1")

	// A different finding in the same scope overlaps.
	otherDone := make(chan error, 1)
	go callCreatePatternToNewSchedule(userA, "finding-2", nil, otherDone)
	waitEntered(t, fake.entered, "finding-2")

	// The same finding ID in a different scope overlaps.
	otherUserDone := make(chan error, 1)
	go callCreatePatternToNewSchedule(userB, "finding-1", nil, otherUserDone)
	waitEntered(t, fake.entered, "finding-1")

	// The same finding in the same scope must not enter preview yet. The
	// started signal proves the goroutine is about to call the handler;
	// the entered channel must still be empty. The lock-helper test below
	// proves the blocking half deterministically.
	started := make(chan struct{})
	sameDone := make(chan error, 1)
	go callCreatePatternToNewSchedule(userA, "finding-1", started, sameDone)
	<-started
	select {
	case got := <-fake.entered:
		t.Fatalf("same-finding preview entered (%q) while the first action held the lock", got)
	default:
	}

	close(fake.release)
	for name, done := range map[string]chan error{
		"first":     firstDone,
		"other":     otherDone,
		"otherUser": otherUserDone,
		"same":      sameDone,
	} {
		select {
		case err := <-done:
			if err == nil {
				t.Fatalf("%s: expected the preview-gate refusal error, got nil", name)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%s: handler never returned", name)
		}
	}
	// The queued same-finding action entered preview only after release.
	waitEntered(t, fake.entered, "finding-1")
}

// TestPatternScheduleLockSameKeyBlocksDifferentKeyOverlaps pins the
// keyed-mutex semantics directly: acquiring a held key blocks until
// release, acquiring a different key proceeds immediately.
func TestPatternScheduleLockSameKeyBlocksDifferentKeyOverlaps(t *testing.T) {
	unlock := patternScheduleLocks.lock("users/a\x00finding-1")

	attempted := make(chan struct{})
	acquired := make(chan struct{})
	go func() {
		close(attempted)
		releaseSame := patternScheduleLocks.lock("users/a\x00finding-1")
		close(acquired)
		releaseSame()
	}()
	<-attempted
	select {
	case <-acquired:
		t.Fatal("same key acquired while held")
	default:
	}

	otherAcquired := make(chan struct{})
	go func() {
		releaseOther := patternScheduleLocks.lock("users/a\x00finding-2")
		close(otherAcquired)
		releaseOther()
	}()
	select {
	case <-otherAcquired:
	case <-time.After(10 * time.Second):
		t.Fatal("different key did not acquire while the first key was held")
	}

	unlock()
	select {
	case <-acquired:
	case <-time.After(10 * time.Second):
		t.Fatal("same key did not acquire after release")
	}
}
