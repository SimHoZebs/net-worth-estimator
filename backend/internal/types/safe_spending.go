package types

const (
	DefaultSafeSpendingPaydayDay = 30
)

// SafeSpendingSettings configures the plan's budget display, outside model math.
// Go names distinguish card payoff (CardPayoffDay, CardAccountIDs), spendable
// cash (CashAccountIDs) and bill schedules (BillScheduleIDs); the JSON keys
// match those Go names for stored documents and the wire.
type SafeSpendingSettings struct {
	CardPayoffDay     int      `json:"cardPayoffDay" minimum:"1" maximum:"31" default:"30" required:"false"`
	SavingsTarget     float64  `json:"savingsTarget" minimum:"0" default:"0" required:"false"`
	CardAccountIDs    []string `json:"cardAccountIds" nullable:"true"`
	CashAccountIDs    []string `json:"cashAccountIds" nullable:"true"`
	IncomeScheduleIDs []string `json:"incomeScheduleIds" nullable:"true"`
	BillScheduleIDs   []string `json:"billScheduleIds" nullable:"true"`
}
