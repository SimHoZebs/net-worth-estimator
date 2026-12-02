package types

// SafeSpendingSummary combines observed cash with dated payments and the next cycle forecast.
type SafeSpendingSummary struct {
	Revision                 string             `json:"revision"`
	CashAsOf                 string             `json:"cashAsOf" doc:"UTC calendar date of the cash evidence cut"`
	Reasons                  []string           `json:"reasons"`
	CashAvailable            *float64           `json:"cashAvailable"`
	Bills                    []SafeSpendingBill `json:"bills"`
	CycleFundingPayday       *string            `json:"cycleFundingPayday" doc:"Paycheck funding the active spending cycle"`
	PayoffDate               string             `json:"payoffDate"`
	CycleReset               string             `json:"cycleReset"`
	CycleStart               string             `json:"cycleStart" doc:"Inclusive UTC start date of the active spending cycle, beginning on the configured reset day"`
	CycleEnd                 string             `json:"cycleEnd" doc:"Inclusive UTC end date of the active spending cycle, the day before the next reset; recorded transaction activity is also capped at cashAsOf"`
	DaysUntilReset           int                `json:"daysUntilReset"`
	NextCycleEnd             string             `json:"nextCycleEnd"`
	IncomeFunded             *float64           `json:"incomeFunded"`
	SavingsAllowance         *float64           `json:"savingsAllowance"`
	CashCushion              *float64           `json:"cashCushion"`
	ForecastCashRoom         *float64           `json:"forecastCashRoom" doc:"Lowest projected cash balance; signed"`
	FundingRoom              *float64           `json:"fundingRoom"`
	NextCycleIncome          *float64           `json:"nextCycleIncome"`
	NextCycleDiscretionary   *float64           `json:"nextCycleDiscretionary"`
	PaymentPeriodStart       string             `json:"paymentPeriodStart"`
	PaidByPayday             *float64           `json:"paidByPayday" doc:"Non-card cash bills paid through the payoff date"`
	UnpaidByPayday           *float64           `json:"unpaidByPayday" doc:"Non-card cash bills still unpaid through the payoff date; does not depend on statement estimate availability"`
	EffectiveCashAccountIDs  []string           `json:"effectiveCashAccountIds" doc:"Cash account ids the server used; the single source for activity filtering"`
	EffectiveCardAccountIDs  []string           `json:"effectiveCardAccountIds" doc:"Tracked card ids the server used; the single source for activity filtering"`
	EffectiveBillScheduleIDs []string           `json:"effectiveBillScheduleIds" doc:"Bill schedule ids the server used"`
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
