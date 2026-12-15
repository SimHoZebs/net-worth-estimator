package domain

import (
	"fmt"
	"math"
	"strings"

	"github.com/simhozebs/net-worth-estimator/backend/internal/money"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// LoanRuleTerms accepts exactly the periodic simple-interest and fixed-payment
// rules the loan form can represent. Unknown formulas never become zero.
func LoanRuleTerms(principalID string, charge, payment types.Schedule) (annualRate, paymentAmount float64, rateInput string, err error) {
	unsupported := fmt.Errorf("loan rules must use principal-only periodic simple interest and a fixed payment, without end dates or annual caps")
	if charge.EndDate != nil || payment.EndDate != nil || charge.AnnualCap != nil || payment.AnnualCap != nil || charge.Amount.Resolver != "expression" || payment.Amount.Resolver != "expression" || len(charge.Amount.Inputs) != 2 || len(payment.Amount.Inputs) != 0 {
		return 0, 0, "", unsupported
	}
	principalInput := ""
	for key, input := range charge.Amount.Inputs {
		if input.Source != "provider" {
			return 0, 0, "", unsupported
		}
		switch input.Provider {
		case "model-value":
			if input.Arguments["id"] != principalID || len(input.Arguments) != 1 {
				return 0, 0, "", unsupported
			}
			principalInput = key
		case "occurrence-rate":
			value, ok := input.Arguments["annualRate"].(float64)
			if !ok || math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value > 1 || len(input.Arguments) != 2 {
				return 0, 0, "", unsupported
			}
			volatility, ok := input.Arguments["volatility"].(float64)
			if !ok || volatility != 0 {
				return 0, 0, "", unsupported
			}
			annualRate, rateInput = value, key
		default:
			return 0, 0, "", unsupported
		}
	}
	expression, ok := charge.Amount.Config["expression"].(string)
	if !ok || principalInput == "" || rateInput == "" || strings.Join(strings.Fields(expression), "") != "abs("+principalInput+")*"+rateInput {
		return 0, 0, "", unsupported
	}
	value, fixed := FixedAmount(payment.Amount)
	if !fixed {
		return 0, 0, "", unsupported
	}
	paymentAmount = value
	// The payment must be an exact number of cents under the shared rule;
	// out-of-domain magnitudes reject here (bounds above), never zero out.
	paymentCents, centsOK := money.Cents(paymentAmount)
	if paymentAmount < 0 || paymentAmount > 1e10 || !centsOK || MoneyFromCents(paymentCents) != paymentAmount {
		return 0, 0, "", unsupported
	}
	return annualRate, paymentAmount, rateInput, nil
}

// ServedLoanTermsFor reads the loan editor's terms from the stored charge
// and payment rules through LoanRuleTerms and FrequencyFromRecurrence.
// Rules the loan form cannot represent report nil; recurrences it cannot
// express keep their terms but omit that frequency.
func ServedLoanTermsFor(principalID string, charge, payment types.Schedule) *types.ServedLoanTerms {
	annualRate, paymentAmount, _, err := LoanRuleTerms(principalID, charge, payment)
	if err != nil {
		return nil
	}
	terms := &types.ServedLoanTerms{
		AnnualRate:        annualRate,
		Payment:           paymentAmount,
		InterestStartDate: charge.StartDate,
		PaymentStartDate:  payment.StartDate,
	}
	if frequency, ok := FrequencyFromRecurrence(charge.Recurrence); ok {
		terms.InterestFrequency = &frequency
	}
	if frequency, ok := FrequencyFromRecurrence(payment.Recurrence); ok {
		terms.PaymentFrequency = &frequency
	}
	if payment.SourceAccountID != nil {
		terms.FundingAccountID = *payment.SourceAccountID
	}
	return terms
}
