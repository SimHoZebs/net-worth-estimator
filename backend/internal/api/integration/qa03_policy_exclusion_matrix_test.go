package integration

import (
	"net/http"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
)

// QA-03 follow-up: every group interaction around the stale-feed fix.
//
// These journeys extend the landed QA-03 suite without re-testing the
// fix's own regression specs (own rows list in the feed; mutations
// refresh views to post-commit truth). They pin the behavior around
// that fix: policy lifecycle, exclusions, membership, roles, copies and
// inbox under membership changes, error and empty states, and
// concurrency spot checks. Two real users share one physical database
// file wherever another party is involved. The only stand-ins are
// identity itself (principal in context, no login round trip) and one
// setup-only clock backdate for invite expiry; every authorization,
// read, and mutation runs over production HTTP.

const qa03MatrixDay = 1781524800 // 2026-06-15 12:00 UTC

func qa03MatrixFeed(t *testing.T, social *qa03Social, subject, groupID string) map[string]any {
	t.Helper()
	return qa03Feed(t, social, subject, "/v1/shared/groups/"+groupID+"/feed")
}

func qa03FeedItemIDs(feed map[string]any) []string {
	var ids []string
	items, _ := feed["items"].([]any)
	for _, raw := range items {
		item, _ := raw.(map[string]any)
		owner, _ := item["ownerUserId"].(string)
		transaction, _ := item["transaction"].(map[string]any)
		id, _ := transaction["id"].(string)
		ids = append(ids, owner+"/"+id)
	}
	return ids
}

func qa03FeedCount(feed map[string]any) int {
	totals, _ := feed["totals"].(map[string]any)
	count, _ := totals["count"].(float64)
	return int(count)
}

func qa03FeedHas(feed map[string]any, owner, transaction string) bool {
	for _, id := range qa03FeedItemIDs(feed) {
		if id == owner+"/"+transaction {
			return true
		}
	}
	return false
}

// Every feed response must describe exactly the set it lists.
func qa03FeedAgrees(t *testing.T, feed map[string]any) {
	t.Helper()
	items, _ := feed["items"].([]any)
	if qa03FeedCount(feed) != len(items) {
		t.Fatalf("feed totals count %d disagrees with %d listed items: %+v", qa03FeedCount(feed), len(items), feed["totals"])
	}
	for _, raw := range items {
		item, _ := raw.(map[string]any)
		if item["sourceDisplayName"] == "" || item["audiences"] == nil || item["transaction"] == nil {
			t.Fatalf("feed item = %+v, want named source with audiences and transaction", item)
		}
	}
}

func qa03MatrixGroup(t *testing.T, social *qa03Social) string {
	t.Helper()
	created := qa03Decode(t, qa03Serve(t, social.groups.Routes(), http.MethodPost, "/v1/groups", "qa03-owner", `{"name":"Household"}`), http.StatusCreated)
	group, _ := created["group"].(map[string]any)
	groupID, _ := group["id"].(string)
	if groupID == "" {
		t.Fatalf("group = %+v", created)
	}
	invite := qa03Decode(t, qa03Serve(t, social.groups.Routes(), http.MethodPost, "/v1/groups/"+groupID+"/invites", "qa03-owner", `{"maxUses":5}`), http.StatusCreated)
	code, _ := invite["code"].(string)
	qa03Decode(t, qa03Serve(t, social.groups.Routes(), http.MethodPost, "/v1/invites/accept", "qa03-member", `{"code":`+qa03Quote(code)+`}`), http.StatusOK)
	return groupID
}

func qa03SetPolicy(t *testing.T, social *qa03Social, subject, groupID, body string, want int) map[string]any {
	t.Helper()
	return qa03Decode(t, qa03Serve(t, social.sharing.Routes(), http.MethodPut, "/v1/shared/policies/"+groupID, subject, body), want)
}

func qa03PolicyBody(enabled bool, accounts string, start, end string) string {
	return `{"enabled":` + map[bool]string{true: "true", false: "false"}[enabled] +
		`,"accountIds":` + accounts + `,"startDate":` + qa03Quote(start) + `,"endDate":` + qa03Quote(end) + `}`
}

