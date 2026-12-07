# Accounts

Alex adds a checking account and records that it held $1,200 on April 1. A posted $30 purchase later that day brings its current balance to $1,170. The $1,200 observation is still visible as a **balance check**: a balance reported at a particular instant. The current position uses the latest check at or before the requested instant and applies recorded movements after it. Without a check it starts the replay at zero, which is a calculation baseline, not evidence that the bank reported zero.

The account kind tells the app what the balance represents. Checking and savings are **cash**, brokerage holdings are **investment**, a home can be **property**, a loan is **debt**, and a revolving card is a **credit card**. A card with a zero balance remains a card. The kind controls which tools use the account, such as which accounts Safe Spending can track as credit cards.

For linked accounts the bank can report both a posted balance and an available balance. The display basis selects the balance shown on the account. For example, a bank can report $1,200 posted and $1,170 available while a $30 authorization is still pending. A bank figure, its observation time, and a balance calculated from later activity answer different questions.

## A loan displayed as one account

A loan can carry $10,000 of principal and $75 of accrued interest. The Accounts page shows one loan, while the model keeps principal and interest separate so it can charge interest on principal and direct repayments to interest first. Creating the loan saves both accounts, opening balance checks, and the interest and repayment schedules together. The interest schedule uses periodic simple interest at the configured frequency.

![A $200 repayment clears $75 of accrued interest and reduces principal by $125. The single loan now shows $9,875 owed.](diagrams/accounts.svg)

The relationship is saved explicitly. Two accounts with similar names never become a loan by inference. A combined observed figure requires observations of both components at the same instant; otherwise a combined figure would mix dates. Modeled balances for the same date can still be added. A balance goal on the visible loan uses both components.

## Visibility and identity

Disabling an account excludes its balance from the projected net-worth total. The ordinary account view also archives a paid-off liability when the account has payment terms and its latest observed balance rounds to zero. That hides it from the active list without erasing its records. Deleting a grouped loan removes both components and their dependent rows together, and a bank link or bank-owned records on either component can block deletion.

The account list can show a business logo when it recognizes the linked institution, linked account name, or owner's name. For example, a linked account can show its issuer even if Alex names it “Travel card.” An unrecognized or ambiguous name gets the generic account icon. Recognition changes neither the account kind nor the balance.

| Behavior | Code |
| --- | --- |
| Current position and account display | `backend/internal/domain/position.go`, `backend/internal/domain/account_display.go` |
| Loan creation and editing | `backend/internal/api/model/loans.go` |
| Business recognition | `backend/internal/businesslogos` |
