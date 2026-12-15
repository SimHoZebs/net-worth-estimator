package types

// SafeSpendingSummary is the paycheck ledger: one period per scheduled
// paycheck from the latest received paycheck through the income horizon,
// plus the separate cash check that covers bills and card payoffs dated
// before the next paycheck. The two are never added together.
type SafeSpendingSummary struct {
	// Revision is the model revision the summary was built from. Internal
	// coherence readers use it; the wire never serves it.
	Revision  string                 `json:"-"`
	CashAsOf  string                 `json:"cashAsOf" doc:"UTC calendar date of the cash evidence cut"`
	Reasons   []string               `json:"reasons"`
	Cash      SafeSpendingCash       `json:"cash"`
	Paychecks []SafeSpendingPaycheck `json:"paychecks"`
	// Bills is the internal received-period bill list behind the paycheck
	// rows; it is computed server-side and never served.
	Bills                    []SafeSpendingBill `json:"-"`
	PeriodStart              string             `json:"periodStart" doc:"Inclusive UTC start date of the window for bills and the cash check: the latest received paycheck, or the cash cut when no paycheck has been received and the first published paycheck is upcoming"`
	NextPaycheck             *string            `json:"nextPaycheck" doc:"Date of the next paycheck after the cash cut, bounding the first ledger period"`
	ForecastCashRoom         *float64           `json:"forecastCashRoom" doc:"Lowest projected cash balance; signed"`
	EffectiveCashAccountIDs  []string           `json:"effectiveCashAccountIds" doc:"Cash account ids the server used; the single source for activity filtering"`
	EffectiveCardAccountIDs  []string           `json:"effectiveCardAccountIds" doc:"Tracked card ids the server used; the single source for activity filtering"`
	EffectiveBillScheduleIDs []string           `json:"effectiveBillScheduleIds" doc:"Bill schedule ids the server used"`
	// EffectiveIncomeScheduleIDs publishes the income schedule set the
	// payday ledger used, in model order.
	EffectiveIncomeScheduleIDs []string `json:"effectiveIncomeScheduleIds" doc:"Income schedule ids the server used"`
	// CandidateBillScheduleIDs publishes every eligible bill schedule id the
	// Configure toggles may offer, in model order, regardless of selection.
	CandidateBillScheduleIDs []string `json:"candidateBillScheduleIds" doc:"Every eligible bill schedule id offered in Configure"`
	// CandidateIncomeScheduleIDs publishes every eligible income schedule id
	// the Configure toggles may offer, in model order, regardless of selection.
	CandidateIncomeScheduleIDs []string `json:"candidateIncomeScheduleIds" doc:"Every eligible income schedule id offered in Configure"`
	// CandidateCardAccountIDs publishes every eligible card account id the
	// Configure toggles may offer, in model order, regardless of selection:
	// every enabled declared credit card, from the same owner that computes
	// the effective tracked set.
	CandidateCardAccountIDs []string `json:"candidateCardAccountIds" doc:"Every eligible card account id offered in Configure"`
	// CandidateCashAccountIDs publishes every eligible cash account id the
	// Configure toggles may offer, in model order, regardless of selection:
	// the non-debt accounts the effective cash selection draws from.
	CandidateCashAccountIDs []string `json:"candidateCashAccountIds" doc:"Every eligible cash account id offered in Configure"`
	// ShownPaychecks is the dates of the paychecks the Per-paycheck breakdown
	// shows, in ledger order: a contiguous range of Paychecks computed by
	// the ledger owner. Never null.
	ShownPaychecks []string `json:"shownPaychecks" doc:"Dates of the paychecks the Per-paycheck breakdown shows, in ledger order; never null"`
	// PlannedPurchases is every queued purchase in queue order with its
	// placement on the paycheck ledger. Disabled purchases are excluded.
	PlannedPurchases []PlannedPurchaseSummary `json:"plannedPurchases"`
}

