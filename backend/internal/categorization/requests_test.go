package categorization

import (
	"strings"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func kindsOf(requests []types.AnalysisJudgmentInput) map[string]bool {
	kinds := map[string]bool{}
	for _, request := range requests {
		kinds[request.Kind] = true
	}
	return kinds
}

func TestCategoryJudgmentRequestsAreDeterministic(t *testing.T) {
	input := Input{
		TransactionID: "txn-one",
		Name:          "WHOLE FOODS MARKET",
		Direction:     "out",
		Facts:         &types.TransactionFacts{Description: "GROCERY", Amount: "-42.00", Currency: "USD"},
	}
	first := CategoryJudgmentRequests(input)
	second := CategoryJudgmentRequests(input)
	if len(first) == 0 {
		t.Fatal("expected at least one request")
	}
	if len(first) != len(second) {
		t.Fatalf("lengths differ: %d vs %d", len(first), len(second))
	}
	for index := range first {
		if first[index].ID != second[index].ID {
			t.Fatalf("request %d IDs differ: %s vs %s", index, first[index].ID, second[index].ID)
		}
	}
}

func TestCategoryJudgmentRequestsEmitGroupKindsOnly(t *testing.T) {
	// The learner keeps judging the 16 group kinds; leaves never appear as
	// request kinds, even for descriptors the keyword classifier leaves.
	groups := map[string]bool{}
	for _, key := range types.CategoryKeys {
		groups["category:"+key] = true
	}
	for _, input := range []Input{
		{TransactionID: "g1", Name: "SHELL OIL NETFLIX WHOLE FOODS AMAZON PAYROLL", Direction: "out"},
		{TransactionID: "g2", Name: "ZELLE TRANSFER WALGREENS BILT RENT", Direction: "in"},
	} {
		for _, request := range CategoryJudgmentRequests(input) {
			if !groups[request.Kind] {
				t.Fatalf("request kind %q is not a group kind", request.Kind)
			}
		}
	}
}

func TestCategoryJudgmentRequestsGateOnDirection(t *testing.T) {
	inflow := CategoryJudgmentRequests(Input{TransactionID: "in", Name: "ONLINE TRANSFER", Direction: "in"})
	kinds := kindsOf(inflow)
	if kinds["category:TRANSFER_OUT"] {
		t.Fatalf("inflow emitted TRANSFER_OUT: %+v", kinds)
	}
	if !kinds["category:TRANSFER_IN"] {
		t.Fatalf("inflow missed TRANSFER_IN: %+v", kinds)
	}
	outflow := CategoryJudgmentRequests(Input{TransactionID: "out", Name: "ACME PAYROLL", Direction: "out"})
	kinds = kindsOf(outflow)
	if kinds["category:INCOME"] || kinds["category:TRANSFER_IN"] {
		t.Fatalf("outflow emitted inflow kinds: %+v", kinds)
	}
}

func TestCategoryJudgmentRequestsPrefilterBound(t *testing.T) {
	requests := CategoryJudgmentRequests(Input{TransactionID: "plain", Name: "XYZ", Direction: "out"})
	if len(requests) != 0 {
		t.Fatalf("signal-free transaction emitted %d requests", len(requests))
	}
}

func TestCategoryJudgmentRequestsCarryEvidence(t *testing.T) {
	requests := CategoryJudgmentRequests(Input{
		TransactionID: "txn-evidence",
		Name:          "SHELL OIL",
		Direction:     "out",
		Facts:         &types.TransactionFacts{Amount: "not-a-number", Currency: "USD"},
	})
	if len(requests) != 1 || requests[0].Kind != "category:TRANSPORTATION" {
		t.Fatalf("requests=%+v", requests)
	}
	request := requests[0]
	if request.Pattern.OccurrenceCount != 1 || request.Pattern.Direction != "outflow" {
		t.Fatalf("pattern=%+v", request.Pattern)
	}
	if request.Pattern.TypicalAmount != "0" {
		t.Fatalf("unparsable amount kept: %q", request.Pattern.TypicalAmount)
	}
	if request.Question.SuggestWithoutSignal || len(request.Question.RequiredSignals) != 0 {
		t.Fatalf("question=%+v", request.Question)
	}
	if len(request.Samples) != 1 {
		t.Fatalf("samples=%+v", request.Samples)
	}
	long := strings.Repeat("x", 300)
	requests = CategoryJudgmentRequests(Input{TransactionID: "txn-long", Name: "SHELL " + long, Direction: "out"})
	if merchant := requests[0].Pattern.Merchant; len([]rune(merchant)) != 256 {
		t.Fatalf("merchant length=%d", len([]rune(merchant)))
	}
}

// TestCategoryJudgmentRequestsBankFeesAreOutflowOnly covers the fee
// descriptors the learner now hears: both emit category:BANK_FEES on an
// outflow, and neither may emit it on an inflow, because BANK_FEES is
// money-out only in CategoryQuestion.
func TestCategoryJudgmentRequestsBankFeesAreOutflowOnly(t *testing.T) {
	for _, name := range []string{"ANNUAL MEMBERSHIP FEE", "LATE FEE"} {
		outflow := CategoryJudgmentRequests(Input{TransactionID: "fee-out", Name: name, Direction: "out", Facts: &types.TransactionFacts{Description: name, Amount: "-10.00", Currency: "USD"}})
		if !kindsOf(outflow)["category:BANK_FEES"] {
			t.Fatalf("outflow %q emitted %+v, want category:BANK_FEES", name, kindsOf(outflow))
		}
		inflow := CategoryJudgmentRequests(Input{TransactionID: "fee-in", Name: name, Direction: "in", Facts: &types.TransactionFacts{Description: name, Amount: "10.00", Currency: "USD"}})
		if kindsOf(inflow)["category:BANK_FEES"] {
			t.Fatalf("inflow %q emitted category:BANK_FEES, must not", name)
		}
	}
}

func TestCategoryJudgmentRequestsAbsNormalizeSignedAmounts(t *testing.T) {
	requests := CategoryJudgmentRequests(Input{
		TransactionID: "txn-signed",
		Name:          "SHELL OIL",
		Direction:     "out",
		Facts:         &types.TransactionFacts{Description: "GAS", Amount: "-42.00", Currency: "USD"},
	})
	if len(requests) != 1 || requests[0].Kind != "category:TRANSPORTATION" {
		t.Fatalf("requests=%+v", requests)
	}
	// Bank amounts are signed; the learner evidence layer requires a
	// non-negative magnitude, so the builder emits the absolute value.
	if requests[0].Pattern.TypicalAmount != "42.00" {
		t.Fatalf("signed amount kept: %q", requests[0].Pattern.TypicalAmount)
	}
}

// TestCategoryJudgmentRequestsPhase0Signals covers the same substring traps
// and Phase 0 carve-outs in the ML descriptor signals: a trap word inside a
// longer word emits no signal for the trapped kind, and the carve-outs emit
// only the intended kind.
func TestCategoryJudgmentRequestsPhase0Signals(t *testing.T) {
	cases := []struct {
		name    string
		input   Input
		present string
		absent  []string
	}{
		{name: "SPAXX dividend", input: Input{TransactionID: "sig-spaxx-in", Name: "DIVIDEND RECEIVED FIDELITY GOVERNMENT MONEY MARKET (SPAXX)", Direction: "in"}, present: "category:INCOME", absent: []string{"category:PERSONAL_CARE"}},
		{name: "SPAXX reinvestment", input: Input{TransactionID: "sig-spaxx-out", Name: "REINVESTMENT FIDELITY GOVERNMENT MONEY MARKET (SPAXX)", Direction: "out"}, absent: []string{"category:PERSONAL_CARE"}},
		{name: "FIRST WATCH", input: Input{TransactionID: "sig-first", Name: "FIRST WATCH 0166 PAT", Direction: "out"}, absent: []string{"category:GOVERNMENT_AND_NON_PROFIT"}},
		{name: "estimated taxes", input: Input{TransactionID: "sig-taxes", Name: "ESTIMATED TAXES", Direction: "out"}, present: "category:GOVERNMENT_AND_NON_PROFIT"},
		{name: "taxi cab", input: Input{TransactionID: "sig-taxi", Name: "YELLOW TAXI CAB", Direction: "out"}, absent: []string{"category:GOVERNMENT_AND_NON_PROFIT"}},
		{name: "Metropolis Parking", input: Input{TransactionID: "sig-parking", Name: "METROPOLIS PARKING", Direction: "out"}, present: "category:TRANSPORTATION"},
		{name: "Metropolis alone", input: Input{TransactionID: "sig-metropolis", Name: "METROPOLIS", Direction: "out"}, absent: []string{"category:TRANSPORTATION"}},
		{name: "Valley Metro", input: Input{TransactionID: "sig-metro", Name: "VALLEY METRO MOBILE", Direction: "out"}, present: "category:TRANSPORTATION"},
		{name: "Amazon web services", input: Input{TransactionID: "sig-aws", Name: "Amazon web services", Direction: "out"}, present: "category:GENERAL_SERVICES", absent: []string{"category:GENERAL_MERCHANDISE"}},
		{name: "Amazon deposit inflow", input: Input{TransactionID: "sig-amzn-dep", Name: "Amazon Developme PAYMENTS", Direction: "in", Facts: &types.TransactionFacts{Description: "Amazon Developme PAYMENTS", Payee: "Amazon Deposit", Amount: "1.00", Currency: "USD"}}, present: "category:INCOME", absent: []string{"category:GENERAL_MERCHANDISE"}},
		{name: "Amazon payments inflow", input: Input{TransactionID: "sig-amzn-pays", Name: "Amazon Developme PAYMENTS", Direction: "in"}, present: "category:INCOME", absent: []string{"category:GENERAL_MERCHANDISE"}},
		{name: "bare AWS token", input: Input{TransactionID: "sig-aws-token", Name: "AMAZON AWS CHARGE", Direction: "out"}, present: "category:GENERAL_SERVICES", absent: []string{"category:GENERAL_MERCHANDISE"}},
		{name: "Amazon shopping outflow", input: Input{TransactionID: "sig-amzn-shop", Name: "AMAZON MKTPL", Direction: "out"}, present: "category:GENERAL_MERCHANDISE"},
		{name: "Safeway Fuel", input: Input{TransactionID: "sig-sw-fuel", Name: "SAFEWAY FUEL3613", Direction: "out"}, present: "category:TRANSPORTATION", absent: []string{"category:FOOD_AND_DRINK"}},
		{name: "Safeway store", input: Input{TransactionID: "sig-sw-store", Name: "SAFEWAY STORE", Direction: "out"}, present: "category:FOOD_AND_DRINK", absent: []string{"category:TRANSPORTATION"}},
		{name: "Costco by Instacart", input: Input{TransactionID: "sig-costco", Name: "COSTCO BY INSTACART", Direction: "out"}, present: "category:FOOD_AND_DRINK", absent: []string{"category:GENERAL_MERCHANDISE"}},
		{name: "payment to card", input: Input{TransactionID: "sig-cardpay", Name: "Payment to Chase card ending in 1234", Direction: "out"}, present: "category:TRANSFER_OUT"},
		{name: "Sallie Mae autopay", input: Input{TransactionID: "sig-sallie", Name: "SALLIE MAE BANK AUTOPAY", Direction: "out"}, present: "category:LOAN_PAYMENTS"},
		{name: "non-loan autopay", input: Input{TransactionID: "sig-phone-ap", Name: "PHONE AUTOPAY", Direction: "out"}, absent: []string{"category:LOAN_PAYMENTS"}},
		{name: "SoFi ACH payment", input: Input{TransactionID: "sig-sofi", Name: "Sofi Achpayment PPD", Direction: "out"}, present: "category:TRANSFER_OUT"},
		{name: "contribution inflow", input: Input{TransactionID: "sig-contrib", Name: "contribution", Direction: "in"}, absent: []string{"category:INCOME", "category:TRANSFER_IN"}},
	}
	for _, tc := range cases {
		input := tc.input
		if input.Facts == nil {
			input.Facts = &types.TransactionFacts{Description: input.Name, Amount: "-1.00", Currency: "USD"}
			if input.Direction == "in" {
				input.Facts.Amount = "1.00"
			}
		}
		kinds := kindsOf(CategoryJudgmentRequests(input))
		if tc.present != "" && !kinds[tc.present] {
			t.Fatalf("%s emitted %+v, want %s", tc.name, kinds, tc.present)
		}
		for _, absent := range tc.absent {
			if kinds[absent] {
				t.Fatalf("%s emitted %s, must not: %+v", tc.name, absent, kinds)
			}
		}
	}
}

func TestCategoryJudgmentRequestsReviewedVocabulary(t *testing.T) {
	cases := []struct {
		name      string
		direction string
		amount    string
		want      string
		absent    string
	}{
		{"QFC #5881", "out", "-33.00", "category:FOOD_AND_DRINK", ""},
		{"LIME*PASS 3DTM", "out", "-9.95", "category:TRANSPORTATION", ""},
		{"ORC*REGIONAL 4", "out", "-10.00", "category:TRANSPORTATION", ""},
		{"OPENAI *CHATGPT SUBSCR", "out", "-20.00", "category:GENERAL_SERVICES", ""},
		{"Payment Thank You-Mobile", "in", "150.00", "category:TRANSFER_IN", ""},
		{"BANK OF AMERICA ACCTVERIFY PPD ID: 9088871070", "in", "0.12", "category:TRANSFER_IN", ""},
		{"WA DOL LIC & REG 11241", "out", "-45.00", "category:GOVERNMENT_AND_NON_PROFIT", ""},
		{"TM *TICKETMASTER", "out", "-60.00", "category:ENTERTAINMENT", ""},
		{"PROG DIRECT INS PREM", "out", "-100.00", "category:GENERAL_SERVICES", ""},
		{"HOMETOWN BOOK STORE", "out", "-10.00", "category:GENERAL_MERCHANDISE", ""},
		// BOOKS and LIME2 show the whole-token tightening of the one-sided
		// padded needles: the BOOK and LIME tokens inside longer tokens no
		// longer emit their signals.
		{"HOMETOWN BOOKS", "out", "-10.00", "", "category:GENERAL_MERCHANDISE"},
		{"LIME2 RIDE", "out", "-5.00", "", "category:TRANSPORTATION"},
	}
	for _, tc := range cases {
		requests := CategoryJudgmentRequests(Input{
			TransactionID: "vocab-" + tc.name,
			Name:          tc.name,
			Direction:     tc.direction,
			Facts:         &types.TransactionFacts{Description: tc.name, Amount: tc.amount, Currency: "USD"},
		})
		kinds := kindsOf(requests)
		if tc.want != "" && !kinds[tc.want] {
			t.Fatalf("%s emitted %+v, want %s", tc.name, kinds, tc.want)
		}
		if tc.absent != "" && kinds[tc.absent] {
			t.Fatalf("%s emitted %s, must not: %+v", tc.name, tc.absent, kinds)
		}
	}
}
