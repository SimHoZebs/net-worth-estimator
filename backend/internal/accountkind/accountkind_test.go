package accountkind

import (
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func ptr(v float64) *float64 { return &v }

func TestInferAccountKind(t *testing.T) {
	cases := []struct {
		name        string
		bridgeName  string
		institution string
		typeHint    string
		balance     *float64
		want        types.AccountKind
	}{
		// Required real examples (bridge name / institution).
		{name: "chase college checking", bridgeName: "CHASE COLLEGE (9506)", institution: "Chase Bank", want: types.AccountKindCash},
		{name: "chase college checking with positive balance", bridgeName: "CHASE COLLEGE (9506)", institution: "Chase Bank", balance: ptr(1500), want: types.AccountKindCash},
		{name: "amazon prime rewards visa", bridgeName: "Amazon Prime Rewards Visa Signature (4001)", institution: "Chase Bank", want: types.AccountKindCreditCard},
		{name: "chase sapphire preferred", bridgeName: "Chase Sapphire Preferred (4945)", institution: "Chase Bank", want: types.AccountKindCreditCard},
		{name: "sofi student loan refinance", bridgeName: "SoFi Student Loan Refinance (3456)", institution: "SoFi", want: types.AccountKindDebt},
		{name: "roth ira", bridgeName: "ROTH IRA (4982)", institution: "Fidelity Investments", want: types.AccountKindInvestment},
		{name: "amazon 401k", bridgeName: "AMAZON 401(K) PLAN (7891)", institution: "Fidelity Investments", want: types.AccountKindInvestment},
		{name: "amazon rsu", bridgeName: "AMAZON RSU (7951)", institution: "Fidelity Investments", want: types.AccountKindInvestment},
		{name: "individual brokerage", bridgeName: "Individual (5936)", institution: "Fidelity Investments", want: types.AccountKindInvestment},

		// Cash.
		{name: "checking", bridgeName: "Total Checking", institution: "XYZ Bank", want: types.AccountKindCash},
		{name: "savings", bridgeName: "High-Yield Savings", institution: "XYZ Bank", want: types.AccountKindCash},
		{name: "money market", bridgeName: "Money Market", institution: "XYZ Bank", want: types.AccountKindCash},
		{name: "unknown name defaults cash", bridgeName: "Account 1234", institution: "Somewhere", want: types.AccountKindCash},
		{name: "empty everything", bridgeName: "", institution: "", want: types.AccountKindCash},

		// Debt.
		{name: "mortgage", bridgeName: "Home Mortgage", institution: "Wells Fargo", want: types.AccountKindDebt},
		{name: "auto loan", bridgeName: "Auto Loan", institution: "XYZ Bank", want: types.AccountKindDebt},
		{name: "loan", bridgeName: "Personal Loan 9981", institution: "XYZ Bank", want: types.AccountKindDebt},
		{name: "line of credit", bridgeName: "Home Equity Line of Credit", institution: "XYZ Bank", want: types.AccountKindDebt},
		{name: "student loan", bridgeName: "Student Loan", institution: "Nelnet", want: types.AccountKindDebt},

		// Investment.
		{name: "brokerage", bridgeName: "Brokerage Account", institution: "XYZ Bank", want: types.AccountKindInvestment},
		{name: "traditional ira", bridgeName: "Traditional IRA", institution: "XYZ Bank", want: types.AccountKindInvestment},
		{name: "403b", bridgeName: "Teacher 403(B)", institution: "XYZ Bank", want: types.AccountKindInvestment},
		{name: "hsa investment", bridgeName: "HSA Investment", institution: "XYZ Bank", want: types.AccountKindInvestment},
		{name: "espp", bridgeName: "AMAZON ESPP", institution: "Fidelity Investments", want: types.AccountKindInvestment},
		{name: "stock plan", bridgeName: "Stock Plan", institution: "XYZ Bank", want: types.AccountKindInvestment},

		// Brokerage-only institutions default to investment without a cash keyword.
		{name: "fidelity individual", bridgeName: "Individual", institution: "Fidelity", want: types.AccountKindInvestment},
		{name: "vanguard", bridgeName: "Account", institution: "Vanguard", want: types.AccountKindInvestment},
		{name: "schwab", bridgeName: "Account", institution: "Charles Schwab", want: types.AccountKindInvestment},
		{name: "robinhood", bridgeName: "Account", institution: "Robinhood", want: types.AccountKindInvestment},
		{name: "etrade", bridgeName: "Account", institution: "E*TRADE", want: types.AccountKindInvestment},
		{name: "cash keyword beats brokerage institution", bridgeName: "Checking", institution: "Fidelity", want: types.AccountKindCash},
		{name: "money market beats brokerage institution", bridgeName: "Money Market", institution: "Vanguard", want: types.AccountKindCash},

		// Credit card keywords.
		{name: "credit card", bridgeName: "Credit Card", institution: "XYZ Bank", want: types.AccountKindCreditCard},
		{name: "mastercard", bridgeName: "Mastercard Rewards", institution: "XYZ Bank", want: types.AccountKindCreditCard},
		{name: "amex", bridgeName: "Amex Gold", institution: "American Express", want: types.AccountKindCreditCard},
		{name: "rewards card", bridgeName: "Travel Rewards Card", institution: "XYZ Bank", want: types.AccountKindCreditCard},
		{name: "visa", bridgeName: "Visa Infinite", institution: "XYZ Bank", want: types.AccountKindCreditCard},

		// Bridge type hint vocabulary (cardExtraTypes).
		{name: "hint credit_card", bridgeName: "Account", institution: "XYZ Bank", typeHint: "credit_card", want: types.AccountKindCreditCard},
		{name: "hint credit-card", bridgeName: "Account", institution: "XYZ Bank", typeHint: "CREDIT-CARD", want: types.AccountKindCreditCard},
		{name: "hint creditcard", bridgeName: "Account", institution: "XYZ Bank", typeHint: "creditcard", want: types.AccountKindCreditCard},
		{name: "hint card", bridgeName: "Account", institution: "XYZ Bank", typeHint: "card", want: types.AccountKindCreditCard},
		{name: "hint charge_card", bridgeName: "Account", institution: "XYZ Bank", typeHint: "charge_card", want: types.AccountKindCreditCard},
		{name: "hint revolving", bridgeName: "Account", institution: "XYZ Bank", typeHint: "revolving", want: types.AccountKindCreditCard},
		{name: "hint card beats cash name", bridgeName: "Checking", institution: "XYZ Bank", typeHint: "credit_card", want: types.AccountKindCreditCard},
		{name: "hint checking", bridgeName: "Account", institution: "XYZ Bank", typeHint: "checking", want: types.AccountKindCash},
		{name: "hint mortgage", bridgeName: "Account", institution: "XYZ Bank", typeHint: "mortgage", want: types.AccountKindDebt},
		{name: "hint brokerage", bridgeName: "Account", institution: "XYZ Bank", typeHint: "brokerage", want: types.AccountKindInvestment},

		// Issuer/brand keywords lose to explicit deposit, debt, and
		// investment keywords in the same text.
		{name: "amex high yield savings", bridgeName: "Amex High Yield Savings", institution: "American Express National Bank", want: types.AccountKindCash},
		{name: "american express national bank", bridgeName: "American Express National Bank", institution: "", want: types.AccountKindCash},
		{name: "amex savings", bridgeName: "Amex High Yield Savings", institution: "", want: types.AccountKindCash},
		{name: "visa checking", bridgeName: "Visa Checking", institution: "", want: types.AccountKindCash},
		{name: "sapphire savings", bridgeName: "Sapphire Savings", institution: "", want: types.AccountKindCash},
		{name: "mastercard savings", bridgeName: "Mastercard Savings", institution: "", want: types.AccountKindCash},
		{name: "visa loan", bridgeName: "Visa Auto Loan", institution: "", want: types.AccountKindDebt},
		{name: "amex brokerage", bridgeName: "Amex Brokerage", institution: "", want: types.AccountKindInvestment},
		{name: "sapphire money market", bridgeName: "Sapphire Money Market", institution: "", want: types.AccountKindCash},
		// Weak cash loses to a brand-only card word; explicit card phrases win outright.
		{name: "cash rewards visa", bridgeName: "Cash Rewards Visa", institution: "", want: types.AccountKindCreditCard},
		{name: "fidelity cash management", bridgeName: "Fidelity Cash Management", institution: "", want: types.AccountKindCash},
		{name: "cash rewards card phrase", bridgeName: "Cash Rewards Card", institution: "", want: types.AccountKindCreditCard},
		// An explicit card phrase wins outright.
		{name: "credit card checking name", bridgeName: "Credit Card Checking", institution: "", want: types.AccountKindCreditCard},

		// Balance sign never overrides keywords and never creates a liability.
		{name: "negative balance unknown name stays cash", bridgeName: "Account", institution: "XYZ Bank", balance: ptr(-100), want: types.AccountKindCash},
		{name: "negative balance checking stays cash", bridgeName: "Checking", institution: "XYZ Bank", balance: ptr(-100), want: types.AccountKindCash},
		{name: "positive balance unknown name stays cash", bridgeName: "Account", institution: "XYZ Bank", balance: ptr(100), want: types.AccountKindCash},

		// Never property.
		{name: "property name", bridgeName: "Property", institution: "", want: types.AccountKindCash},
		{name: "mortgage hint not property", bridgeName: "My Home", institution: "", want: types.AccountKindCash},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := InferAccountKind(tc.bridgeName, tc.institution, tc.typeHint, tc.balance)
			if got != tc.want {
				t.Fatalf("InferAccountKind(%q, %q, %q, %v) = %q, want %q", tc.bridgeName, tc.institution, tc.typeHint, tc.balance, got, tc.want)
			}
			if got == types.AccountKindProperty {
				t.Fatalf("never property")
			}
			// The signal variant makes the same decision and names its rule.
			signalKind, signals := InferAccountKindWithSignals(tc.bridgeName, tc.institution, tc.typeHint, tc.balance)
			if signalKind != got {
				t.Fatalf("InferAccountKindWithSignals = %q, want same decision %q", signalKind, got)
			}
			if len(signals) != 1 || SignalReason(signals[0]) == "" {
				t.Fatalf("signals = %v, want one mapped signal", signals)
			}
		})
	}
}

