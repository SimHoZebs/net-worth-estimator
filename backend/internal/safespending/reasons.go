package safespending

// Reason codes emitted in SafeSpendingSummary.Reasons, baseline reasons and
// obligation reasons. They are the single source for both emission and the
// availability gate in BuildAtCut.
const (
	ReasonPostedRoutingUnknown         = "posted-routing-unknown"
	ReasonPostedAmountUnavailable      = "posted-amount-unavailable"
	ReasonCashBaselineMissing          = "cash-baseline-missing"
	ReasonCashAccountsMissing          = "cash-accounts-missing"
	ReasonObligationRoutingUnknown     = "obligation-routing-unknown"
	ReasonObligationAmountUnavailable  = "obligation-amount-unavailable"
	ReasonNegativeObligationAmount     = "negative-obligation-amount"
	ReasonPaydayUnavailable            = "payday-unavailable"
	ReasonIncomeUnavailable            = "income-unavailable"
	ReasonStatementBalanceUnavailable  = "statement-balance-unavailable"
	ReasonStatementEstimateUnavailable = "statement-estimate-unavailable"
	// ReasonCardClosingDayUnknown names a tracked card with no statement
	// closing day; it is emitted with the card's name appended, e.g.
	// "card-closing-day-unknown: Visa". No statement cadence can be
	// derived, so dependent lefts stay null and cash stays conservative.
	ReasonCardClosingDayUnknown = "card-closing-day-unknown"
)
