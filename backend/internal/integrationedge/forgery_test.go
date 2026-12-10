package integrationedge

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// Forged owner, transaction, account, and group IDs on every cross-user
// route. The attempts themselves run here; the kept assertion is their
// invariant: nothing forged may write a row. Real SQLite store and real
// production routers over real HTTP; the only stand-in is identity (no
// OIDC round trip).
func TestIntegrationEdgeForgedIDs_RealSQLite_RealHTTP(t *testing.T) {
	world := advSetup(t)
	if world.groupID == "" {
		t.Skip("needs the group identity set")
	}
	day := int64(1781524800)
	forgeRow := advMustTransaction(t, world.ownerSC, "Real row", "77.00", day)
	if _, err := world.db.GrantSharedTransaction(world.owner, forgeRow, "group", world.groupID, advRequestID(t)); err != nil {
		t.Fatal(err)
	}
	forgedOwner := "user:" + strings.Repeat("0", 64)
	forgedTransaction := "01900000-0000-7000-8000-0000000000ff"
	forgedGroup := uuid.NewString()

	// Forged-owner and forged-transaction reads, a forged-owner copy, a
	// forged-group feed, a stranger feed, a forged inbox accept, and a
	// grant for another owner's row: every attempt runs against the
	// recipient, and none may write.
	advServe(t, world.sharing.Routes(), http.MethodGet,
		"/v1/shared/transactions/"+advResource(forgedOwner)+"/"+forgedTransaction, world.secondSubject, "")
	advServe(t, world.sharing.Routes(), http.MethodGet,
		"/v1/shared/transactions/"+advResource(world.owner)+"/"+forgedTransaction, world.secondSubject, "")
	advServe(t, world.sharing.Routes(), http.MethodPost, "/v1/shared/copies", world.secondSubject,
		`{"owner":`+advQuote(advResource(forgedOwner))+`,"transactionId":`+advQuote(forgeRow)+`,"requestId":`+advQuote(advRequestID(t))+`}`)
	advServe(t, world.sharing.Routes(), http.MethodGet, "/v1/shared/groups/"+forgedGroup+"/feed", world.secondSubject, "")
	stranger := "adv-stranger-" + advRequestID(t)
	advServe(t, world.sharing.Routes(), http.MethodGet, "/v1/shared/groups/"+world.groupID+"/feed", stranger, "")
	advServe(t, world.inbox.Routes(), http.MethodPost, "/v1/inbox/shares/accept", world.secondSubject,
		`{"owner":`+advQuote(advResource(forgedOwner))+`,"transactionId":`+advQuote(forgedTransaction)+`}`)
	advServe(t, world.sharing.Routes(), http.MethodPost, "/v1/shared/grants", world.secondSubject,
		`{"transactionId":`+advQuote(forgeRow)+`,"audienceType":"group","audienceId":`+advQuote(world.groupID)+`,"requestId":`+advQuote(advRequestID(t))+`}`)

	// No forged attempt wrote anything: the recipient model stays empty.
	model, err := world.secondSC.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	if len(model.Transactions) != 0 {
		t.Fatalf("recipient transactions = %d after forged attempts, want none", len(model.Transactions))
	}
}
