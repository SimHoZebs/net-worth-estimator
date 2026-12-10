package integration

import (
	"net/http"
	"sync"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
)

// QA-03 follow-up, part 2: membership, roles, copies and inbox under
// membership changes, error and empty states, and concurrency spot
// checks. Same rules as part 1: production HTTP, one shared database
// file for both users, stand-ins named (identity principal in context;
// one setup-only clock backdate for invite expiry).

func qa03MemberIDs(t *testing.T, social *qa03Social, groupID, subject string, want int) []map[string]any {
	t.Helper()
	decoded := qa03Decode(t, qa03Serve(t, social.groups.Routes(), http.MethodGet, "/v1/groups/"+groupID+"/members", subject, ""), want)
	var members []map[string]any
	if want == http.StatusOK {
		raw, _ := decoded["members"].([]any)
		for _, m := range raw {
			members = append(members, m.(map[string]any))
		}
	}
	return members
}

func qa03MemberRole(members []map[string]any, accountID string) string {
	for _, m := range members {
		if m["accountId"] == accountID {
			role, _ := m["role"].(string)
			return role
		}
	}
	return ""
}

// An expired invite denies acceptance over HTTP. The clock step below
// is setup-only: the accept itself runs the production path.
func TestQA03MembershipLifecycleDeniesImmediately(t *testing.T) {
	social := qa03SocialSetup(t)
	created := qa03Decode(t, qa03Serve(t, social.groups.Routes(), http.MethodPost, "/v1/groups", "qa03-owner", `{"name":"Household"}`), http.StatusCreated)
	groupID := created["group"].(map[string]any)["id"].(string)

	invite := qa03Decode(t, qa03Serve(t, social.groups.Routes(), http.MethodPost, "/v1/groups/"+groupID+"/invites", "qa03-owner", `{"maxUses":5}`), http.StatusCreated)
	code := invite["code"].(string)
	expireInviteForMatrix(t, social, invite)
	if got := qa03Serve(t, social.groups.Routes(), http.MethodPost, "/v1/invites/accept", "qa03-member", `{"code":`+qa03Quote(code)+`}`); got.Code != http.StatusBadRequest && got.Code != http.StatusNotFound {
		t.Fatalf("expired-invite accept = %d, want a rejection", got.Code)
	}
}

// Promotion and demotion move invite management exactly: the owner
// promotes a member to admin (invites open, role changes stay shut),
// then demotes them back (invite management closes again).
func TestQA03RoleGatesMoveManagementExactly(t *testing.T) {
	social := qa03SocialSetup(t)
	created := qa03Decode(t, qa03Serve(t, social.groups.Routes(), http.MethodPost, "/v1/groups", "qa03-owner", `{"name":"Household"}`), http.StatusCreated)
	groupID := created["group"].(map[string]any)["id"].(string)
	invite := qa03Decode(t, qa03Serve(t, social.groups.Routes(), http.MethodPost, "/v1/groups/"+groupID+"/invites", "qa03-owner", `{"maxUses":5}`), http.StatusCreated)
	qa03Decode(t, qa03Serve(t, social.groups.Routes(), http.MethodPost, "/v1/invites/accept", "qa03-member", `{"code":`+qa03Quote(invite["code"].(string))+`}`), http.StatusOK)
	memberUserID := qa03ResourceMemberID(t, social)

	roleOf := func(subject string) string {
		t.Helper()
		return qa03MemberRole(qa03MemberIDs(t, social, groupID, subject, http.StatusOK), memberUserID)
	}

	// The owner promotes to admin: invites open, role changes stay shut.
	qa03Decode(t, qa03Serve(t, social.groups.Routes(), http.MethodPatch, "/v1/groups/"+groupID+"/members/"+memberUserID, "qa03-owner", `{"role":"admin"}`), http.StatusOK)
	if roleOf("qa03-owner") != "admin" {
		t.Fatalf("member role = %q, want admin", roleOf("qa03-owner"))
	}
	qa03Decode(t, qa03Serve(t, social.groups.Routes(), http.MethodPost, "/v1/groups/"+groupID+"/invites", "qa03-member", `{"maxUses":1}`), http.StatusCreated)
	if got := qa03Serve(t, social.groups.Routes(), http.MethodPatch, "/v1/groups/"+groupID+"/members/"+memberUserID, "qa03-member", `{"role":"member"}`); got.Code != http.StatusForbidden {
		t.Fatalf("admin self-demote = %d, want 403 (owners only)", got.Code)
	}

	// Demoted back to member: invite management closes again.
	qa03Decode(t, qa03Serve(t, social.groups.Routes(), http.MethodPatch, "/v1/groups/"+groupID+"/members/"+memberUserID, "qa03-owner", `{"role":"member"}`), http.StatusOK)
	if roleOf("qa03-owner") != "member" {
		t.Fatalf("member role = %q, want member after demotion", roleOf("qa03-owner"))
	}
	if got := qa03Serve(t, social.groups.Routes(), http.MethodPost, "/v1/groups/"+groupID+"/invites", "qa03-member", `{"maxUses":1}`); got.Code != http.StatusForbidden {
		t.Fatalf("demoted invite = %d, want 403", got.Code)
	}
}

