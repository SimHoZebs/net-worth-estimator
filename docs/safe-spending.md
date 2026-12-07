# Safe Spending

Alex has $520 in checking, a $120 bill due before payday, and a $1,400 paycheck expected on May 15. Safe Spending answers two separate questions: how much of the cash already available can be spent, and how much new card spending that paycheck can support. Those amounts cannot be added together. A future paycheck can have room while a bill due before it leaves cash short.

## What is spare today?

**Spare cash** is the available cash left after reserving for bills and card payoffs due before the next paycheck. If the $120 bill is the only unpaid obligation in that window, Alex has $400 spare. An overdue unpaid bill still needs cash. A paycheck expected today can join today's cash when it has not already been accounted for; a deposit dated yesterday with no recorded evidence does not add money today.

The cash timeline goes further, applying expected deposits and debits in date order. Pay dated May 15 can finance a May 15 bill but cannot prevent a May 14 shortfall. The card can show the lowest balance in a period as **With cash**, or call out a later dip below zero. When the app cannot price an obligation or establish available cash, the dependent amount reads **Unavailable** rather than treating the unknown value as zero.

## What can each paycheck support?

The **paycheck ledger** is an ordered list of paychecks and what each funds. Each **paycheck period** runs from payday through the day before the next payday. A recorded deposit that claims a scheduled payday supplies its amount in place of the estimate. Browsing another period changes the paycheck section, not the spare-cash total.

A **statement** is the card bill for a cycle. The paycheck on or before its configured payoff date funds it. If Alex's $1,400 paycheck funds a $500 statement, has $350 in direct bills and a $200 savings goal, **Left for card spending** is $350 before any planned purchases. The Bills paid and Bills scheduled lists distinguish recorded payments from still-expected bills. A card repayment already represented by a statement is not counted again as a direct bill.

The paycheck calculation uses what the card billed; the cash calculation uses what is still outstanding. If Alex already paid $200 of the $500 bill, that reduces the cash still needed for payoff without raising the paycheck's spending room. A tracked card with no known closing day cannot establish which paycheck pays which bill; leaving it tracked can make the dependent totals unavailable.

![The $520 already in cash leaves $400 after reserving $120. Separately, the $1,400 next paycheck leaves $350 after the card, bills and savings.](diagrams/safe-spending.svg)

Settings choose the tracked cash accounts, credit cards, income schedules and bill schedules, plus the payoff day and the savings goal per paycheck. Automatic selection and an explicit empty selection have different meanings. For example, leaving card selection automatic tracks declared credit cards; selecting none leaves them out. The savings goal reduces spending room without making a real transfer.

## Plan an optional purchase

Alex can queue a $300 purchase, choose the funding account and set an earliest date. The queue tries higher-priority purchases first. It looks for a date whose paycheck has room and whose payment preserves the dated cash forecast. A cash purchase reduces cash on the purchase date; a card purchase is charged to the paycheck that funds the card payoff. If an eligible higher-priority purchase cannot fit, it can block those after it.

Alex can also set aside $100 per paycheck. A paycheck that cannot spare the full installment skips it; the purchase can go ahead once enough has accumulated and its payment fits the cash timeline. Set-asides reduce paycheck room, but they do not move cash. These plans are part of the saved model; they do not generate transactions or change the long-term projection.

Safe Spending builds these answers directly from recorded activity, balance evidence, chosen schedules, and settings. It runs as of the current time without using the [projection](projection.md) or its sampled paths. That keeps a near-term cash decision tied to the specific deposits and obligations that can fund it.

| Behavior | Code |
| --- | --- |
| Paycheck ledger, evidence and cash timeline | `backend/internal/safespending/ledger.go`, `backend/internal/safespending/forecast.go` |
| Purchase placement | `backend/internal/safespending/purchases.go`, `backend/internal/api/model/planned_purchases.go` |
| Summary, settings and preview | `backend/internal/api/model/safe_spending_summary.go`, `frontend/src/pages/outlook/safe-spending` |
