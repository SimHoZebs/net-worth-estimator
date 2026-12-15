package types

// SpendingReview is one anchored period of recorded spending, grouped by
// category group and category. A paycheck period is the period containing
// the anchor when income schedules are configured; otherwise the calendar
// month containing the anchor. Totals are signed dollars with refunds kept
// as credits, null when any contributing amount is unknown. The Activity
// field carries the server-selected Safe Spending Details rows for the
// received period (the summary window), so Details rendering shares one
// selection owner with this review. AnchoredActivity carries the same
// server-selected rows for the anchored period's counting transactions.
type SpendingReview struct {
	Revision   string `json:"revision"`
	Anchor     string `json:"anchor" doc:"Period anchor date in YYYY-MM-DD form; defaults to cashAsOf"`
	CashAsOf   string `json:"cashAsOf" doc:"UTC calendar date of the cash evidence cut"`
	PeriodKind string `json:"periodKind" enum:"paycheck,calendarMonth" doc:"Whether the anchored period follows the paycheck ledger or the calendar"`
	// PeriodStart and PeriodEnd bound the full anchored period. Through is
	// the inclusive day rows are actually counted through: PeriodEnd
	// truncated to CashAsOf, so a current period never counts future rows.
	PeriodStart string `json:"periodStart" doc:"Inclusive UTC start of the anchored period"`
	PeriodEnd   string `json:"periodEnd" doc:"Inclusive UTC end of the anchored period"`
	Through     string `json:"through" doc:"Inclusive UTC day through which rows are counted; periodEnd truncated to cashAsOf"`
	// Total and Count cover every counting row: all groups plus the
	// Uncategorized row. Total is null when any counting row amount is
	// unknown. Cash payments (structural own-account transfers) never count.
	// Count is distinct counting transactions: a transaction with receipt
	// item allocations counts once in the review total, and once in each
	// category it allocates to (see the per-category counts).
	Total *float64 `json:"total" doc:"Anchored-period spending total in dollars; null when any contributing amount is unknown"`
	Count int      `json:"count" doc:"Number of distinct transactions counted in the anchored period"`
	// Groups are the category groups present in the anchored period, in
	// CategoryKeys order. A group total includes its categories and its
	// needs-a-category rows.
	Groups []SpendingGroup `json:"groups" doc:"Category groups present in the anchored period"`
	// Uncategorized is the row for counting transactions with no valid
	// category assignment. It is always present, zero when none counted.
	Uncategorized SpendingUncategorizedRow `json:"uncategorized" doc:"Counting transactions with no valid category"`
	// Merchants groups counting transactions by normalized merchant key.
	// Rows whose name carries no merchant key are omitted here but remain
	// in the category totals.
	Merchants []SpendingMerchant `json:"merchants" doc:"Counting transactions grouped by normalized merchant key, largest total first"`
	// Recurring lists counting transactions claimed by an enabled
	// schedule. It overlaps the category totals and is never added to them.
	Recurring []SpendingRecurringCharge `json:"recurring" doc:"Counting transactions claimed by an enabled schedule; overlaps totals, never added"`
	// Activity is the server-selected recorded activity for the received
	// period (the Safe Spending summary window), independent of the anchor.
	Activity SpendingActivity `json:"activity" doc:"Server-selected recorded activity for the received period"`
	// AnchoredActivity carries one server-selected activity row for every
	// counting transaction in the anchored period, so drill-downs render
	// the server's direction, flow, counterparty route, and signed
	// spending amount in past periods too, including confirmed-transfer
	// treatment the saved row alone cannot show.
	AnchoredActivity []SpendingActivityRow `json:"anchoredActivity" doc:"Server-selected activity rows for the anchored period's counting transactions"`
}

