package categorization

import (
	"context"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func TestKeywordClassifierRecognizesCommonInputs(t *testing.T) {
	cases := []struct {
		name       string
		input      Input
		expected   string
		recognized bool
	}{
		{name: "payroll inflow", input: Input{TransactionID: "pay", Name: "ACME PAYROLL", Direction: "in"}, expected: types.CategoryIncome, recognized: true},
		{name: "grocery", input: Input{TransactionID: "food", Name: "WHOLE FOODS MARKET", Direction: "out"}, expected: types.CategoryFoodAndDrink, recognized: true},
		{name: "fuel", input: Input{TransactionID: "gas", Name: "SHELL OIL", Direction: "out"}, expected: types.CategoryTransportation, recognized: true},
		{name: "installment provider", input: Input{TransactionID: "bnpl", Name: "KLARNA PAY IN 4", Direction: "out"}, expected: types.CategoryLoanPayments, recognized: true},
		{name: "subscription", input: Input{TransactionID: "tv", Name: "NETFLIX", Direction: "out"}, expected: types.CategoryEntertainment, recognized: true},
		{name: "transfer", input: Input{TransactionID: "move", Name: "ONLINE TRANSFER", Direction: "out"}, expected: types.CategoryTransferOut, recognized: true},
		{name: "transfer in", input: Input{TransactionID: "move-in", Name: "ONLINE TRANSFER", Direction: "in"}, expected: types.CategoryTransferIn, recognized: true},
		{name: "unknown", input: Input{TransactionID: "unknown", Name: "LOCAL SHOP", Direction: "out"}, expected: "", recognized: false},
	}
	classifier := KeywordClassifier{}
	inputs := make([]Input, len(cases))
	for index, item := range cases {
		inputs[index] = item.input
	}
	results, err := classifier.Classify(context.Background(), inputs)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range cases {
		got, ok := results[item.input.TransactionID]
		if !ok {
			t.Fatalf("%s: missing explicit outcome", item.name)
		}
		if item.recognized {
			if got.Category != item.expected || got.Outcome != OutcomeAssigned {
				t.Fatalf("%s: got %+v; want %q, assigned", item.name, got, item.expected)
			}
			if got.Producer != (KeywordClassifier{}).Version() {
				t.Fatalf("%s: producer=%q", item.name, got.Producer)
			}
		} else if got.Outcome != OutcomeEvaluated || got.Category != "" {
			t.Fatalf("%s: got %+v; want terminal evaluated miss", item.name, got)
		}
	}
}

func TestKeywordClassifierUsesSourceEvidence(t *testing.T) {
	classifier := KeywordClassifier{}
	results, err := classifier.Classify(context.Background(), []Input{{
		TransactionID: "one",
		Name:          "CARD PURCHASE",
		Direction:     "out",
		Facts: &types.TransactionFacts{
			Metadata: map[string]string{"merchant_name": "TRADER JOES"},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if results["one"].Category != types.CategoryFoodAndDrink {
		t.Fatalf("results=%+v", results)
	}
}

// TestKeywordClassifierPhase0SubstringTraps covers the production substring
// traps: a needle inside a longer unrelated word must not fire, while the
// bare word still does.
func TestKeywordClassifierPhase0SubstringTraps(t *testing.T) {
	cases := []struct {
		name       string
		input      Input
		expected   string
		recognized bool
	}{
		{name: "SPAXX reinvestment is not personal care", input: Input{TransactionID: "spaxx-out", Name: "REINVESTMENT FIDELITY GOVERNMENT MONEY MARKET (SPAXX)", Direction: "out"}},
		{name: "SPAXX dividend inflow is income", input: Input{TransactionID: "spaxx-in", Name: "DIVIDEND RECEIVED FIDELITY GOVERNMENT MONEY MARKET (SPAXX)", Direction: "in"}, expected: types.CategoryIncome, recognized: true},
		{name: "day spa is personal care", input: Input{TransactionID: "spa", Name: "DAY SPA", Direction: "out"}, expected: types.CategoryPersonalCare, recognized: true},
		{name: "FIRST WATCH is not government", input: Input{TransactionID: "first", Name: "FIRST WATCH 0166 PAT", Direction: "out"}},
		{name: "IRS payment is government", input: Input{TransactionID: "irs", Name: "IRS PAYMENT", Direction: "out"}, expected: types.CategoryGovernmentAndNonProfit, recognized: true},
		{name: "taxes are government", input: Input{TransactionID: "taxes", Name: "ESTIMATED TAXES", Direction: "out"}, expected: types.CategoryGovernmentAndNonProfit, recognized: true},
		{name: "tax payment due is government", input: Input{TransactionID: "taxpay", Name: "TAX PAYMENT DUE", Direction: "out"}, expected: types.CategoryGovernmentAndNonProfit, recognized: true},
		{name: "tax payments are government", input: Input{TransactionID: "taxpays", Name: "TAX PAYMENTS", Direction: "out"}, expected: types.CategoryGovernmentAndNonProfit, recognized: true},
		{name: "TAXI is not government tax", input: Input{TransactionID: "taxi", Name: "YELLOW TAXI CAB", Direction: "out"}},
		{name: "METROPOLIS PARKING is transportation", input: Input{TransactionID: "parking", Name: "METROPOLIS PARKING", Direction: "out"}, expected: types.CategoryTransportation, recognized: true},
		{name: "METROPOLIS alone hits no transit needle", input: Input{TransactionID: "metropolis", Name: "METROPOLIS", Direction: "out"}},
		{name: "VALLEY METRO is transportation", input: Input{TransactionID: "metro", Name: "VALLEY METRO MOBILE", Direction: "out"}, expected: types.CategoryTransportation, recognized: true},
	}
	classifier := KeywordClassifier{}
	inputs := make([]Input, len(cases))
	for index, item := range cases {
		inputs[index] = item.input
	}
	results, err := classifier.Classify(context.Background(), inputs)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range cases {
		got, ok := results[item.input.TransactionID]
		if !ok {
			t.Fatalf("%s: missing explicit outcome", item.name)
		}
		if item.recognized {
			if got.Category != item.expected || got.Outcome != OutcomeAssigned {
				t.Fatalf("%s: got %+v; want %q, assigned", item.name, got, item.expected)
			}
		} else if got.Outcome != OutcomeEvaluated || got.Category != "" {
			t.Fatalf("%s: got %+v; want terminal evaluated miss", item.name, got)
		}
	}
}

// TestKeywordClassifierPhase0GroupRules covers the Phase 0 carve-outs and new
// group rules against production-style descriptors.
func TestKeywordClassifierPhase0GroupRules(t *testing.T) {
	cases := []struct {
		name       string
		input      Input
		expected   string
		recognized bool
	}{
		{name: "Amazon Web Services is services", input: Input{TransactionID: "aws", Name: "Amazon web services", Direction: "out"}, expected: types.CategoryGeneralServices, recognized: true},
		{name: "Amazon deposit inflow is income", input: Input{TransactionID: "amzn-dep", Name: "Amazon Developme PAYMENTS", Direction: "in", Facts: &types.TransactionFacts{Payee: "Amazon Deposit"}}, expected: types.CategoryIncome, recognized: true},
		{name: "Amazon payroll inflow is income", input: Input{TransactionID: "amzn-pay", Name: "AMAZON PAYROLL", Direction: "in"}, expected: types.CategoryIncome, recognized: true},
		{name: "Amazon shopping outflow is merchandise", input: Input{TransactionID: "amzn-shop", Name: "AMAZON MKTPL", Direction: "out"}, expected: types.CategoryGeneralMerchandise, recognized: true},
		{name: "SAFEWAY FUEL is transportation", input: Input{TransactionID: "sw-fuel", Name: "SAFEWAY FUEL3613", Direction: "out"}, expected: types.CategoryTransportation, recognized: true},
		{name: "SAFEWAY store is food", input: Input{TransactionID: "sw-store", Name: "SAFEWAY STORE", Direction: "out"}, expected: types.CategoryFoodAndDrink, recognized: true},
		{name: "payment to card outflow is transfer out", input: Input{TransactionID: "card-pay", Name: "Payment to Chase card ending in 1234", Direction: "out"}, expected: types.CategoryTransferOut, recognized: true},
		{name: "payment to card wording inflow is not transfer out", input: Input{TransactionID: "card-pay-in", Name: "Payment to Chase card ending in 1234", Direction: "in"}},
		{name: "Sallie Mae autopay is a loan payment", input: Input{TransactionID: "sallie", Name: "SALLIE MAE BANK AUTOPAY", Direction: "out"}, expected: types.CategoryLoanPayments, recognized: true},
		{name: "orig Sallie Mae autopay is a loan payment", input: Input{TransactionID: "sallie-orig", Name: "ORIG CO NAME:SALLIE MAE BANK AUTOPAY", Direction: "out"}, expected: types.CategoryLoanPayments, recognized: true},
		{name: "student loan autopay is a loan payment", input: Input{TransactionID: "loan-ap", Name: "STUDENT LOAN AUTOPAY", Direction: "out"}, expected: types.CategoryLoanPayments, recognized: true},
		{name: "non-loan autopay is not a loan payment", input: Input{TransactionID: "phone-ap", Name: "PHONE AUTOPAY", Direction: "out"}},
		{name: "SoFi ACH payment outflow is transfer out", input: Input{TransactionID: "sofi-out", Name: "Sofi Achpayment PPD", Direction: "out"}, expected: types.CategoryTransferOut, recognized: true},
		{name: "interest late-fee pair inflow is transfer in", input: Input{TransactionID: "interest-in", Name: "Interest: $X Late fee: $Y", Direction: "in", Facts: &types.TransactionFacts{Payee: "Interest"}}, expected: types.CategoryTransferIn, recognized: true},
		{name: "interest late-fee wording outflow is not transfer in", input: Input{TransactionID: "interest-out", Name: "Interest: $X Late fee: $Y", Direction: "out"}},
		{name: "contribution inflow stays uncategorized", input: Input{TransactionID: "contrib", Name: "contribution", Direction: "in", Facts: &types.TransactionFacts{Payee: "Contribution"}}},
		{name: "Costco by Instacart is food", input: Input{TransactionID: "costco-ic", Name: "COSTCO BY INSTACART", Direction: "out"}, expected: types.CategoryFoodAndDrink, recognized: true},
		{name: "Costco Wholesale is food", input: Input{TransactionID: "costco-ws", Name: "COSTCO WHOLESALE", Direction: "out"}, expected: types.CategoryFoodAndDrink, recognized: true},
		{name: "Costco warehouse is food", input: Input{TransactionID: "costco-whse", Name: "COSTCO WHSE", Direction: "out"}, expected: types.CategoryFoodAndDrink, recognized: true},
		{name: "tax prep is services not government", input: Input{TransactionID: "taxprep", Name: "TAX PREP SERVICE", Direction: "out"}, expected: types.CategoryGeneralServices, recognized: true},
	}
	classifier := KeywordClassifier{}
	inputs := make([]Input, len(cases))
	for index, item := range cases {
		inputs[index] = item.input
	}
	results, err := classifier.Classify(context.Background(), inputs)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range cases {
		got, ok := results[item.input.TransactionID]
		if !ok {
			t.Fatalf("%s: missing explicit outcome", item.name)
		}
		if item.recognized {
			if got.Category != item.expected || got.Outcome != OutcomeAssigned {
				t.Fatalf("%s: got %+v; want %q, assigned", item.name, got, item.expected)
			}
		} else if got.Outcome != OutcomeEvaluated || got.Category != "" {
			t.Fatalf("%s: got %+v; want terminal evaluated miss", item.name, got)
		}
	}
}

func TestKeywordClassifierStopsOnCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (KeywordClassifier{}).Classify(ctx, []Input{{TransactionID: "one", Name: "WHOLE FOODS"}}); err == nil {
		t.Fatal("classify ignored cancellation")
	}
}