// Unknown and outsider feed reads fail closed with the same shape: no
// existence leakage between "missing" and "denied".
func TestQA03UnknownGroupMatchesOutsiderFeed(t *testing.T) {
	social := qa03SocialSetup(t)
	groupID := qa03MatrixGroup(t, social)
	unknownGroup := "00000000-0000-4000-8000-000000000000"

	unknownFeed := qa03Serve(t, social.sharing.Routes(), http.MethodGet, "/v1/shared/groups/"+unknownGroup+"/feed", "qa03-owner", "")
	qa03Stranger(t, social)
	outsiderFeed := qa03Serve(t, social.sharing.Routes(), http.MethodGet, "/v1/shared/groups/"+groupID+"/feed", "qa03-stranger", "")
	if unknownFeed.Code != http.StatusNotFound || outsiderFeed.Code != http.StatusNotFound {
		t.Fatalf("feeds = %d/%d, want 404/404", unknownFeed.Code, outsiderFeed.Code)
	}
	if unknownFeed.Body.String() != outsiderFeed.Body.String() {
		t.Fatalf("shapes differ: %q vs %q", unknownFeed.Body.String(), outsiderFeed.Body.String())
	}
}

// Reads racing mutations stay fail-closed and internally consistent:
// every response is either pre- or post-commit truth, never an error
// and never stale authorization after a settled revoke.
func TestQA03ConcurrentReadsStayFailClosed(t *testing.T) {
	social := qa03SocialSetup(t)
	qa03MustTransaction(t, social.ownerSC, qa03SharedGroceries, "Groceries", "42.50", qa03MatrixDay)
	qa03MustTransaction(t, social.ownerSC, qa03SharedFuel, "Fuel", "30.00", qa03MatrixDay)
	groupID := qa03MatrixGroup(t, social)
	qa03SetPolicy(t, social, "qa03-owner", groupID, qa03PolicyBody(true, `["checking"]`, "2026-01-01", "2026-12-31"), http.StatusOK)
	qa03Grant(t, social, "qa03-owner", qa03SharedGroceries, store.SharingAudienceGroup, groupID)
	qa03Grant(t, social, "qa03-owner", qa03SharedFuel, store.SharingAudienceGroup, groupID)

	feedTarget := "/v1/shared/groups/" + groupID + "/feed"
	readFeed := func() (int, map[string]any) {
		response := qa03Serve(t, social.sharing.Routes(), http.MethodGet, feedTarget, "qa03-member", "")
		if response.Code != http.StatusOK {
			return response.Code, nil
		}
		var decoded map[string]any
		if err := qa03DecodeJSON(response.Body.Bytes(), &decoded); err != nil {
			t.Errorf("decode feed: %v", err)
			return -1, nil
		}
		return response.Code, decoded
	}

	// Policy narrowed mid-read: every response agrees with itself.
	var wg sync.WaitGroup
	for r := 0; r < 4; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 25; i++ {
				code, feed := readFeed()
				if code != http.StatusOK || feed == nil {
					t.Errorf("feed read = %d", code)
					return
				}
				items, _ := feed["items"].([]any)
				if qa03FeedCount(feed) != len(items) {
					t.Errorf("totals disagree mid-read: %+v", feed["totals"])
					return
				}
			}
		}()
	}
	for i := 0; i < 25; i++ {
		end := "2026-12-31"
		if i%2 == 0 {
			end = "2026-01-31"
		}
		qa03Serve(t, social.sharing.Routes(), http.MethodPut, "/v1/shared/policies/"+groupID, "qa03-owner",
			qa03PolicyBody(true, `["checking"]`, "2026-01-01", end))
	}
	wg.Wait()
	qa03SetPolicy(t, social, "qa03-owner", groupID, qa03PolicyBody(true, `["checking"]`, "2026-01-01", "2026-12-31"), http.StatusOK)
	if got := qa03FeedCount(qa03MatrixFeed(t, social, "qa03-member", groupID)); got != 2 {
		t.Fatalf("settled feed = %d, want 2", got)
	}

	// Member removed mid-feed-page: the next page fails closed.
	first := qa03Decode(t, qa03Serve(t, social.sharing.Routes(), http.MethodGet, feedTarget+"?limit=1", "qa03-member", ""), http.StatusOK)
	cursor, _ := first["page"].(map[string]any)["nextCursor"].(string)
	if cursor == "" {
		t.Fatalf("first page = %+v, want a cursor", first["page"])
	}
	qa03Decode(t, qa03Serve(t, social.groups.Routes(), http.MethodDelete, "/v1/groups/"+groupID+"/members/"+qa03ResourceMemberID(t, social), "qa03-owner", ""), http.StatusOK)
	if got := qa03Serve(t, social.sharing.Routes(), http.MethodGet, feedTarget+"?limit=1&cursor="+cursor, "qa03-member", ""); got.Code != http.StatusNotFound {
		t.Fatalf("post-removal page = %d, want 404", got.Code)
	}

	// Grants revoked racing copy saves: each save either wins before the
	// revoke or fails closed after it — never an error, never a second
	// copy of the same triple. Request keys are minted up front: UUID
	// failure must stay on the test goroutine, never in a worker.
	keys := make([]string, 0, 40)
	for i := 0; i < 40; i++ {
		keys = append(keys, qa03RequestID(t))
	}
	for r := 0; r < 4; r++ {
		wg.Add(1)
		go func(r int) {
			defer wg.Done()
			for i := 0; i < 10; i++ {
				response := qa03Serve(t, social.sharing.Routes(), http.MethodPost, "/v1/shared/copies", "qa03-member",
					`{"owner":`+qa03Quote(qa03Resource(social.owner))+`,"transactionId":`+qa03Quote(qa03SharedFuel)+`,"requestId":`+qa03Quote(keys[r*10+i])+`}`)
				if response.Code != http.StatusCreated && response.Code != http.StatusNotFound {
					t.Errorf("copy race = %d", response.Code)
					return
				}
			}
		}(r)
	}
	qa03Decode(t, qa03Serve(t, social.sharing.Routes(), http.MethodDelete, "/v1/shared/grants", "qa03-owner",
		`{"transactionId":`+qa03Quote(qa03SharedFuel)+`,"audienceType":"group","audienceId":`+qa03Quote(groupID)+`,"requestId":`+qa03Quote(qa03RequestID(t))+`}`), http.StatusOK)
	wg.Wait()
	model, err := social.memberSC.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	fuelCopies := 0
	for _, transaction := range model.Transactions {
		if transaction.Name == "Fuel" {
			fuelCopies++
		}
	}
	if fuelCopies > 1 {
		t.Fatalf("fuel copies = %d, want at most one per triple", fuelCopies)
	}
}
