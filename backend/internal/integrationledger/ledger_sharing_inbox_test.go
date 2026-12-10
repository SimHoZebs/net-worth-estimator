package integrationledger

import (
	"net/http"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
)

// Completeness across two real users in one database: a grant without a
// policy derives feed visibility for the shared grocery row, and the
// inbox unread count matches the pending direct shares.

func ledgerGroup(t *testing.T, world *ledgerWorld) string {
	t.Helper()
	created := ledgerDecode(t, ledgerServe(t, world.groups.Routes(), http.MethodPost, "/v1/groups", world.ownerSubject, `{"name":"Household"}`), http.StatusCreated)
	group, _ := created["group"].(map[string]any)
	groupID, _ := group["id"].(string)
	if groupID == "" {
		t.Fatalf("group = %+v", created)
	}
	invite := ledgerDecode(t, ledgerServe(t, world.groups.Routes(), http.MethodPost, "/v1/groups/"+groupID+"/invites", world.ownerSubject, `{"maxUses":5}`), http.StatusCreated)
	code, _ := invite["code"].(string)
	ledgerDecode(t, ledgerServe(t, world.groups.Routes(), http.MethodPost, "/v1/invites/accept", world.secondSubject, `{"code":`+ledgerQuote(code)+`}`), http.StatusOK)
	return groupID
}

func ledgerGrant(t *testing.T, world *ledgerWorld, transactionID, audienceType, audienceID string) {
	t.Helper()
	ledgerDecode(t, ledgerServe(t, world.sharing.Routes(), http.MethodPost, "/v1/shared/grants", world.ownerSubject,
		`{"transactionId":`+ledgerQuote(transactionID)+`,"audienceType":`+ledgerQuote(audienceType)+`,"audienceId":`+ledgerQuote(audienceID)+`,"requestId":`+ledgerQuote(ledgerRequestID(t))+`}`), http.StatusCreated)
}

func ledgerFeed(t *testing.T, world *ledgerWorld, subject, groupID string) map[string]any {
	t.Helper()
	return ledgerDecode(t, ledgerServe(t, world.sharing.Routes(), http.MethodGet, "/v1/shared/groups/"+groupID+"/feed", subject, ""), http.StatusOK)
}

func TestLedgerSharedRowGrantWithoutPolicyFeed(t *testing.T) {
	world := ledgerSetup(t, nil)
	ledgerDeletePhantom(t, world)
	groupID := ledgerGroup(t, world)
	byName := ledgerTransactionIDs(t, world.ownerSC)
	groceries := byName["GROCER 123"]
	if len(groceries) != 4 {
		t.Fatalf("grocery rows = %d, want 4", len(groceries))
	}
	shared := groceries[0]
	ledgerGrant(t, world, shared, store.SharingAudienceGroup, groupID)

	// The grant alone (no policy set) derives the recipient feed row:
	// counts and totals describe exactly the listed set.
	feed := ledgerFeed(t, world, world.secondSubject, groupID)
	items, _ := feed["items"].([]any)
	totals, _ := feed["totals"].(map[string]any)
	if len(items) != 1 || totals["count"] != float64(1) || totals["totalAmount"] != float64(150) {
		t.Fatalf("feed = %+v totals = %+v, want the 1 shared row at 150", items, totals)
	}
	item, _ := items[0].(map[string]any)
	transaction, _ := item["transaction"].(map[string]any)
	if transaction["id"] != shared {
		t.Fatalf("feed item = %+v, want the shared grocery row", item)
	}
}

func TestLedgerInboxPendingCounts(t *testing.T) {
	world := ledgerSetup(t, nil)
	ledgerDeletePhantom(t, world)
	byName := ledgerTransactionIDs(t, world.ownerSC)
	bookshop := byName["Bookshop order"][0]
	refund := byName["Refund desk"][0]
	ledgerGrant(t, world, bookshop, store.SharingAudienceUser, world.second)
	ledgerGrant(t, world, refund, store.SharingAudienceUser, world.second)

	// Both shares list pending with the unread count to match.
	pending := ledgerDecode(t, ledgerServe(t, world.inbox.Routes(), http.MethodGet, "/v1/inbox", world.secondSubject, ""), http.StatusOK)
	items, _ := pending["items"].([]any)
	if len(items) != 2 || pending["unreadCount"] != float64(2) {
		t.Fatalf("inbox = %+v, want 2 pending with unread 2", pending)
	}
}
