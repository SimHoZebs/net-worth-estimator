# Bank sync

Alex connects a bank through SimpleFIN, a service that delivers balances and transaction activity from the bank. Sync creates an account for an unmapped supported bank account. If Alex already models that checking account manually, the link action can replace the manual account with the synced one. The synced account keeps its bank history and takes over the manual account's settings and schedule references. The manual account and its dependent history are removed.

## Repeated deliveries and corrections

A bank can send the same $38 grocery purchase on several syncs. Sync identifies it using the bank's transaction key within the linked account, so repeated deliveries do not add duplicate purchases. It keeps the bank's last supplied facts separately from Alex's editable description and category. On a settled row, a bank correction to amount or posted time updates that field, while a bank description correction updates the retained evidence. Renaming the row or choosing a category does not rewrite that evidence.

A bank balance observation becomes a balance check for its account. Later checks give the current-position calculation a more recent starting point without requiring the app to reconstruct the bank's entire history.

## From authorization to posted charge

A ride can appear as a $20 pending authorization and later post for $22 with a different description or key. If the bank reuses the key, sync updates the same row. With a different key, sync looks for a unique match on the same account and in the same direction, using recognizable merchant text and the merchant's allowed date and amount differences. A successful match updates the hold in place, preserving its occurred date and occurrence claim while recording the actual posted information.

Some merchants capture one authorization in several charges, or combine several authorizations into one. Their matching rules leave the decision to the user. Ambiguous pairs also require review. A missing hold that cannot be settled becomes **Did not post**; a posted charge can still be present separately. The transaction editor can show candidate matches for review. If both sides already claim different scheduled occurrences, the user must release one claim before merging.

![An eligible posted ride charge updates the pending row and keeps its occurred date. Without a match, the posted charge remains separate.](diagrams/bank-sync.svg)

## Refresh and follow-up

The service can refresh on its schedule or accept a manual refresh. It requests up to 90 days on the first successful sync and a rolling 30 days thereafter. Temporary fetch failures can retry, and a provider rate limit can require waiting before another attempt. A failed fetch does not replace the last successful data with an empty result, and an account omitted due to a bank error does not lose its pending holds. Re-delivering a successful response is safe because matches use stored bank identity.

[Analysis](analysis.md) examines the saved evidence separately. An incoming paycheck can therefore appear in Transactions before a suggestion about its pattern is ready. Re-sending unchanged facts does not require another analysis run.

| Behavior | Code |
| --- | --- |
| Connections, account links and refresh | `backend/internal/api/sync`, `backend/internal/simplefin/runner.go` |
| Evidence and reconciliation | `backend/internal/simplefin/evidence.go`, `backend/internal/simplefin/reconcile.go` |
| Settlement policy and examples | `backend/internal/simplefin/settle.go`, `backend/internal/simplefin/profiles.json`, `backend/internal/simplefin/testdata/settle-cases.json` |