// SpendingGroup is one category group's anchored-period figures. Typical
// is the median of the preceding periods' group totals, null below three
// preceding periods or when any of those period totals is unknown. Count is
// distinct transactions allocating to the group: a transaction allocating
// to two categories in one group counts once here and once in each of those
// categories.
type SpendingGroup struct {
	Group   string   `json:"group" enum:"INCOME,TRANSFER_IN,TRANSFER_OUT,LOAN_PAYMENTS,BANK_FEES,ENTERTAINMENT,FOOD_AND_DRINK,GENERAL_MERCHANDISE,HOME_IMPROVEMENT,MEDICAL,PERSONAL_CARE,GENERAL_SERVICES,GOVERNMENT_AND_NON_PROFIT,TRANSPORTATION,TRAVEL,RENT_AND_UTILITIES"`
	Total   *float64 `json:"total" doc:"Group total in dollars including needs-a-category rows; null when any contributing amount is unknown"`
	Count   int      `json:"count" doc:"Distinct transactions allocating to this group"`
	Average *float64 `json:"average" doc:"Mean allocated amount per transaction in dollars; null when total is null"`
	Typical *float64 `json:"typical" doc:"Median of the preceding periods' group totals in dollars; null below three preceding periods"`
	// NeedsCategory holds counting rows whose category is a group key
	// with leaves: the group is known, no leaf applies yet.
	NeedsCategoryTotal          *float64             `json:"needsCategoryTotal" doc:"Needs-a-category subtotal in dollars; null when any such amount is unknown"`
	NeedsCategoryCount          int                  `json:"needsCategoryCount" doc:"Distinct transactions with a needs-a-category allocation"`
	NeedsCategoryTransactionIDs []string             `json:"needsCategoryTransactionIds"`
	NeedsCategoryAllocations    []SpendingAllocation `json:"needsCategoryAllocations,omitempty" doc:"Partial needs-a-category allocations: one entry per transaction whose allocated amount differs from its full transaction amount"`
	Categories                  []SpendingCategory   `json:"categories" doc:"Assignable categories present in this group"`
	TransactionIDs              []string             `json:"transactionIds" doc:"Every counting transaction in this group, in activity order"`
}

// SpendingCategory is one assignable category's anchored-period figures
// inside its group. Typical mirrors the group rule.
type SpendingCategory struct {
	Category       string   `json:"category" enum:"INCOME,TRANSFER_IN,TRANSFER_OUT,LOAN_PAYMENTS,BANK_FEES,ENTERTAINMENT,FOOD_AND_DRINK,GENERAL_MERCHANDISE,HOME_IMPROVEMENT,MEDICAL,PERSONAL_CARE,GENERAL_SERVICES,GOVERNMENT_AND_NON_PROFIT,TRANSPORTATION,TRAVEL,RENT_AND_UTILITIES,TRANSFER_IN_ACCOUNT_TRANSFER,TRANSFER_IN_FROM_PEOPLE,TRANSFER_OUT_ACCOUNT_TRANSFER,TRANSFER_OUT_PAYMENTS_TO_PEOPLE,BANK_FEES_INTEREST_CHARGED,BANK_FEES_CHARGES,ENTERTAINMENT_STREAMING,ENTERTAINMENT_MOVIES_AND_EVENTS,ENTERTAINMENT_GAMES_AND_HOBBIES,FOOD_AND_DRINK_GROCERIES,FOOD_AND_DRINK_DINING_OUT,FOOD_AND_DRINK_COFFEE,FOOD_AND_DRINK_DELIVERY,GENERAL_MERCHANDISE_CLOTHING_AND_ACCESSORIES,GENERAL_MERCHANDISE_ELECTRONICS,GENERAL_MERCHANDISE_GIFTS,GENERAL_MERCHANDISE_GENERAL_SHOPPING,MEDICAL_PHARMACY,MEDICAL_CARE,PERSONAL_CARE_GYMS_AND_FITNESS,PERSONAL_CARE_HAIR_AND_BEAUTY,GENERAL_SERVICES_INSURANCE,GENERAL_SERVICES_SOFTWARE_AND_SUBSCRIPTIONS,GENERAL_SERVICES_PETS,GENERAL_SERVICES_OTHER_SERVICES,GOVERNMENT_AND_NON_PROFIT_TAXES_AND_GOVERNMENT_FEES,GOVERNMENT_AND_NON_PROFIT_DONATIONS,TRANSPORTATION_PUBLIC_TRANSIT,TRANSPORTATION_GAS,TRANSPORTATION_PARKING_AND_TOLLS,TRANSPORTATION_TAXIS_AND_RIDE_SHARES,TRANSPORTATION_BIKES_AND_SCOOTERS,TRANSPORTATION_CAR_UPKEEP,RENT_AND_UTILITIES_HOUSING_BILLS,RENT_AND_UTILITIES_PHONE"`
	Total          *float64 `json:"total" doc:"Category total in dollars; null when any contributing amount is unknown"`
	Count          int      `json:"count" doc:"Transactions allocating to this category; a transaction counts once per category it allocates to"`
	Average        *float64 `json:"average" doc:"Mean allocated amount per transaction in dollars; null when total is null"`
	Typical        *float64 `json:"typical" doc:"Median of the preceding periods' category totals in dollars; null below three preceding periods"`
	TransactionIDs []string `json:"transactionIds" doc:"Counting transactions in this category, in activity order"`
	// Allocations carries one entry per counted transaction whose
	// allocated amount for this category differs from its full
	// transaction amount (a receipt item split). Transactions allocated
	// in full have no entry; their drill row shows the transaction amount.
	Allocations []SpendingAllocation `json:"allocations,omitempty" doc:"Partial allocations: one entry per transaction whose allocated amount differs from its full transaction amount"`
}

