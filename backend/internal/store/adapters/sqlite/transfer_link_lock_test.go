package sqlite

import (
	"sync"
	"testing"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// TestTransferLinkLockSamePairBlocksDifferentPairOverlaps pins the keyed
// transfer lock directly: the same user+pair key blocks until release,
// while a different pair (and the same pair in another scope) proceeds.
func TestTransferLinkLockSamePairBlocksDifferentPairOverlaps(t *testing.T) {
	unlock := transferLinkLocks.lock(transferLinkLockKey("user:a", "leg-a", "leg-b"))

	attempted := make(chan struct{})
	acquired := make(chan struct{})
	go func() {
		close(attempted)
		releaseSame := transferLinkLocks.lock(transferLinkLockKey("user:a", "leg-a", "leg-b"))
		close(acquired)
		releaseSame()
	}()
	<-attempted
	select {
	case <-acquired:
		t.Fatal("same pair acquired while held")
	default:
	}

	for _, key := range []string{
		transferLinkLockKey("user:a", "leg-a", "leg-c"),
		transferLinkLockKey("user:b", "leg-a", "leg-b"),
	} {
		done := make(chan struct{})
		go func(key string) {
			releaseOther := transferLinkLocks.lock(key)
			close(done)
			releaseOther()
		}(key)
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatalf("key %q did not acquire while the first pair was held", key)
		}
	}

	unlock()
	select {
	case <-acquired:
	case <-time.After(10 * time.Second):
		t.Fatal("same pair did not acquire after release")
	}
}

// TestConcurrentConfirmTransferPairSamePairConverges runs two confirms for
// the same pair concurrently through the real store: serialization (plus
// the idempotent already-linked path) makes both return the one link and
// leaves exactly one stored link.
func TestConcurrentConfirmTransferPairSamePairConverges(t *testing.T) {
	s := openSQLiteStore(t)
	checking, loan := seedTransferPair(t, s, 0)
	byTransaction := completeTransferPairAnalysis(t, s, []types.AnalysisDetection{
		transferPairDetection(checking, loan, "outflow", []string{loan}),
		transferPairDetection(loan, checking, "inflow", []string{checking}),
	})
	finding := byTransaction[checking]

	var wg sync.WaitGroup
	results := make([]types.TransferLink, 2)
	errs := make([]error, 2)
	start := make(chan struct{})
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			results[i], errs[i] = s.ConfirmTransferPair(finding.ID, loan, "verified-owner")
		}(i)
	}
	close(start)
	wg.Wait()

	for i := range errs {
		if errs[i] != nil {
			t.Fatalf("concurrent confirm %d: %v", i, errs[i])
		}
		if results[i] != results[0] {
			t.Fatalf("concurrent confirms returned different links: %+v vs %+v", results[i], results[0])
		}
	}
	links, err := s.ListTransferLinks()
	if err != nil {
		t.Fatal(err)
	}
	if len(links) != 1 {
		t.Fatalf("stored links = %+v, want exactly one", links)
	}
}
