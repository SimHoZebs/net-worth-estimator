package types

const (
	DefaultSafeSpendingCycleStartDay = 20
	DefaultSafeSpendingPaydayDay     = 30
)

// SafeSpendingSettings configures the plan's budget display, outside model math.
// CycleStartDay, PaydayDay, SavingsTarget and IncomeScheduleIDs remain in the
// stored and served JSON for compatibility. They are still validated on write,
// but the evidence-only summary no longer uses them. Only the account, bill and
// card selections still narrow the near-term cash read.
type SafeSpendingSettings struct {
	CycleStartDay      int      `json:"cycleStartDay" minimum:"1" maximum:"31" default:"20" required:"false"`
	PaydayDay          int      `json:"paydayDay" minimum:"1" maximum:"31" default:"30" required:"false"`
	SavingsTarget      float64  `json:"savingsTarget" minimum:"0" default:"0" required:"false"`
	AccountIDs         []string `json:"accountIds" nullable:"true"`
	SpendingAccountIDs []string `json:"spendingAccountIds" nullable:"true"`
	IncomeScheduleIDs  []string `json:"incomeScheduleIds"`
	TransactionIDs     []string `json:"transactionIds" nullable:"true"`
}