// SpendingAllocation is one transaction's allocated amount inside the
// category, needs-a-category, or uncategorized bucket that carries it.
// Amount is never unknown: partial entries exist only for counted
// transactions whose amount is known.
type SpendingAllocation struct {
	TransactionID string  `json:"transactionId"`
	Amount        float64 `json:"amount" doc:"Signed allocated spending amount in dollars"`
}

// SpendingUncategorizedRow is the anchored-period figure for counting
// transactions with no valid category assignment.
type SpendingUncategorizedRow struct {
	Total          *float64             `json:"total" doc:"Uncategorized total in dollars; null when any contributing amount is unknown"`
	Count          int                  `json:"count" doc:"Distinct transactions with an uncategorized allocation"`
	Average        *float64             `json:"average" doc:"Mean allocated amount per transaction in dollars; null when total is null"`
	Typical        *float64             `json:"typical" doc:"Median of the preceding periods' uncategorized totals in dollars; null below three preceding periods"`
	TransactionIDs []string             `json:"transactionIds" doc:"Counting uncategorized transactions, in activity order"`
	Allocations    []SpendingAllocation `json:"allocations,omitempty" doc:"Partial uncategorized allocations: one entry per transaction whose allocated amount differs from its full transaction amount"`
}

// SpendingMerchant is one normalized merchant key's anchored-period total.
type SpendingMerchant struct {
	MerchantKey    string   `json:"merchantKey" doc:"Normalized merchant key grouping the transactions"`
	Name           string   `json:"name" doc:"Exemplar transaction name, the most frequent name for the key"`
	Total          *float64 `json:"total" doc:"Merchant total in dollars; null when any contributing amount is unknown"`
	Count          int      `json:"count"`
	TransactionIDs []string `json:"transactionIds" doc:"Counting transactions for this merchant, in activity order"`
}

