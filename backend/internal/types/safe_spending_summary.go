package types

// SafeSpendingSummary is a near-term cash read from recorded evidence. The
// fields below marked "omitted" remain in the JSON contract for shape
// compatibility; the evidence-only build leaves them nil or zero. They are not
// inferred from a payday, a spending cycle, or a payment pace.
type SafeSpendingSummary struct {
	Revision          string                 `json:"revision"`
	CashAsOf          string                 `json:"cashAsOf" doc:"UTC calendar date of the cash evidence cut"`
	Status            string                 `json:"status"`
	Reasons           []string               `json:"reasons"`
	Baselines         []SafeSpendingBaseline `json:"baselines"`
	CheckingAvailable *float64               `json:"checkingAvailable"`
	Bills             []SafeSpendingBill     `json:"bills"`
	// Omitted: no next income is forecast.
	Payday *string `json:"payday"`
	// Omitted: no cycle has a funding paycheck.
	CycleFundingPayday *string `json:"cycleFundingPayday" doc:"Paycheck funding the active spending cycle; Payday stays the actual next income"`
	// Omitted: no card payoff date is scheduled.
	PayoffDate string `json:"payoffDate"`
	// Omitted: no next income is forecast.
	ExpectedPay *float64 `json:"expectedPay"`
	// Omitted: no payday partitions the bill ledger.
	PrePaydayBills *float64 `json:"prePaydayBills"`
	// Omitted: no payday partitions the bill ledger.
	PaydayBills *float64 `json:"paydayBills"`
	// Omitted: card payoff amounts are shown as statement evidence only.
	StatementReserve *float64 `json:"statementReserve"`
	// Omitted: no payday partitions the cash read.
	PrePaydayRoom *float64 `json:"prePaydayRoom"`
	// Omitted: no payday partitions the cash read.
	PostIncomeRoom *float64 `json:"postIncomeRoom"`
	// Omitted: no payday partitions the cash read.
	PaymentRoom *float64 `json:"paymentRoom"`
	// Omitted: no card payoff capacity is forecast.
	CardPayoffCapacity *float64 `json:"cardPayoffCapacity"`
	// Omitted: no spending reset is computed.
	CycleReset string `json:"cycleReset"`
	// Omitted: no spending cycle is computed.
	CycleStart string `json:"cycleStart" doc:"Inclusive UTC start date of the active spending cycle, beginning on the configured reset day"`
	// Omitted: no spending cycle is computed.
	CycleEnd string `json:"cycleEnd" doc:"Inclusive UTC end date of the active spending cycle, the day before the next reset; recorded transaction activity is also capped at cashAsOf"`
	// Omitted: no spending reset is computed.
	DaysUntilReset int `json:"daysUntilReset"`
	// Omitted: no spending cycle is computed.
	NextCycleEnd string `json:"nextCycleEnd"`
	// Omitted: no paycheck-funded budget is computed.
	IncomeFunded *float64 `json:"incomeFunded"`
	// Omitted: no paycheck-funded budget is computed.
	SavingsAllowance *float64 `json:"savingsAllowance"`
	// Omitted: no future cash timeline is projected.
	ForecastCashRoom *float64 `json:"forecastCashRoom" doc:"Lowest projected cash balance; signed"`
	// Omitted: no paycheck-funded budget is computed.
	FundingRoom *float64 `json:"fundingRoom"`
	// Omitted: no future income is forecast.
	NextCycleIncome *float64 `json:"nextCycleIncome"`
	// Omitted: no paycheck-funded budget is computed.
	NextCycleCarryover *float64 `json:"nextCycleCarryover"`
	// Omitted: no paycheck-funded budget is computed.
	NextCycleDiscretionary *float64 `json:"nextCycleDiscretionary"`
	// Omitted: no payment period is computed.
	PaymentPeriodStart string `json:"paymentPeriodStart"`
	// Omitted: no payment period is computed.
	PaidByPayday *float64 `json:"paidByPayday" doc:"Non-card cash bills paid through the payoff date; excludes card payoffs reported separately in statementReserve"`
	// Omitted: no payment period is computed.
	UnpaidByPayday *float64 `json:"unpaidByPayday" doc:"Non-card cash bills still unpaid through the payoff date; excludes card payoffs reported separately in statementReserve and does not depend on statement estimate availability"`
	// SafeToSpend is recorded cash less the near-term commitments the evidence
	// can price, floored at zero. It stays unknown when a commitment is unpriced.
	SafeToSpend *float64                `json:"safeToSpend"`
	Statements  []SafeSpendingStatement `json:"statements"`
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
