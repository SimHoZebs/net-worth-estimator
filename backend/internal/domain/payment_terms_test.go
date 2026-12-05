package domain

import (
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func termsModel() *types.FinancialModel {
	return &types.FinancialModel{
		SourcePath: "test",
		Accounts: []types.Account{
			{ID: "prime_card", Name: "Prime Card", Kind: types.AccountKindDebt, Enabled: true},
			{ID: "checking", Name: "Checking", Kind: types.AccountKindCash, Enabled: true},
		},
		Checkpoints:  []types.Checkpoint{},
		Transactions: []types.Transaction{},
		Evaluations:  types.EmptyEvaluationTables(),
	}
}

func termsCodes(issues []types.ModelValidationIssue) map[string]bool {
	codes := map[string]bool{}
	for _, issue := range issues {
		codes[issue.Code] = true
	}
	return codes
}

func TestValidatePaymentTermsAcceptsCardRow(t *testing.T) {
	percent := 0.02
	model := termsModel()
	model.PaymentTerms = []types.PaymentTerms{{
		AccountID: "prime_card", MinimumFixed: 25, MinimumPercent: &percent,
		DueDay: 10,
	}}
	checking := "checking"
	model.Transactions = []types.Transaction{}
	model.Schedules = []types.Schedule{{
		ID: "pay-prime", Name: "Prime payment", SourceAccountID: &checking,
		Destinations: []string{"prime_card"}, Recurrence: monthlyTestRecurrence(),
		StartDate: "2026-09-10", Enabled: true,
		Amount: types.TransactionAmountResolution{
			Resolver: "expression",
			Config:   map[string]any{"expression": "25"},
		},
	}}
	for _, issue := range ValidateFinancialModel(model) {
		if len(issue.Code) >= 6 && issue.Code[:6] == "terms." && issue.Severity == types.SeverityError {
			t.Fatalf("unexpected terms error: %+v", issue)
		}
	}
}

func TestValidatePaymentTermsRejectsBadRows(t *testing.T) {
	percent := 2.0
	cases := []struct {
		name  string
		terms []types.PaymentTerms
		code  string
	}{
		{"missing account", []types.PaymentTerms{{AccountID: "ghost", MinimumFixed: 25, DueDay: 10}}, "terms.account.missing"},
		{"any account takes terms", []types.PaymentTerms{{AccountID: "checking", MinimumFixed: 25, DueDay: 10}}, ""},
		{"duplicate rows", []types.PaymentTerms{
			{AccountID: "prime_card", MinimumFixed: 25, DueDay: 10},
			{AccountID: "prime_card", MinimumFixed: 30, DueDay: 12},
		}, "terms.account.duplicate"},
		{"negative minimum", []types.PaymentTerms{{AccountID: "prime_card", MinimumFixed: -1, DueDay: 10}}, "terms.minimum.invalid"},
		{"percent over one", []types.PaymentTerms{{AccountID: "prime_card", MinimumFixed: 25, MinimumPercent: &percent, DueDay: 10}}, "terms.minimum.invalid"},
		{"due day zero", []types.PaymentTerms{{AccountID: "prime_card", MinimumFixed: 25, DueDay: 0}}, "terms.dueDay.invalid"},
		{"due day 29", []types.PaymentTerms{{AccountID: "prime_card", MinimumFixed: 25, DueDay: 29}}, "terms.dueDay.invalid"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			model := termsModel()
			model.PaymentTerms = testCase.terms
			if testCase.code == "" {
				// Terms attach to any account: no kind gate rejects them.
				for _, issue := range ValidateFinancialModel(model) {
					if len(issue.Code) >= 6 && issue.Code[:6] == "terms." && issue.Severity == types.SeverityError {
						t.Fatalf("unexpected terms error: %+v", issue)
					}
				}
				return
			}
			if !termsCodes(ValidateFinancialModel(model))[testCase.code] {
				t.Fatalf("expected %q, got %+v", testCase.code, ValidateFinancialModel(model))
			}
		})
	}
}

func TestValidateAccountAcceptsMonthEndClosingDay(t *testing.T) {
	model := termsModel()
	model.Accounts[0].Kind = types.AccountKindCreditCard
	model.Accounts[0].StatementClosingDay = intDay(31)
	for _, issue := range ValidateFinancialModel(model) {
		if issue.Code == "account.statementClosingDay.invalid" {
			t.Fatalf("day 31 must be a valid month-end closing day: %+v", issue)
		}
	}
}

func TestValidateAccountRejectsBadClosingDay(t *testing.T) {
	for _, day := range []int{-1, 32, 99} {
		model := termsModel()
		model.Accounts[0].Kind = types.AccountKindCreditCard
		model.Accounts[0].StatementClosingDay = intDay(day)
		if !termsCodes(ValidateFinancialModel(model))["account.statementClosingDay.invalid"] {
			t.Fatalf("closing day %d must be rejected", day)
		}
	}
}

func TestPaymentTermsByAccountDerivesReverseLookup(t *testing.T) {
	model := termsModel()
	model.PaymentTerms = []types.PaymentTerms{
		{AccountID: "prime_card", MinimumFixed: 25, DueDay: 10},
	}
	byAccount := PaymentTermsByAccount(model)
	terms, ok := byAccount["prime_card"]
	if !ok || terms.DueDay != 10 {
		t.Fatalf("lookup = %+v, %v", terms, ok)
	}
	if _, ok := byAccount["checking"]; ok {
		t.Fatalf("untermed account must be absent from the lookup")
	}
}