// SpendingRecurringCharge is one counting transaction claimed by an
// enabled schedule. It overlaps the category totals.
type SpendingRecurringCharge struct {
	ScheduleID     string   `json:"scheduleId"`
	ScheduleName   string   `json:"scheduleName"`
	TransactionID  string   `json:"transactionId"`
	Date           string   `json:"date" doc:"UTC calendar day of the transaction"`
	Name           string   `json:"name"`
	SpendingAmount *float64 `json:"spendingAmount" doc:"Signed spending effect in dollars; null when the amount is unknown"`
	Category       string   `json:"category,omitempty" enum:"INCOME,TRANSFER_IN,TRANSFER_OUT,LOAN_PAYMENTS,BANK_FEES,ENTERTAINMENT,FOOD_AND_DRINK,GENERAL_MERCHANDISE,HOME_IMPROVEMENT,MEDICAL,PERSONAL_CARE,GENERAL_SERVICES,GOVERNMENT_AND_NON_PROFIT,TRANSPORTATION,TRAVEL,RENT_AND_UTILITIES,TRANSFER_IN_ACCOUNT_TRANSFER,TRANSFER_IN_FROM_PEOPLE,TRANSFER_OUT_ACCOUNT_TRANSFER,TRANSFER_OUT_PAYMENTS_TO_PEOPLE,BANK_FEES_INTEREST_CHARGED,BANK_FEES_CHARGES,ENTERTAINMENT_STREAMING,ENTERTAINMENT_MOVIES_AND_EVENTS,ENTERTAINMENT_GAMES_AND_HOBBIES,FOOD_AND_DRINK_GROCERIES,FOOD_AND_DRINK_DINING_OUT,FOOD_AND_DRINK_COFFEE,FOOD_AND_DRINK_DELIVERY,GENERAL_MERCHANDISE_CLOTHING_AND_ACCESSORIES,GENERAL_MERCHANDISE_ELECTRONICS,GENERAL_MERCHANDISE_GIFTS,GENERAL_MERCHANDISE_GENERAL_SHOPPING,MEDICAL_PHARMACY,MEDICAL_CARE,PERSONAL_CARE_GYMS_AND_FITNESS,PERSONAL_CARE_HAIR_AND_BEAUTY,GENERAL_SERVICES_INSURANCE,GENERAL_SERVICES_SOFTWARE_AND_SUBSCRIPTIONS,GENERAL_SERVICES_PETS,GENERAL_SERVICES_OTHER_SERVICES,GOVERNMENT_AND_NON_PROFIT_TAXES_AND_GOVERNMENT_FEES,GOVERNMENT_AND_NON_PROFIT_DONATIONS,TRANSPORTATION_PUBLIC_TRANSIT,TRANSPORTATION_GAS,TRANSPORTATION_PARKING_AND_TOLLS,TRANSPORTATION_TAXIS_AND_RIDE_SHARES,TRANSPORTATION_BIKES_AND_SCOOTERS,TRANSPORTATION_CAR_UPKEEP,RENT_AND_UTILITIES_HOUSING_BILLS,RENT_AND_UTILITIES_PHONE"`
	CategorySource string   `json:"categorySource,omitempty" enum:"bank,inferred,user"`
}

// SpendingActivity is the server-selected recorded activity for the
// received period: the selection Safe Spending Details renders. Spending
// rows are non-transfer spending; CashPayments are the outgoing cash legs
// of structural transfers, shown once and never counted as spending.
type SpendingActivity struct {
	Spending          []SpendingActivityRow `json:"spending" doc:"Non-transfer spending rows, newest first"`
	CashPayments      []SpendingActivityRow `json:"cashPayments" doc:"Outgoing cash legs of structural transfers, newest first"`
	Total             *float64              `json:"total" doc:"Spending-row total in dollars; null when any spending amount is unknown"`
	ByCard            []SpendingByCard      `json:"byCard" doc:"Spending total per tracked card, in effective card order"`
	CashPaymentsTotal *float64              `json:"cashPaymentsTotal" doc:"Cash-payment total in dollars; null when any cash-payment amount is unknown"`
	Count             int                   `json:"count" doc:"Spending rows plus cash-payment rows"`
}

// SpendingByCard is one tracked card's spending-row total.
type SpendingByCard struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Amount *float64 `json:"amount" doc:"Card spending total in dollars; null when any contributing amount is unknown"`
}