func TestInferAccountKindWithSignalsNamesRule(t *testing.T) {
	cases := []struct {
		name        string
		bridgeName  string
		institution string
		typeHint    string
		balance     *float64
		wantKind    types.AccountKind
		wantSignal  string
	}{
		{name: "bridge type hint", bridgeName: "Account", institution: "XYZ Bank", typeHint: "credit_card", wantKind: types.AccountKindCreditCard, wantSignal: SignalBridgeTypeCard},
		{name: "explicit phrase", bridgeName: "Travel Rewards Card", institution: "XYZ Bank", wantKind: types.AccountKindCreditCard, wantSignal: SignalExplicitCardPhrase},
		{name: "debt keyword", bridgeName: "Auto Loan", institution: "XYZ Bank", wantKind: types.AccountKindDebt, wantSignal: SignalDebtKeyword},
		{name: "investment keyword", bridgeName: "ROTH IRA", institution: "XYZ Bank", wantKind: types.AccountKindInvestment, wantSignal: SignalInvestmentKeyword},
		{name: "deposit keyword", bridgeName: "Total Checking", institution: "XYZ Bank", wantKind: types.AccountKindCash, wantSignal: SignalDepositKeyword},
		{name: "brand keyword", bridgeName: "Sapphire Preferred", institution: "Chase Bank", wantKind: types.AccountKindCreditCard, wantSignal: SignalCardBrandKeyword},
		{name: "cash keyword", bridgeName: "Fidelity Cash Management", institution: "", wantKind: types.AccountKindCash, wantSignal: SignalCashKeyword},
		{name: "brokerage institution", bridgeName: "Individual", institution: "Fidelity", wantKind: types.AccountKindInvestment, wantSignal: SignalBrokerageInstitution},
		{name: "negative balance issuer", bridgeName: "Account", institution: "Chase", balance: ptr(-50), wantKind: types.AccountKindCreditCard, wantSignal: SignalNegativeBalanceCardIssuer},
		{name: "default cash", bridgeName: "Account 1234", institution: "Somewhere", wantKind: types.AccountKindCash, wantSignal: SignalDefaultCash},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			kind, signals := InferAccountKindWithSignals(tc.bridgeName, tc.institution, tc.typeHint, tc.balance)
			if kind != tc.wantKind || len(signals) != 1 || signals[0] != tc.wantSignal {
				t.Fatalf("got (%q, %v), want (%q, [%q])", kind, signals, tc.wantKind, tc.wantSignal)
			}
		})
	}
	if got := SignalReason("account-kind.unknown-signal"); got == "" {
		t.Fatal("unknown signal must still map to a reason")
	}
}
