# Money flows

Alex wants to know where April's checking deposits went. Money flows shows the accounts and outside parties that sent or received money. Alex can select a connection in the diagram or table to inspect the movements behind it. A thicker connection represents a larger amount, rather than a larger number of transactions.

The date range starts at the current calendar month. Alex can change it, focus on one account, and choose which movements to show. **Recorded** movements come from the transaction history; **Planned** movements come from the payment events in the [projection](projection.md). A planned payment that can move only $70 contributes the $70 moved rather than the $100 requested. Balance checks establish starting-balance coverage but are not themselves money movements.

## A transfer stays inside the model

A $200 move from checking to savings is one transfer. If the bank delivers a $200 withdrawal and a separate $200 deposit, a matched pair can be shown as that one transfer rather than as $200 received from outside plus $200 sent outside. Unmatched rows retain the movement that is actually known. This is why reviewing a transfer match can change the reported flow without changing either bank row.

![Two matched bank rows, a $200 checking withdrawal and a $200 savings deposit, become one $200 checking-to-savings flow.](diagrams/money-flows.svg)

The table preserves exact figures and the underlying movements when a diagram cannot represent the window. For example, transfers from checking to savings and back again form a loop that the directional layout cannot draw. Missing starting observations are reported as partial coverage rather than silently presented as complete history.

| Behavior | Code |
| --- | --- |
| Building and serving flows | `backend/internal/domain/flowgraph.go`, `backend/internal/api/projections/flows.go` |
| Date, account and movement filters, diagram and detail | `frontend/src/pages/flows` |
