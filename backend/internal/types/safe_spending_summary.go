package types

// SafeSpendingSummary is the paycheck ledger: one period per scheduled
// paycheck from the latest received paycheck through the income horizon,
// plus the separate cash check that covers bills and card payoffs dated
// before the next paycheck. The two are never added together.
type SafeSpendingSummary struct {
	Revision                 string                 `json:"revision"`
	CashAsOf                 string                 `json:"cashAsOf" doc:"UTC calendar date of the cash evidence cut"`
	Reasons                  []string               `json:"reasons"`
	Cash                     SafeSpendingCash       `json:"cash"`
	Paychecks                []SafeSpendingPaycheck `json:"paychecks"`
	Bills                    []SafeSpendingBill     `json:"bills"`
	PeriodStart              string                 `json:"periodStart" doc:"Inclusive UTC start date of the window for bills, Paid, Still to pay and the cash check: the latest received paycheck, or the cash cut when no paycheck has been received and the first published paycheck is upcoming"`
	NextPaycheck             *string                `json:"nextPaycheck" doc:"Date of the next paycheck after the cash cut, bounding the first ledger period"`
	PaidThisPeriod           *float64               `json:"paidThisPeriod" doc:"Non-card cash bills already paid in the first ledger period"`
	StillToPayThisPeriod     *float64               `json:"stillToPayThisPeriod" doc:"Non-card cash bills still unpaid in the first ledger period; does not depend on statement estimate availability"`
	ForecastCashRoom         *float64               `json:"forecastCashRoom" doc:"Lowest projected cash balance; signed"`
	EffectiveCashAccountIDs  []string               `json:"effectiveCashAccountIds" doc:"Cash account ids the server used; the single source for activity filtering"`
	EffectiveCardAccountIDs  []string               `json:"effectiveCardAccountIds" doc:"Tracked card ids the server used; the single source for activity filtering"`
	EffectiveBillScheduleIDs []string               `json:"effectiveBillScheduleIds" doc:"Bill schedule ids the server used"`
}

// SafeSpendingCash is the cash check: spendable cash now, plus a ledger
// paycheck dated exactly today that is not already in cash, minus the direct
// bills and card payoffs dated before the next paycheck. Spare is signed:
// a negative spare means cash is short.
type SafeSpendingCash struct {
	Available             *float64 `json:"available"`
	PaycheckToday         *float64 `json:"paycheckToday"`
	NextPaycheck          *string  `json:"nextPaycheck"`
	DueBeforeNextPaycheck *float64 `json:"dueBeforeNextPaycheck"`
	Spare                 *float64 `json:"spare"`
}

// SafeSpendingPaycheck is one paycheck period, from its paycheck date through
// the day before the next paycheck. Left is the paycheck minus its card
// statements, direct bills and savings goal: how much more the cards feeding
// this paycheck can take. It is signed and null when any input is unknown.
type SafeSpendingPaycheck struct {
	Date        string                          `json:"date"`
	PeriodEnd   string                          `json:"periodEnd" doc:"Inclusive UTC end date of the paycheck period, the day before the next paycheck"`
	Amount      *float64                        `json:"amount"`
	Received    bool                            `json:"received" doc:"Whether the paycheck date is on or before the cash cut"`
	Statements  []SafeSpendingPaycheckStatement `json:"statements"`
	BillsTotal  *float64                        `json:"billsTotal"`
	BillIDs     []string                        `json:"billIds"`
	SavingsGoal float64                         `json:"savingsGoal"`
	Left        *float64                        `json:"left"`
}

// SafeSpendingPaycheckStatement is one card statement paid by a paycheck. The
// payoff date after its close maps it to the latest paycheck on or before
// that date. Closed statements carry their billed balance, the open statement
// carries recorded spending so far, and scheduled statements carry scheduled
// card charges dated after the cash cut.
type SafeSpendingPaycheckStatement struct {
	CardAccountID string   `json:"cardAccountId"`
	Start         string   `json:"start" doc:"Day after the previous statement close"`
	Close         string   `json:"close"`
	PayoffDate    string   `json:"payoffDate"`
	Amount        *float64 `json:"amount"`
	Kind          string   `json:"kind" enum:"closed,open,scheduled"`
}

type SafeSpendingBill struct {
	ID            string   `json:"id"`
	TransactionID *string  `json:"transactionId"`
	ActualDate    *string  `json:"actualDate"`
	ScheduleID    *string  `json:"scheduleId"`
	AccountID     string   `json:"accountId"`
	Name          string   `json:"name"`
	Date          string   `json:"date"`
	Amount        *float64 `json:"amount"`
	Status        string   `json:"status" enum:"paid,unpaid,pending,unknown"`
}
