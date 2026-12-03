package simplefin

// One synthetic connection for all tests; production requires the Bridge's real conn_id.
const testConnID = "conn-test"

func testAccountKey(accountID string) string {
	return AccountKey(testConnID, accountID)
}