// SafeSpendingCash is the cash check: spendable cash now, plus a ledger
// paycheck dated exactly today that is not already in cash, minus the direct
// bills and card payoffs dated before the next paycheck. Placed purchases
// count in due/spare: a placed cash purchase dated before the next paycheck,
// and a card purchase whose payoff falls before it; set-asides are not cash
// movements. Spare is signed: a negative spare means cash is short.
type SafeSpendingCash struct {
	Available             *float64 `json:"available"`
	PaycheckToday         *float64 `json:"paycheckToday"`
	DueBeforeNextPaycheck *float64 `json:"dueBeforeNextPaycheck"`
	Spare                 *float64 `json:"spare"`
	// DueItems itemizes every counted contribution behind
	// DueBeforeNextPaycheck, in date order; never null. Contributions whose
	// known amount is exactly zero in cents are omitted. When
	// DueBeforeNextPaycheck is known, item amounts sum to it exactly
	// in cents. When it is unknown, every contribution found is still
	// listed, with null amount for the unknown ones.
	DueItems []SafeSpendingDueItem `json:"dueItems" doc:"Every counted contribution to dueBeforeNextPaycheck in date order; known-zero contributions are omitted; never null"`
}

// SafeSpendingDueItem is one counted contribution to
// SafeSpendingCash.DueBeforeNextPaycheck. kind "bill" is a direct bill,
// kind "statement" is a card payoff (CardAccountID names the card; Date is
// its payoff date), kind "purchase" is a placed purchase
// draw (PurchaseID names it). Amount is null when the contribution's amount
// is unknown. BillID and Name are set for bills; Name holds the bill name.
type SafeSpendingDueItem struct {
	Kind   string   `json:"kind" enum:"bill,statement,purchase"`
	Date   string   `json:"date" doc:"UTC calendar date the amount is due"`
	Amount *float64 `json:"amount" doc:"Contribution in dollars; null when unknown"`
	// BillID identifies a kind=bill row.
	BillID string `json:"billId,omitempty" doc:"Direct-bill id for kind=bill"`
	// Name is the bill name for kind=bill.
	Name string `json:"name,omitempty" doc:"Bill name for kind=bill"`
	// CardAccountID identifies the card for kind=statement.
	CardAccountID string `json:"cardAccountId,omitempty" doc:"Card account id for kind=statement"`
	// PurchaseID identifies the planned purchase for kind=purchase.
	PurchaseID string `json:"purchaseId,omitempty" doc:"Planned purchase id for kind=purchase"`
}

// SafeSpendingPaycheck is one paycheck period, from its paycheck date through
// the day before the next paycheck. Left is the paycheck minus its card
// statements, direct bills and savings goal: how much more the cards feeding
// this paycheck can take. It is signed and null when any input is unknown.
type SafeSpendingPaycheck struct {
	Date string `json:"date"`
	// PeriodEnd is the inclusive UTC end date of the paycheck period, the
	// day before the next paycheck. It is internal date arithmetic for the
	// cash timeline and never served.
	PeriodEnd  string                          `json:"-"`
	Amount     *float64                        `json:"amount"`
	Received   bool                            `json:"received" doc:"Whether the paycheck date is on or before the cash cut"`
	Statements []SafeSpendingPaycheckStatement `json:"statements"`
	// BillsTotal is the internal in-period direct-bill total behind
	// BillsPaid and BillsScheduled; left computation reads it, the wire
	// never serves it.
	BillsTotal *float64 `json:"-"`
	// BillsPaid is the in-period direct bills already paid or held (status
	// paid or pending), BillsScheduled the unpaid remainder. When known,
	// they sum to BillsTotal in cents.
	BillsPaid      *float64 `json:"billsPaid" doc:"In-period direct bills already paid or held"`
	BillsScheduled *float64 `json:"billsScheduled" doc:"In-period direct bills still unpaid"`
	// Bills are the in-period direct bills behind BillsPaid/BillsScheduled,
	// in date order; never null.
	Bills       []SafeSpendingBill `json:"bills" doc:"In-period direct bills behind billsPaid/billsScheduled, in date order; never null"`
	SavingsGoal float64            `json:"savingsGoal"`
	Left        *float64           `json:"left"`
	// CashLow is the lowest projected cash balance within this paycheck's
	// period on the same dated timeline that reports forecastCashRoom. The
	// first published paycheck's window starts at the cash cut using the
	// cash available now; every later paycheck's window starts on its
	// paycheck date after that day's income lands, so the low is the
	// minimum after each dated checkpoint inside the window and never the
	// pre-paycheck carried balance; a window with no dated checkpoint keeps
	// the carried balance. Null when cash is unknown
	// or any event in the window is unpriced.
	CashLow *float64 `json:"cashLow" doc:"Lowest projected cash balance within this paycheck period"`
	// Purchases are the planned-purchase draws on this paycheck, in queue
	// order; PurchasesTotal is their sum. Left subtracts PurchasesTotal.
	Purchases      []PlannedPurchaseDraw `json:"purchases"`
	PurchasesTotal *float64              `json:"purchasesTotal"`
}

