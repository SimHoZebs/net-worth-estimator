package types

// PlannedPurchase is a standalone planned-purchase row, separated from
// transactions. Lower Priority executes first; model order breaks ties.
// EarliestDate is the earliest buy day; Cost is the fixed positive cost.
type PlannedPurchase struct {
	ID               string  `json:"id"`
	Name             string  `json:"name"`
	FundingAccountID *string `json:"fundingAccountId,omitempty"`
	Cost             float64 `json:"cost"`
	EarliestDate     IsoDate `json:"earliestDate"`
	Enabled          bool    `json:"enabled"`
	Priority         int     `json:"priority"`
	// SetAsidePerPaycheck is the optional "save over time" per-paycheck
	// amount. Null means buy from one paycheck. When set, 0 < S <= Cost.
	SetAsidePerPaycheck *float64 `json:"setAsidePerPaycheck"`
}
