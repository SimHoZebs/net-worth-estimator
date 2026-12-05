package analysis

import (
	"context"
	"testing"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func closingDayStamp(year int, month time.Month, day, hour, minute int) int64 {
	return time.Date(year, month, day, hour, minute, 0, 0, time.UTC).Unix()
}

func closingDayAccount() types.AnalysisAccount {
	return types.AnalysisAccount{
		AccountID: "bridge-card",
		LinkedID:  "model-card",
		Name:      "Chase Sapphire",
		Kind:      "credit_card",
		Checkpoints: []types.AnalysisCheckpoint{
			{ObservedAt: closingDayStamp(2026, time.March, 15, 23, 59), Balance: -700},
		},
	}
}

func closingDayTx(id, description, amount string, stamp int64) types.AnalysisTransaction {
	return closingDayTxStamps(id, description, amount, stamp, stamp)
}

func closingDayTxStamps(id, description, amount string, posted, occurred int64) types.AnalysisTransaction {
	return types.AnalysisTransaction{
		TransactionID: id,
		AccountID:     "bridge-card",
		Facts: types.TransactionFacts{
			Description: description,
			Amount:      amount,
			Currency:    "USD",
			PostedTime:  posted,
			OccurredAt:  occurred,
			Metadata:    map[string]string{},
		},
	}
}

func analyzeClosingDay(t *testing.T, account types.AnalysisAccount, transactions []types.AnalysisTransaction) []types.AnalysisDetection {
	t.Helper()
	result, err := (ClosingDay{}).Analyze(context.Background(), types.AnalysisSnapshot{
		Accounts:     []types.AnalysisAccount{account},
		Transactions: transactions,
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func closingDayCodes(finding types.AnalysisDetection) []string {
	codes := make([]string, 0, len(finding.Evidence))
	for _, evidence := range finding.Evidence {
		codes = append(codes, evidence.Code)
	}
	return codes
}

func TestClosingDayFullPayerOverThreeCyclesIsStrong(t *testing.T) {
	account := closingDayAccount()
	account.Checkpoints = []types.AnalysisCheckpoint{
		{ObservedAt: closingDayStamp(2026, time.January, 15, 23, 59), Balance: 0},
	}
	transactions := []types.AnalysisTransaction{
		closingDayTx("charge-a", "GROCERY", "-200.00", closingDayStamp(2026, time.January, 20, 12, 0)),
		closingDayTx("charge-b", "GROCERY", "-300.00", closingDayStamp(2026, time.February, 5, 12, 0)),
		closingDayTx("charge-feb15", "COFFEE", "-7.00", closingDayStamp(2026, time.February, 15, 6, 0)),
		closingDayTx("charge-feb16", "COFFEE", "-11.00", closingDayStamp(2026, time.February, 16, 6, 0)),
		closingDayTx("charge-feb17", "COFFEE", "-13.00", closingDayStamp(2026, time.February, 17, 6, 0)),
		closingDayTx("pay-feb", "PAYMENT RECEIVED", "507.00", closingDayStamp(2026, time.February, 18, 12, 0)),
		closingDayTx("charge-mar10", "GROCERY", "-100.00", closingDayStamp(2026, time.March, 10, 12, 0)),
		closingDayTx("charge-mar15", "COFFEE", "-3.00", closingDayStamp(2026, time.March, 15, 6, 0)),
		closingDayTx("charge-mar16", "COFFEE", "-5.00", closingDayStamp(2026, time.March, 16, 6, 0)),
		closingDayTx("charge-mar17", "COFFEE", "-7.00", closingDayStamp(2026, time.March, 17, 6, 0)),
		closingDayTx("pay-mar", "CARD PAYMENT", "127.00", closingDayStamp(2026, time.March, 20, 12, 0)),
		closingDayTx("charge-apr10", "GROCERY", "-200.00", closingDayStamp(2026, time.April, 10, 12, 0)),
		closingDayTx("charge-apr15", "COFFEE", "-2.00", closingDayStamp(2026, time.April, 15, 6, 0)),
		closingDayTx("charge-apr16", "COFFEE", "-4.00", closingDayStamp(2026, time.April, 16, 6, 0)),
		closingDayTx("pay-apr", "PAYMENT RECEIVED", "214.00", closingDayStamp(2026, time.April, 18, 12, 0)),
		// A same-amount foreign-currency payment must not match.
		{TransactionID: "pay-eur", AccountID: "bridge-card", Facts: types.TransactionFacts{
			Description: "PAYMENT RECEIVED", Amount: "507.00", Currency: "EUR",
			PostedTime: closingDayStamp(2026, time.February, 18, 12, 0), OccurredAt: closingDayStamp(2026, time.February, 18, 12, 0),
		}},
	}
	result := analyzeClosingDay(t, account, transactions)
	if len(result) != 1 {
		t.Fatalf("result=%+v", result)
	}
	finding := result[0]
	if finding.Kind != ClosingDayType || finding.AccountID != "model-card" || finding.Strength != "strong" {
		t.Fatalf("finding=%+v", finding)
	}
	if finding.ClosingDay == nil || *finding.ClosingDay != 15 {
		t.Fatalf("day=%+v", finding.ClosingDay)
	}
	if finding.TransactionID != "charge-a" {
		t.Fatalf("anchor=%q want smallest transaction ID", finding.TransactionID)
	}
	codes := closingDayCodes(finding)
	for _, code := range codes {
		if code != "closing-day.payment-match" {
			t.Fatalf("codes=%v", codes)
		}
	}
	if len(codes) != 3 {
		t.Fatalf("codes=%v want three payment matches", codes)
	}
	for _, evidence := range finding.Evidence {
		if len(evidence.Reason) == 0 || len(evidence.TransactionIDs) != 1 {
			t.Fatalf("empty evidence basis: %+v", evidence)
		}
	}
}

func TestClosingDayFlatBalanceTieBrokenBySecondCycle(t *testing.T) {
	account := closingDayAccount()
	transactions := []types.AnalysisTransaction{
		closingDayTx("pay-apr", "PAYMENT RECEIVED", "700.00", closingDayStamp(2026, time.April, 18, 12, 0)),
		closingDayTx("charge-may", "GROCERY", "-300.00", closingDayStamp(2026, time.May, 10, 12, 0)),
		closingDayTx("charge-late", "COFFEE", "-7.00", closingDayStamp(2026, time.May, 15, 0, 15)),
		closingDayTx("pay-may", "PAYMENT RECEIVED", "307.00", closingDayStamp(2026, time.May, 16, 0, 30)),
	}
	result := analyzeClosingDay(t, account, transactions)
	if len(result) != 1 {
		t.Fatalf("result=%+v", result)
	}
	if result[0].ClosingDay == nil || *result[0].ClosingDay != 15 || result[0].Strength != "strong" {
		t.Fatalf("finding=%+v", result[0])
	}
}

func TestClosingDayAmbiguousIsNoFinding(t *testing.T) {
	account := closingDayAccount()
	transactions := []types.AnalysisTransaction{
		closingDayTx("pay-apr", "PAYMENT RECEIVED", "700.00", closingDayStamp(2026, time.April, 18, 12, 0)),
	}
	if result := analyzeClosingDay(t, account, transactions); len(result) != 0 {
		t.Fatalf("ambiguous result=%+v", result)
	}
}

func TestClosingDayOneCycleIsModerate(t *testing.T) {
	account := closingDayAccount()
	transactions := []types.AnalysisTransaction{
		closingDayTx("charge-mar", "GROCERY", "-100.00", closingDayStamp(2026, time.March, 20, 12, 0)),
		closingDayTx("charge-apr", "COFFEE", "-7.00", closingDayStamp(2026, time.April, 15, 0, 15)),
		closingDayTx("pay-apr", "PAYMENT RECEIVED", "807.00", closingDayStamp(2026, time.April, 16, 0, 30)),
	}
	result := analyzeClosingDay(t, account, transactions)
	if len(result) != 1 {
		t.Fatalf("result=%+v", result)
	}
	if result[0].ClosingDay == nil || *result[0].ClosingDay != 15 || result[0].Strength != "moderate" {
		t.Fatalf("finding=%+v", result[0])
	}
}

func TestClosingDayIgnoresRefundsAndPartialPayments(t *testing.T) {
	account := closingDayAccount()
	transactions := []types.AnalysisTransaction{
		closingDayTx("charge-mar", "GROCERY", "-100.00", closingDayStamp(2026, time.March, 20, 12, 0)),
		closingDayTx("charge-apr", "COFFEE", "-7.00", closingDayStamp(2026, time.April, 15, 0, 15)),
		// A refund after the close and a partial payment after the close
		// must not explain a cycle: the refund carries a marker and the
		// partial payment matches no owed balance.
		closingDayTx("refund", "REFUND ISSUED", "807.00", closingDayStamp(2026, time.April, 16, 12, 0)),
		closingDayTx("partial", "PAYMENT RECEIVED", "100.00", closingDayStamp(2026, time.April, 17, 12, 0)),
		closingDayTx("pay-apr", "PAYMENT RECEIVED", "807.00", closingDayStamp(2026, time.April, 16, 0, 30)),
	}
	result := analyzeClosingDay(t, account, transactions)
	if len(result) != 1 {
		t.Fatalf("result=%+v", result)
	}
	if result[0].ClosingDay == nil || *result[0].ClosingDay != 15 {
		t.Fatalf("finding=%+v", result[0])
	}
	for _, evidence := range result[0].Evidence {
		for _, id := range evidence.TransactionIDs {
			if id == "refund" || id == "partial" {
				t.Fatalf("refund or partial payment explained a cycle: %+v", result[0])
			}
		}
	}
}

func TestClosingDayInterestOnlyRevolverFindsDay(t *testing.T) {
	account := closingDayAccount()
	account.Checkpoints = nil
	transactions := []types.AnalysisTransaction{
		closingDayTx("int-jan", "INTEREST CHARGE", "-25.00", closingDayStamp(2026, time.January, 15, 12, 0)),
		closingDayTx("int-feb", "PURCHASE INTEREST", "-30.00", closingDayStamp(2026, time.February, 15, 12, 0)),
	}
	result := analyzeClosingDay(t, account, transactions)
	if len(result) != 1 {
		t.Fatalf("result=%+v", result)
	}
	if result[0].ClosingDay == nil || *result[0].ClosingDay != 15 || result[0].Strength != "strong" {
		t.Fatalf("finding=%+v", result[0])
	}
	for _, code := range closingDayCodes(result[0]) {
		if code != "closing-day.interest-charge" {
			t.Fatalf("codes=%v", closingDayCodes(result[0]))
		}
	}
}

func TestClosingDayFebruaryClampingFindsThirtyOne(t *testing.T) {
	account := closingDayAccount()
	account.Checkpoints = nil
	transactions := []types.AnalysisTransaction{
		closingDayTx("int-jan", "FINANCE CHARGE", "-25.00", closingDayStamp(2026, time.January, 31, 12, 0)),
		closingDayTx("int-feb", "FINANCE CHARGE", "-30.00", closingDayStamp(2026, time.February, 28, 12, 0)),
	}
	result := analyzeClosingDay(t, account, transactions)
	if len(result) != 1 {
		t.Fatalf("result=%+v", result)
	}
	if result[0].ClosingDay == nil || *result[0].ClosingDay != 31 {
		t.Fatalf("finding=%+v", result[0])
	}
}

func TestClosingDayUnknownAmountSkipsClose(t *testing.T) {
	account := closingDayAccount()
	transactions := []types.AnalysisTransaction{
		closingDayTx("charge-mar", "GROCERY", "-100.00", closingDayStamp(2026, time.March, 20, 12, 0)),
		closingDayTx("mystery", "GROCERY", "NaN", closingDayStamp(2026, time.April, 10, 12, 0)),
		closingDayTx("pay-apr", "PAYMENT RECEIVED", "800.00", closingDayStamp(2026, time.April, 18, 12, 0)),
	}
	// The April close replays through the unparseable row, so it stays
	// unknown and no other cycle explains a day.
	if result := analyzeClosingDay(t, account, transactions); len(result) != 0 {
		t.Fatalf("unknown-amount result=%+v", result)
	}
}

func TestClosingDayKnownZeroKeepsCloseKnown(t *testing.T) {
	account := closingDayAccount()
	transactions := []types.AnalysisTransaction{
		closingDayTx("charge-mar", "GROCERY", "-100.00", closingDayStamp(2026, time.March, 20, 12, 0)),
		closingDayTx("zero-adj", "BALANCE ADJUSTMENT", "0.00", closingDayStamp(2026, time.April, 10, 12, 0)),
		closingDayTx("zero-interest", "INTEREST CHARGE", "0.00", closingDayStamp(2026, time.April, 10, 12, 0)),
		closingDayTx("charge-apr", "COFFEE", "-7.00", closingDayStamp(2026, time.April, 15, 0, 15)),
		closingDayTx("pay-apr", "PAYMENT RECEIVED", "807.00", closingDayStamp(2026, time.April, 16, 0, 30)),
	}
	result := analyzeClosingDay(t, account, transactions)
	if len(result) != 1 {
		t.Fatalf("result=%+v", result)
	}
	if result[0].ClosingDay == nil || *result[0].ClosingDay != 15 || result[0].Strength != "moderate" {
		t.Fatalf("finding=%+v", result[0])
	}
	for _, evidence := range result[0].Evidence {
		for _, id := range evidence.TransactionIDs {
			if id == "zero-adj" || id == "zero-interest" {
				t.Fatalf("zero-amount row explained a cycle: %+v", result[0])
			}
		}
	}
}

func TestClosingDayAttributionFollowsLaterInstant(t *testing.T) {
	account := closingDayAccount()
	transactions := []types.AnalysisTransaction{
		closingDayTx("charge-mar", "GROCERY", "-100.00", closingDayStamp(2026, time.March, 20, 12, 0)),
		// Posted April 14 but occurred April 16: the later instant settles
		// it, so it falls after the April 15 close and stays out of the
		// replayed balance. Attributing the earlier stamp would add $50 to
		// the close and lose the payment match.
		closingDayTxStamps("late-posting", "GROCERY", "-50.00",
			closingDayStamp(2026, time.April, 14, 12, 0), closingDayStamp(2026, time.April, 16, 12, 0)),
		closingDayTx("charge-apr", "COFFEE", "-7.00", closingDayStamp(2026, time.April, 15, 0, 15)),
		closingDayTx("pay-apr", "PAYMENT RECEIVED", "807.00", closingDayStamp(2026, time.April, 16, 0, 30)),
	}
	result := analyzeClosingDay(t, account, transactions)
	if len(result) != 1 {
		t.Fatalf("result=%+v", result)
	}
	if result[0].ClosingDay == nil || *result[0].ClosingDay != 15 || result[0].Strength != "moderate" {
		t.Fatalf("finding=%+v", result[0])
	}
}

func TestClosingDayCashAccountWithoutSignalsIsIgnored(t *testing.T) {
	account := closingDayAccount()
	account.Kind = "cash"
	account.Name = "Local Corner Bank"
	transactions := []types.AnalysisTransaction{
		closingDayTx("pay-apr", "PAYMENT RECEIVED", "700.00", closingDayStamp(2026, time.April, 18, 12, 0)),
	}
	if result := analyzeClosingDay(t, account, transactions); len(result) != 0 {
		t.Fatalf("cash result=%+v", result)
	}
}

func TestClosingDayCandidateWithoutDeclaredKind(t *testing.T) {
	for _, mutate := range []struct {
		name   string
		change func(*types.AnalysisAccount)
	}{
		{"bridge type", func(account *types.AnalysisAccount) { account.ExtraType = "credit_card" }},
		{"debt-like", func(account *types.AnalysisAccount) { account.DebtLike = true }},
	} {
		t.Run(mutate.name, func(t *testing.T) {
			account := closingDayAccount()
			account.Kind = "cash"
			account.Name = "Local Corner Bank"
			mutate.change(&account)
			transactions := []types.AnalysisTransaction{
				closingDayTx("charge-mar", "GROCERY", "-100.00", closingDayStamp(2026, time.March, 20, 12, 0)),
				closingDayTx("charge-apr", "COFFEE", "-7.00", closingDayStamp(2026, time.April, 15, 0, 15)),
				closingDayTx("pay-apr", "PAYMENT RECEIVED", "807.00", closingDayStamp(2026, time.April, 16, 0, 30)),
			}
			result := analyzeClosingDay(t, account, transactions)
			if len(result) != 1 {
				t.Fatalf("result=%+v", result)
			}
			if result[0].ClosingDay == nil || *result[0].ClosingDay != 15 {
				t.Fatalf("finding=%+v", result[0])
			}
		})
	}
}

func TestClosingDayDisagreementEvidence(t *testing.T) {
	account := closingDayAccount()
	stored := 20
	account.ClosingDay = &stored
	transactions := []types.AnalysisTransaction{
		closingDayTx("charge-mar", "GROCERY", "-100.00", closingDayStamp(2026, time.March, 20, 12, 0)),
		closingDayTx("charge-apr", "COFFEE", "-7.00", closingDayStamp(2026, time.April, 15, 0, 15)),
		closingDayTx("pay-apr", "PAYMENT RECEIVED", "807.00", closingDayStamp(2026, time.April, 16, 0, 30)),
	}
	result := analyzeClosingDay(t, account, transactions)
	if len(result) != 1 {
		t.Fatalf("result=%+v", result)
	}
	if result[0].ClosingDay == nil || *result[0].ClosingDay != 15 {
		t.Fatalf("finding=%+v", result[0])
	}
	found := false
	for _, evidence := range result[0].Evidence {
		if evidence.Code == "closing-day.disagrees" {
			found = true
			if len(evidence.Reason) == 0 || len(evidence.TransactionIDs) == 0 {
				t.Fatalf("empty disagreement basis: %+v", evidence)
			}
		}
	}
	if !found {
		t.Fatalf("disagreement missing: %+v", result[0])
	}
}

func TestClosingDayPendingRowsNeverExplain(t *testing.T) {
	account := closingDayAccount()
	pending := closingDayTx("pay-apr", "PAYMENT RECEIVED", "700.00", closingDayStamp(2026, time.April, 18, 12, 0))
	pending.Pending = true
	if result := analyzeClosingDay(t, account, []types.AnalysisTransaction{pending}); len(result) != 0 {
		t.Fatalf("pending result=%+v", result)
	}
}
