# Inbox

Sam shares a $40 dinner transaction with Alex. The Inbox lets Alex review it and decide whether to save a copy in Alex's own transactions. The preview is available only while the original is still shared with Alex.

| Inbox state | What Alex can expect |
| --- | --- |
| Pending | A share is waiting for a decision. Alex can accept it or decline it. |
| Accepted | Alex saved a separate, editable copy. Accepting twice does not add a second copy. |
| Declined | Alex turned down the share. For a direct share, this also removes Alex from that transaction's direct audience; it does not cancel an independent group grant. |
| Canceled | Access to a share was withdrawn before a decision. The transaction content is no longer shown. |

![A received share starts pending. Alex can accept or decline it, or it can be canceled if Sam withdraws access.](diagrams/inbox.svg)

Dismissal hides an item without changing the decision, and Alex can show dismissed items again. Marking an item read or unread changes the Inbox badge without changing access. If Sam withdraws access after Alex accepts, Alex keeps the independent copy.

## Activity

The Activity tab also shows background work. [Analysis](analysis.md) reads saved bank evidence; Activity shows whether that work is running or has encountered a problem. The findings are reviewed where their evidence is shown, rather than accepted as transaction shares. [Evaluations](evaluations.md) calculate with the projection on pages that request them; the indicator beside Inbox reflects work in progress. These activity indicators do not need an inbox decision.

| Behavior | Code |
| --- | --- |
| Received-share states and actions | `backend/internal/inbox`, `frontend/src/pages/InboxPage.tsx` |
| Background activity | `frontend/src/pages/InboxActivity.tsx` |
