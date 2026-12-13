// Card-total-only sharing consent. Grants authorize aggregates, never
// transaction rows: creation requires current membership and the owner's
// own enabled credit card, one active grant exists per owner/group/
// account, and revocation retains the row for audit.
package sqlite

import (
	"errors"
	"path/filepath"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func cardTotalOwner(t *testing.T, d *Database, subject string) (string, store.FixtureStore) {
	t.Helper()
	user, scoped := sharingUser(t, d, subject)
	if _, err := scoped.CreateAccount(types.Account{
		ID: "visa", Name: "Visa", Kind: types.AccountKindCreditCard, Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	return user, scoped
}

func TestCardTotalShareCreateListRevoke(t *testing.T) {
	d := openSharingTestDB(t)
	alice, _ := cardTotalOwner(t, d, "alice")
	bob, _ := cardTotalOwner(t, d, "bob")
	group := sharingGroup(t, d, "alice", "Household", "bob")

	share, err := d.CreateCardTotalShare(alice, group, "visa")
	if err != nil {
		t.Fatal(err)
	}
	if share.OwnerUserID != alice || share.GroupID != group || share.AccountID != "visa" || share.RevokedAt != nil {
		t.Fatalf("share = %+v", share)
	}
	// Already active: a second create returns the same row, like the
	// policy upsert, instead of minting a duplicate active grant.
	again, err := d.CreateCardTotalShare(alice, group, "visa")
	if err != nil {
		t.Fatal(err)
	}
	if again.ID != share.ID {
		t.Fatalf("second create = %+v, want existing %s", again, share.ID)
	}
	// The recipient sees exactly this one active grant.
	access, err := d.ListSharedCardTotalAccess(bob)
	if err != nil {
		t.Fatal(err)
	}
	if len(access) != 1 || access[0].Share.ID != share.ID || access[0].Share.OwnerUserID != alice {
		t.Fatalf("recipient access = %+v, want one alice share", access)
	}
	if access[0].SourceDisplayName == "" {
		t.Fatal("recipient access carries no source display name")
	}
	// Revocation retains the row stamped, hides it from recipients, and
	// a second revoke returns the same revoked row.
	revoked, err := d.RevokeCardTotalShare(alice, group, share.ID)
	if err != nil {
		t.Fatal(err)
	}
	if revoked.RevokedAt == nil {
		t.Fatalf("revoked share = %+v, want revoked_at set", revoked)
	}
	if access, err := d.ListSharedCardTotalAccess(bob); err != nil || len(access) != 0 {
		t.Fatalf("access after revoke = %v, %v, want empty", access, err)
	}
	revokedAgain, err := d.RevokeCardTotalShare(alice, group, share.ID)
	if err != nil {
		t.Fatal(err)
	}
	if revokedAgain.RevokedAt == nil || *revokedAgain.RevokedAt != *revoked.RevokedAt {
		t.Fatalf("second revoke = %+v, want unchanged %v", revokedAgain, revoked.RevokedAt)
	}
	listed, err := d.ListCardTotalShares(alice, group)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].ID != share.ID || listed[0].RevokedAt == nil {
		t.Fatalf("owner list = %+v, want the retained revoked row", listed)
	}
	// A fresh share after revocation mints a new active row.
	recreated, err := d.CreateCardTotalShare(alice, group, "visa")
	if err != nil {
		t.Fatal(err)
	}
	if recreated.ID == share.ID || recreated.RevokedAt != nil {
		t.Fatalf("recreated = %+v, want a new active row", recreated)
	}
	// Revoking someone else's share (or under the wrong group) is 404.
	if _, err := d.RevokeCardTotalShare(bob, group, recreated.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("foreign revoke = %v, want not-found", err)
	}
}

func TestCardTotalShareWriteValidation(t *testing.T) {
	d := openSharingTestDB(t)
	alice, _ := cardTotalOwner(t, d, "alice")
	bob, _ := cardTotalOwner(t, d, "bob")
	carol, _ := cardTotalOwner(t, d, "carol")
	group := sharingGroup(t, d, "alice", "Household", "bob")
	unknownGroup, _ := uuid.NewV7()

	// Non-members and unknown groups report not-found, like policy writes.
	if _, err := d.CreateCardTotalShare(carol, group, "visa"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("non-member create = %v, want not-found", err)
	}
	if _, err := d.CreateCardTotalShare(alice, unknownGroup.String(), "visa"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown-group create = %v, want not-found", err)
	}
	// Another user's account is refused.
	if _, err := d.CreateCardTotalShare(bob, group, "checking"); err == nil {
		// bob's own checking is a cash account, also refused below; the
		// cross-user case uses alice-only account ids.
		t.Fatal("cash account create accepted")
	}
	if _, err := aliceCardAccount(t, d, "alice-only", true); err != nil {
		t.Fatal(err)
	}
	if _, err := d.CreateCardTotalShare(bob, group, "alice-only"); !errors.Is(err, store.ErrGroupInvalid) {
		t.Fatalf("other user's account = %v, want invalid", err)
	}
	// Non-credit-card and disabled credit cards are refused.
	if _, err := d.CreateCardTotalShare(alice, group, "checking"); !errors.Is(err, store.ErrGroupInvalid) {
		t.Fatalf("cash account = %v, want invalid", err)
	}
	if _, err := aliceCardAccount(t, d, "disabled-card", false); err != nil {
		t.Fatal(err)
	}
	if _, err := d.CreateCardTotalShare(alice, group, "disabled-card"); !errors.Is(err, store.ErrGroupInvalid) {
		t.Fatalf("disabled card = %v, want invalid", err)
	}
	// A plain member (not the group owner/admin) may share their own card:
	// consent follows the sharing-policy write rule.
	if _, err := d.CreateCardTotalShare(bob, group, "visa"); err != nil {
		t.Fatalf("member create = %v, want success", err)
	}
}

// aliceCardAccount adds one credit-card account to alice's workspace.
func aliceCardAccount(t *testing.T, d *Database, id string, enabled bool) (string, error) {
	t.Helper()
	user, err := d.EnsureGroupUser(sharingIssuer, "alice")
	if err != nil {
		return "", err
	}
	scoped, err := d.EnsureUser(user, sharingIssuer, "alice")
	if err != nil {
		return "", err
	}
	_, err = scoped.CreateAccount(types.Account{ID: id, Name: id, Kind: types.AccountKindCreditCard, Enabled: enabled})
	return user, err
}

func TestCardTotalShareMembershipLossAndIsolation(t *testing.T) {
	d := openSharingTestDB(t)
	alice, _ := cardTotalOwner(t, d, "alice")
	bob, _ := cardTotalOwner(t, d, "bob")
	carol, _ := cardTotalOwner(t, d, "carol")
	groupA := sharingGroup(t, d, "alice", "A", "bob")
	groupB := sharingGroup(t, d, "alice", "B", "carol")

	if _, err := d.CreateCardTotalShare(alice, groupA, "visa"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.CreateCardTotalShare(alice, groupB, "visa"); err != nil {
		t.Fatal(err)
	}
	// Bob belongs only to A: he sees A's grant and nothing of B.
	access, err := d.ListSharedCardTotalAccess(bob)
	if err != nil {
		t.Fatal(err)
	}
	if len(access) != 1 || access[0].Share.GroupID != groupA {
		t.Fatalf("bob access = %+v, want only group A", access)
	}
	// The owner never receives her own totals back: alice belongs to both
	// groups yet sees neither of her own grants.
	access, err = d.ListSharedCardTotalAccess(alice)
	if err != nil {
		t.Fatal(err)
	}
	if len(access) != 0 {
		t.Fatalf("owner self-access = %+v, want empty", access)
	}
	// Removal from the group ends visibility immediately.
	if err := d.RemoveMember(groupA, alice, bob); err != nil {
		t.Fatal(err)
	}
	access, err = d.ListSharedCardTotalAccess(bob)
	if err != nil {
		t.Fatal(err)
	}
	if len(access) != 0 {
		t.Fatalf("access after removal = %+v, want empty", access)
	}
	// Carol still sees group B alone.
	access, err = d.ListSharedCardTotalAccess(carol)
	if err != nil {
		t.Fatal(err)
	}
	if len(access) != 1 || access[0].Share.GroupID != groupB {
		t.Fatalf("carol access = %+v, want only group B", access)
	}
}

func TestCardTotalShareGroupDeletionClears(t *testing.T) {
	d := openSharingTestDB(t)
	alice, _ := cardTotalOwner(t, d, "alice")
	bob, _ := cardTotalOwner(t, d, "bob")
	group := sharingGroup(t, d, "alice", "Household", "bob")
	if _, err := d.CreateCardTotalShare(alice, group, "visa"); err != nil {
		t.Fatal(err)
	}
	if err := d.DeleteGroup(group, alice); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := d.db.QueryRow(`SELECT COUNT(*) FROM card_total_shares WHERE group_id = ?`, group).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("card_total_shares rows after group delete = %d, want 0", count)
	}
	if access, err := d.ListSharedCardTotalAccess(bob); err != nil || len(access) != 0 {
		t.Fatalf("access after delete = %v, %v, want empty", access, err)
	}
}

// Two connections racing the identical create through a barrier: both
// callers succeed with the same row (the loser either sees the winner's
// committed row or recovers from the unique-index/busy-snapshot failure
// by re-reading it), and exactly one active row lands.
func TestCardTotalShareConcurrentCreateRace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "card-total-race.db")
	first, err := SetupDatabase(path)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	alice, _ := cardTotalOwner(t, first, "alice")
	_, _ = cardTotalOwner(t, first, "bob")
	group := sharingGroup(t, first, "alice", "Household", "bob")
	second, err := SetupDatabase(path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()

	var wg sync.WaitGroup
	start := make(chan struct{})
	shares := make([]store.CardTotalShare, 2)
	errs := make([]error, 2)
	for i, db := range []*Database{first, second} {
		wg.Add(1)
		go func(slot int, handle *Database) {
			defer wg.Done()
			<-start
			shares[slot], errs[slot] = handle.CreateCardTotalShare(alice, group, "visa")
		}(i, db)
	}
	close(start)
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("racing create %d = %v, want success", i, err)
		}
	}
	if shares[0].ID == "" || shares[0].ID != shares[1].ID {
		t.Fatalf("racing creates = %+v and %+v, want the same row", shares[0], shares[1])
	}
	var active, total int
	if err := first.db.QueryRow(`SELECT COUNT(*) FROM card_total_shares WHERE user_id = ? AND group_id = ? AND account_id = 'visa' AND revoked_at IS NULL`, alice, group).Scan(&active); err != nil {
		t.Fatal(err)
	}
	if err := first.db.QueryRow(`SELECT COUNT(*) FROM card_total_shares WHERE user_id = ? AND group_id = ? AND account_id = 'visa'`, alice, group).Scan(&total); err != nil {
		t.Fatal(err)
	}
	if active != 1 || total != 1 {
		t.Fatalf("rows active=%d total=%d, want exactly one", active, total)
	}
}