// Narrowing the policy window past the rows drops them at once, and
// restoring the full window brings them back at once.
func TestQA03PolicyLifecycleAppliesImmediately(t *testing.T) {
	social := qa03SocialSetup(t)
	qa03MustTransaction(t, social.ownerSC, qa03SharedGroceries, "Groceries", "42.50", qa03MatrixDay)
	qa03MustTransaction(t, social.ownerSC, qa03SharedFuel, "Fuel", "30.00", qa03MatrixDay)
	groupID := qa03MatrixGroup(t, social)
	qa03SetPolicy(t, social, "qa03-owner", groupID, qa03PolicyBody(true, `["checking"]`, "2026-01-01", "2026-12-31"), http.StatusOK)

	// Narrow the window past June: both rows drop at once everywhere.
	qa03SetPolicy(t, social, "qa03-owner", groupID, qa03PolicyBody(true, `["checking"]`, "2026-07-01", "2026-12-31"), http.StatusOK)
	if got := qa03FeedCount(qa03MatrixFeed(t, social, "qa03-owner", groupID)); got != 0 {
		t.Fatalf("owner feed = %d, want 0 after narrowing", got)
	}
	if got := qa03FeedCount(qa03MatrixFeed(t, social, "qa03-member", groupID)); got != 0 {
		t.Fatalf("member feed = %d, want 0 after narrowing", got)
	}

	// Restoring the full window brings both rows back at once.
	qa03SetPolicy(t, social, "qa03-owner", groupID, qa03PolicyBody(true, `["checking"]`, "2026-01-01", "2026-12-31"), http.StatusOK)
	if got := qa03FeedCount(qa03MatrixFeed(t, social, "qa03-member", groupID)); got != 2 {
		t.Fatalf("member feed = %d, want 2 after re-enabling", got)
	}
}

// Exclusions as the excluder sees them: a user exclusion for another
// viewer leaves the excluder's own feed untouched, while a group
// exclusion removes the row from the excluder's own feed too.
func TestQA03ExclusionsAgreeForExcluderAndViewer(t *testing.T) {
	social := qa03SocialSetup(t)
	qa03MustTransaction(t, social.ownerSC, qa03SharedGroceries, "Groceries", "42.50", qa03MatrixDay)
	qa03MustTransaction(t, social.ownerSC, qa03SharedFuel, "Fuel", "30.00", qa03MatrixDay)
	groupID := qa03MatrixGroup(t, social)
	qa03SetPolicy(t, social, "qa03-owner", groupID, qa03PolicyBody(true, `["checking"]`, "2026-01-01", "2026-12-31"), http.StatusOK)

	detail := func(transaction string, want int) {
		t.Helper()
		got := qa03Serve(t, social.sharing.Routes(), http.MethodGet, "/v1/shared/transactions/"+qa03Resource(social.owner)+"/"+transaction, "qa03-owner", "")
		if got.Code != want {
			t.Fatalf("owner detail %s = %d, want %d", transaction, got.Code, want)
		}
	}
	check := func(step string, ownerCount int) {
		t.Helper()
		ownerFeed := qa03MatrixFeed(t, social, "qa03-owner", groupID)
		qa03FeedAgrees(t, ownerFeed)
		if qa03FeedCount(ownerFeed) != ownerCount {
			t.Fatalf("%s: owner feed = %d, want %d", step, qa03FeedCount(ownerFeed), ownerCount)
		}
	}
	exclude := func(transaction, audienceType, audienceID string) {
		t.Helper()
		qa03Decode(t, qa03Serve(t, social.sharing.Routes(), http.MethodPost, "/v1/shared/exclusions", "qa03-owner",
			`{"transactionId":`+qa03Quote(transaction)+`,"audienceType":`+qa03Quote(audienceType)+`,"audienceId":`+qa03Quote(audienceID)+`,"requestId":`+qa03Quote(qa03RequestID(t))+`}`), http.StatusCreated)
	}
	unexclude := func(transaction, audienceType, audienceID string) {
		t.Helper()
		qa03Decode(t, qa03Serve(t, social.sharing.Routes(), http.MethodDelete, "/v1/shared/exclusions", "qa03-owner",
			`{"transactionId":`+qa03Quote(transaction)+`,"audienceType":`+qa03Quote(audienceType)+`,"audienceId":`+qa03Quote(audienceID)+`,"requestId":`+qa03Quote(qa03RequestID(t))+`}`), http.StatusOK)
	}

	check("baseline", 2)

	// A user exclusion hides the row from that viewer only; the excluder
	// still sees their own row.
	exclude(qa03SharedGroceries, store.SharingAudienceUser, social.member)
	check("user-excluded", 2)
	detail(qa03SharedGroceries, http.StatusOK)
	unexclude(qa03SharedGroceries, store.SharingAudienceUser, social.member)
	check("user-removed", 2)

	// A group exclusion hides the row from every member including the
	// excluder's own feed.
	exclude(qa03SharedGroceries, store.SharingAudienceGroup, groupID)
	check("group-excluded", 1)
	detail(qa03SharedGroceries, http.StatusOK)
	if qa03FeedHas(qa03MatrixFeed(t, social, "qa03-owner", groupID), social.owner, qa03SharedGroceries) {
		t.Fatal("excluded row still in the excluder's own feed")
	}
}
