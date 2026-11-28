package safespending

// Reason codes emitted in SafeSpendingSummary.Reasons, baseline reasons and
// obligation reasons. They are the single source for both emission and the
// availability gate in BuildAtCut. Only evidence gaps appear here: the
// evidence-only read has no payday, cycle or pace reasons to emit.
const (
	ReasonPostedRoutingUnknown                = "posted-routing-unknown"
	ReasonPostedAmountUnavailable             = "posted-amount-unavailable"
	ReasonCashBaselineMissing                 = "cash-baseline-missing"
	ReasonPendingAfterBaselineCoverageUnknown = "pending-after-baseline-coverage-unknown"
	ReasonPendingHoldCoverageUnknown          = "pending-hold-coverage-unknown"
	ReasonPossiblePendingPaymentOverlap       = "possible-pending-payment-overlap"
	ReasonPostedHoldCoverageUnknown           = "posted-hold-coverage-unknown"
	ReasonCashAccountsMissing                 = "cash-accounts-missing"
	ReasonObligationRoutingUnknown            = "obligation-routing-unknown"
	ReasonObligationAmountUnavailable         = "obligation-amount-unavailable"
	ReasonNegativeObligationAmount            = "negative-obligation-amount"
)