// SpendingActivityRow is one selected recorded row.
type SpendingActivityRow struct {
	TransactionID         string   `json:"transactionId"`
	Date                  string   `json:"date" doc:"UTC calendar day of the transaction"`
	SortDate              string   `json:"sortDate" doc:"Ordering instant or day for the row"`
	Name                  string   `json:"name"`
	Direction             string   `json:"direction" enum:"in,out"`
	Flow                  string   `json:"flow" enum:"income,expense,transfer"`
	Amount                float64  `json:"amount" doc:"Unsigned transaction amount in dollars"`
	SpendingAmount        float64  `json:"spendingAmount" doc:"Signed spending effect in dollars; refunds are negative and transfers zero"`
	SpendingAmountUnknown bool     `json:"spendingAmountUnknown"`
	AmountKnown           bool     `json:"amountKnown"`
	Pending               bool     `json:"pending"`
	SourceAccountID       *string  `json:"sourceAccountId"`
	Destinations          []string `json:"destinations"`
	Category              string   `json:"category,omitempty" enum:"INCOME,TRANSFER_IN,TRANSFER_OUT,LOAN_PAYMENTS,BANK_FEES,ENTERTAINMENT,FOOD_AND_DRINK,GENERAL_MERCHANDISE,HOME_IMPROVEMENT,MEDICAL,PERSONAL_CARE,GENERAL_SERVICES,GOVERNMENT_AND_NON_PROFIT,TRANSPORTATION,TRAVEL,RENT_AND_UTILITIES,TRANSFER_IN_ACCOUNT_TRANSFER,TRANSFER_IN_FROM_PEOPLE,TRANSFER_OUT_ACCOUNT_TRANSFER,TRANSFER_OUT_PAYMENTS_TO_PEOPLE,BANK_FEES_INTEREST_CHARGED,BANK_FEES_CHARGES,ENTERTAINMENT_STREAMING,ENTERTAINMENT_MOVIES_AND_EVENTS,ENTERTAINMENT_GAMES_AND_HOBBIES,FOOD_AND_DRINK_GROCERIES,FOOD_AND_DRINK_DINING_OUT,FOOD_AND_DRINK_COFFEE,FOOD_AND_DRINK_DELIVERY,GENERAL_MERCHANDISE_CLOTHING_AND_ACCESSORIES,GENERAL_MERCHANDISE_ELECTRONICS,GENERAL_MERCHANDISE_GIFTS,GENERAL_MERCHANDISE_GENERAL_SHOPPING,MEDICAL_PHARMACY,MEDICAL_CARE,PERSONAL_CARE_GYMS_AND_FITNESS,PERSONAL_CARE_HAIR_AND_BEAUTY,GENERAL_SERVICES_INSURANCE,GENERAL_SERVICES_SOFTWARE_AND_SUBSCRIPTIONS,GENERAL_SERVICES_PETS,GENERAL_SERVICES_OTHER_SERVICES,GOVERNMENT_AND_NON_PROFIT_TAXES_AND_GOVERNMENT_FEES,GOVERNMENT_AND_NON_PROFIT_DONATIONS,TRANSPORTATION_PUBLIC_TRANSIT,TRANSPORTATION_GAS,TRANSPORTATION_PARKING_AND_TOLLS,TRANSPORTATION_TAXIS_AND_RIDE_SHARES,TRANSPORTATION_BIKES_AND_SCOOTERS,TRANSPORTATION_CAR_UPKEEP,RENT_AND_UTILITIES_HOUSING_BILLS,RENT_AND_UTILITIES_PHONE"`
	CategorySource        string   `json:"categorySource,omitempty" enum:"bank,inferred,user"`
	MerchantKey           string   `json:"merchantKey,omitempty" doc:"Normalized merchant key of the transaction name"`
	ScheduleID            *string  `json:"scheduleId,omitempty" doc:"Schedule claimed by the transaction, when present"`
	ClaimOccurrenceDate   *string  `json:"claimOccurrenceDate,omitempty"`
}
