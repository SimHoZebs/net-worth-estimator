package types

// CurrentPosition is derived from history, without a future simulation.
// The as-of cut is an instant: a "YYYY-MM-DD" date means the day-close cut
// at the end of that UTC day (inclusive); an RFC 3339 timestamp means
// that exact instant. Balance is the latest applicable checkpoint plus later
// recorded actuals; ObservedBalance/ObservedAt carry the latest observation.
// All public balances agree at an identical cut because they share one
// chronological application.
type CurrentPosition struct {
	AsOfDate IsoDate           `json:"asOfDate"`
	NetWorth float64           `json:"netWorth"`
	Accounts []PositionAccount `json:"accounts"`
	// ChangeSinceFirstSync is the change in net worth since the first
	// bank-sync checkpoint instant at or before the cut; see
	// NetWorthChangeSinceFirstSync. Absent when no such checkpoint exists.
	ChangeSinceFirstSync *NetWorthChangeSinceFirstSync `json:"changeSinceFirstSync,omitempty" doc:"Net worth change since the first bank-sync checkpoint instant; absent when none exists at or before the cut"`
}

// NetWorthChangeSinceFirstSync is the server-owned "since first sync"
// statistic: the current net worth minus the net worth recorded at the
// first bank-sync checkpoint instant, replayed through the same
// recorded-history application as the current position. Fraction is
// Amount divided by the absolute baseline, absent when the baseline is
// zero. Date is the UTC day of that first sync instant.
type NetWorthChangeSinceFirstSync struct {
	Amount           float64  `json:"amount" doc:"Current net worth minus baseline net worth, in dollars"`
	BaselineNetWorth float64  `json:"baselineNetWorth" doc:"Net worth recorded at the first bank-sync checkpoint instant, in dollars"`
	Date             string   `json:"date" doc:"UTC day of the first bank-sync checkpoint instant"`
	Fraction         *float64 `json:"fraction,omitempty" doc:"Amount divided by the absolute baseline; absent when the baseline is zero"`
}

type PositionAccount struct {
	// UnroundedBalance retains precision for recorded-history application in composite-account editors.
	// Served balances are cent-rounded.
	UnroundedBalance float64 `json:"-"`
	AccountID        string  `json:"accountId"`
	Balance          float64 `json:"balance"`
	// ObservedBalance is the latest observation at or before the cut.
	// Nil when the account has no observation in range.
	ObservedBalance *float64 `json:"observedBalance,omitempty"`
	// ObservedAt is the observation instant (Unix). Nil with
	// ObservedBalance.
	ObservedAt *int64 `json:"observedAt,omitempty"`
	// AvailableBalance is the latest observation's bank-reported
	// available cash or credit. Nil when the bank did not report one.
	AvailableBalance *float64 `json:"availableBalance,omitempty"`
}