// SafeSpendingPaycheckStatement is one card statement paid by a paycheck. The
// payoff date after its close maps it to the latest paycheck on or before
// that date. Closed statements carry their billed balance, the open statement
// carries recorded spending so far, and scheduled statements carry scheduled
// card charges dated after the cash cut.
type SafeSpendingPaycheckStatement struct {
	CardAccountID string `json:"cardAccountId"`
	Start         string `json:"start" doc:"Day after the previous statement close"`
	Close         string `json:"close"`
	// PayoffDate maps the statement to its funding paycheck; internal
	// dedupe arithmetic, never served.
	PayoffDate string   `json:"-"`
	Amount     *float64 `json:"amount"`
	Kind       string   `json:"kind" enum:"closed,open,scheduled"`
	// Outstanding is the remainder still owed after payments; used for the
	// cash check and timeline. Amount is the billed or so-far amount used
	// for left; payments never reduce amount. Null when unknown.
	Outstanding *float64 `json:"outstanding"`
}

type SafeSpendingBill struct {
	ID            string  `json:"id"`
	TransactionID *string `json:"transactionId"`
	// ActualDate is the posted settlement day behind a paid row. Internal
	// readers use it; the wire never serves it.
	ActualDate *string `json:"-"`
	ScheduleID *string `json:"scheduleId"`
	// AccountID is the bill schedule's source account. Internal readers
	// use it; the wire never serves it.
	AccountID string   `json:"-"`
	Name      string   `json:"name"`
	Date      string   `json:"date"`
	Amount    *float64 `json:"amount"`
	Status    string   `json:"status" enum:"paid,unpaid,pending,unknown"`
}

// PlannedPurchaseDraw is one planned-purchase amount applied to a paycheck.
// kind "buy" is a whole-purchase draw; kind "set-aside" is a save-over-time
// reservation. Both reduce left; purchasesTotal is their sum.
type PlannedPurchaseDraw struct {
	PurchaseID string  `json:"purchaseId"`
	Amount     float64 `json:"amount"`
	Kind       string  `json:"kind" enum:"buy,set-aside"`
}

// PlannedPurchaseSummary is one queued purchase's placement on the paycheck
// ledger. status placed = buy from one paycheck; saving = save over time,
// covered by its covering paycheck; unplaced = cannot be placed (reason);
// excluded = disabled. Not placed means no invented date; unknown never
// becomes zero.
type PlannedPurchaseSummary struct {
	PurchaseID     string   `json:"purchaseId"`
	Status         string   `json:"status" enum:"placed,saving,unplaced,excluded"`
	BuyDate        *string  `json:"buyDate"`
	PaycheckDate   *string  `json:"paycheckDate"`
	SavedByHorizon *float64 `json:"savedByHorizon"`
	Reason         *string  `json:"reason"`
}
