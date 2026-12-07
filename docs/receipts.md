# Receipts

Alex can attach a store receipt to a saved $24.50 expense and check what the charge covered. The attachment belongs to that transaction. Reviewing receipt details records better evidence about the purchase without changing the expense's amount or the plan.

## Attach a receipt to a transaction

Alex opens the saved expense and uploads an image or takes a photo. A saved expense can have several receipts. A pending authorization, a charge that did not post, or a generated schedule occurrence cannot receive an attachment.

Alex can enter details manually, save an unfinished draft, or confirm the reviewed values. If an extraction source is configured, it can suggest details for review. The mock source only recognizes its test image. An unavailable extraction still leaves the image attached and lets Alex enter details. Replacing the image clears the review for the old image; editing the expense can make the earlier review stale. Deleting the expense removes its attached receipts.

## Review discoveries from Gmail

Alex can connect Gmail with read-only access and scan for purchase and refund receipts. The scanner looks for evidence such as a receipt subject and an amount. A shipment notice without an amount is distinct from a receipt. It saves extracted evidence such as merchant, date, currency, amount and order reference, without saving message bodies. It remembers which messages it has seen so the next scan can continue without duplicating them.

If the amount is missing or the extraction is uncertain, the discovery appears for review in Sources. Alex can confirm or correct the extracted values; the original extraction stays separate. A Gmail discovery does not automatically match or attach itself to a financial transaction. The [browser extension](../extension/README.md) captures products Alex may buy and saves them as planned purchases. It does not import receipt evidence.

![A photo can be attached to a saved expense. Gmail scanning creates a separate discovery for review in Sources.](diagrams/receipts.svg)

## Verification

The receipt suites live under `backend/internal/receipts`, `backend/internal/gmail`, and `backend/internal/api/integration`. For Nginx upload coverage, run `NGINX_TEST_IMAGE=net-worth-frontend:main node --test scripts/nginx-receipts.test.mjs` against an existing local Nginx-based image. See [Testing](../TESTING.md) for the standard gates.

| Behavior | Code |
| --- | --- |
| Image attachment and review | `backend/internal/receipts`, `backend/internal/api/receipts` |
| Email discovery and correction | `backend/internal/gmail`, `backend/internal/api/gmail` |