func TestValidatePaymentTermsCoverageWarnsWithoutPaymentShell(t *testing.T) {
	model := termsModel()
	model.PaymentTerms = []types.PaymentTerms{
		{AccountID: "prime_card", MinimumFixed: 25, DueDay: 10},
	}
	found := false
	for _, issue := range ValidateFinancialModel(model) {
		if issue.Code == "terms.payment.missing" {
			found = true
			if issue.Severity != types.SeverityWarning {
				t.Fatalf("coverage must warn, not block: %+v", issue)
			}
		}
	}
	if !found {
		t.Fatalf("expected a terms.payment.missing warning")
	}
	checking := "checking"
	model.Transactions = []types.Transaction{}
	model.Schedules = []types.Schedule{{
		ID: "pay-prime", Name: "Prime payment", SourceAccountID: &checking,
		Destinations: []string{"prime_card"}, Recurrence: monthlyTestRecurrence(),
		StartDate: "2026-09-10", Enabled: true,
		Amount: types.TransactionAmountResolution{
			Resolver: "expression",
			Config:   map[string]any{"expression": "25"},
		},
	}}
	for _, issue := range ValidateFinancialModel(model) {
		if issue.Code == "terms.payment.missing" {
			t.Fatalf("payment shell should satisfy coverage: %+v", issue)
		}
	}
}

func intDay(v int) *int { return &v }

func TestValidateAccountRejectsClosingDaySourceOnNonCard(t *testing.T) {
	owner := types.ClosingDaySourceOwner
	for _, kind := range []types.AccountKind{types.AccountKindCash, types.AccountKindInvestment, types.AccountKindDebt, types.AccountKindProperty} {
		model := termsModel()
		model.Accounts[0].Kind = kind
		model.Accounts[0].StatementClosingDaySource = &owner
		if !termsCodes(ValidateFinancialModel(model))["account.statementClosingDaySource.notCard"] {
			t.Fatalf("kind %s with provenance must be rejected, got %+v", kind, ValidateFinancialModel(model))
		}
	}
}

func TestValidateAccountRejectsDetectedSourceWithoutDay(t *testing.T) {
	detected := types.ClosingDaySourceDetected
	model := termsModel()
	model.Accounts[0].Kind = types.AccountKindCreditCard
	model.Accounts[0].StatementClosingDay = nil
	model.Accounts[0].StatementClosingDaySource = &detected
	if !termsCodes(ValidateFinancialModel(model))["account.statementClosingDaySource.invalid"] {
		t.Fatalf("detected provenance without a day must be rejected, got %+v", ValidateFinancialModel(model))
	}
}

func TestValidateAccountAcceptsOwnerAndDetectedProvenance(t *testing.T) {
	owner, detected := types.ClosingDaySourceOwner, types.ClosingDaySourceDetected
	for _, source := range []*string{&owner, &detected} {
		model := termsModel()
		model.Accounts[0].Kind = types.AccountKindCreditCard
		model.Accounts[0].StatementClosingDay = intDay(19)
		model.Accounts[0].StatementClosingDaySource = source
		for _, issue := range ValidateFinancialModel(model) {
			if issue.Code == "account.statementClosingDaySource.notCard" || issue.Code == "account.statementClosingDaySource.invalid" {
				t.Fatalf("provenance %s with a day must be valid: %+v", *source, issue)
			}
		}
	}
	for _, source := range []string{"forged", ""} {
		model := termsModel()
		model.Accounts[0].Kind = types.AccountKindCreditCard
		model.Accounts[0].StatementClosingDay = intDay(19)
		model.Accounts[0].StatementClosingDaySource = &source
		if !termsCodes(ValidateFinancialModel(model))["account.statementClosingDaySource.invalid"] {
			t.Fatalf("provenance %q must be rejected", source)
		}
	}
}

func TestValidateAccountRejectsClosingDayOnNonCard(t *testing.T) {
	for _, kind := range []types.AccountKind{types.AccountKindCash, types.AccountKindInvestment, types.AccountKindDebt, types.AccountKindProperty} {
		model := termsModel()
		model.Accounts[0].Kind = kind
		model.Accounts[0].StatementClosingDay = intDay(19)
		if !termsCodes(ValidateFinancialModel(model))["account.statementClosingDay.notCard"] {
			t.Fatalf("kind %s with a closing day must be rejected, got %+v", kind, ValidateFinancialModel(model))
		}
	}
}

func TestValidateAccountAllowsUnknownClosingDayOnCard(t *testing.T) {
	model := termsModel()
	model.Accounts[0].Kind = types.AccountKindCreditCard
	model.Accounts[0].StatementClosingDay = nil
	if termsCodes(ValidateFinancialModel(model))["account.statementClosingDay.invalid"] || termsCodes(ValidateFinancialModel(model))["account.statementClosingDay.notCard"] {
		t.Fatalf("unknown closing day on a card must be valid: %+v", ValidateFinancialModel(model))
	}
}

func TestValidateAccountAllowsNoClosingDayOnNonCard(t *testing.T) {
	model := termsModel()
	model.Accounts[0].Kind = types.AccountKindCash
	model.Accounts[0].StatementClosingDay = nil
	for _, issue := range ValidateFinancialModel(model) {
		if issue.Code == "account.statementClosingDay.invalid" || issue.Code == "account.statementClosingDay.notCard" {
			t.Fatalf("non-card without a closing day must be valid: %+v", issue)
		}
	}
}
