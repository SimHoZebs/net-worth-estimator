# Card statements

Alex's credit card closes on the 19th. If the card owed $420 at the end of April 19, that is the **statement balance** for that close. A later $100 payment can leave $320 **remaining** without changing the $420 billed at close. Keeping both figures lets Alex see separately what the period cost and how much is still owed.

![A later $100 payment reduces what is still owed to $320, while the April 19 statement still shows $420 billed.](diagrams/card-statements.svg)

## Reconstruct a closing balance

The closing day is the day of the month on which charges stop belonging to one billing cycle and start belonging to the next. A close on the 31st falls on the last day of shorter months. The app reconstructs a closed statement from an observed bank balance and posted movements. For example, if the first observation after April 19 shows $450 owed and the only intervening movement was a $30 purchase, it can work backward to $420. It can also work forward from an observation at or before the close. An unresolved movement or lack of balance evidence can leave the close unpriced.

An open statement is an estimate because its closing balance has not happened yet. If a card has payment terms with a due day, the statement view can attach the corresponding due date after the close. Safe Spending uses its own configured payoff day to decide when to reserve cash.

## Review a payment

Once the destination card is known, the transaction's Suggestions can identify statements to which a payment might apply. A payment equal to the remaining balance is strong evidence, but Alex still decides what to apply. A $100 payment can be applied in part or in full without marking the $420 statement fully paid. Applying it records how the payment covers the statement; it does not create a second movement of money.

In [Safe Spending](safe-spending.md), posted credits reduce the oldest unpaid amount first and any excess carries forward. Paycheck spending room still uses the amount billed, while the cash reserve uses what is outstanding. This is why settling the $420 bill reduces cash still due without freeing $420 of new spending room.

Without a closing day the app cannot place charges into statement cycles. It does not invent a billing date. Alex can set the day on the account or review the closing-day evidence from [Analysis](analysis.md). Until it is known, calculations that depend on that tracked card's statement can be unavailable.

| Behavior | Code |
| --- | --- |
| Closing cadence, evidence and statement history | `backend/internal/cardstatements` |
| Payment suggestions and applications | `backend/internal/domain/statement_payments.go`, `backend/internal/api/model/card_statements.go` |
