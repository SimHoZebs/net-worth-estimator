package types

// SafeSpendingSummary combines observed cash with dated payments and the next cycle forecast.
type SafeSpendingSummary struct {
	Revision               string                  `json:"revision"`
	CashAsOf               string                  `json:"cashAsOf" doc:"UTC calendar date of the cash evidence cut"`
	Status                 string                  `json:"status"`
	Reasons                []string                `json:"reasons"`
	Baselines              []SafeSpendingBaseline  `json:"baselines"`
	CheckingAvailable      *float64                `json:"checkingAvailable"`
	Bills                  []SafeSpendingBill      `json:"bills"`
	CycleFundingPayday     *string                 `json:"cycleFundingPayday" doc:"Paycheck funding the active spending cycle"`
	PayoffDate             string                  `json:"payoffDate"`
	CycleReset             string                  `json:"cycleReset"`
	CycleStart             string                  `json:"cycleStart" doc:"Inclusive UTC start date of the active spending cycle, beginning on the configured reset day"`
	CycleEnd               string                  `json:"cycleEnd" doc:"Inclusive UTC end date of the active spending cycle, the day before the next reset; recorded transaction activity is also capped at cashAsOf"`
	DaysUntilReset         int                     `json:"daysUntilReset"`
	NextCycleEnd           string                  `json:"nextCycleEnd"`
	IncomeFunded           *float64                `json:"incomeFunded"`
	SavingsAllowance       *float64                `json:"savingsAllowance"`
	ForecastCashRoom       *float64                `json:"forecastCashRoom" doc:"Lowest projected cash balance; signed"`
	FundingRoom            *float64                `json:"fundingRoom"`
	NextCycleIncome        *float64                `json:"nextCycleIncome"`
	NextCycleCarryover     *float64                `json:"nextCycleCarryover"`
	NextCycleDiscretionary *float64                `json:"nextCycleDiscretionary"`
	PaymentPeriodStart     string                  `json:"paymentPeriodStart"`
	PaidByPayday           *float64                `json:"paidByPayday" doc:"Non-card cash bills paid through the payoff date"`
	UnpaidByPayday         *float64                `json:"unpaidByPayday" doc:"Non-card cash bills still unpaid through the payoff date; does not depend on statement estimate availability"`
	Statements             []SafeSpendingStatement `json:"statements"`
}

type SafeSpendingStatement struct {
	AccountID   string `json:"accountId"`
	Name        string `json:"name"`
	ClosingDate string `json:"closingDate"`
	Kind        string `json:"kind" enum:"closed,estimated"`
	// Closed rows carry the billed balance at close. Estimated rows carry the
	// projected payoff after payments; post-close payments never rewrite a close.
	Amount *float64 `json:"amount"`
}

type SafeSpendingBaseline struct {
	AccountID        string   `json:"accountId"`
	AccountName      string   `json:"accountName"`
	ObservedAt       *int64   `json:"observedAt"`
	PostedBalance    *float64 `json:"postedBalance"`
	AvailableBalance *float64 `json:"availableBalance"`
	Basis            string   `json:"basis"`
	Status           string   `json:"status"`
	Reasons          []string `json:"reasons"`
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
	UncoveredHold *float64 `json:"-"`
}
