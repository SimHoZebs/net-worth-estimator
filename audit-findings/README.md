# Audit findings

Finding IDs are stable and are never reused. This index includes the current decision backlog and records retained from the latest audit.

## Status legend

- `needs-review` — proposed and awaiting a decision.
- `accepted` — approved but not yet applied.
- `rejected` — the user chose to keep the current behavior.
- `deferred` — the decision or work was postponed.
- `implemented` — the change landed and its verification is recorded.
- `superseded` — a newer finding replaced this record.

## Current finding index

| ID | Title | Scope | Status |
| --- | --- | --- | --- |
| [082](082-projection-engine-version.md) | Remove the single-value projection engine version check | backend-domain | superseded |
| [137](137-account-detail-data-relay.md) | Move account detail data fetching into the detail view | frontend-state | implemented |
| [138](138-overlay-actions-row-resolution.md) | Split overlay navigation actions from saved-row resolution | frontend-state | implemented |
| [139](139-evidence-dialog-data-relay.md) | Let evidence targets own their saved-data queries | frontend-state | implemented |
| [140](140-amount-builder-draft-contract.md) | Give AmountBuilder one controlled draft contract | ui-ux | implemented |
| [141](141-amount-builder-data-ownership.md) | Move AmountBuilder workspace queries into AmountBuilder | frontend-state | implemented |
| [142](142-transaction-detail-duplicate-data.md) | Remove TransactionDetail's duplicate transaction fallback | contracts-types | implemented |
| [143](143-account-editor-detail-state.md) | Replace mirrored account-editor state callbacks with one detail-state contract | ui-ux | implemented |
| [144](144-pinned-evaluations-loading-gate.md) | Remove PinnedEvaluations' redundant saved-row loading gate | frontend-state | implemented |
| [145](145-shared-feed-members-relay.md) | Let SharedFeed read its own group members | frontend-state | implemented |
| [146](146-account-statements-wrapper.md) | Fold AccountStatements into CardStatementsList | frontend-state | implemented |
| [147](147-purchase-planner-loading-contract.md) | Make PurchasePlanner loading a discriminated state | contracts-types | implemented |
| [148](148-transaction-item-row-contract.md) | Make TransactionItemRow's mode explicit and group divider props | contracts-types | implemented |
| [149](149-receipt-extraction-status.md) | Replace ReceiptExtractionAction's status booleans with one status | contracts-types | implemented |
| [150](150-receipt-image-mutation-state.md) | Replace ReceiptImageActions' mutation booleans with one mutation state | contracts-types | implemented |
| [151](151-purchase-row-reorder-contract.md) | Group PurchaseRow's reorder controls into one optional contract | contracts-types | implemented |
| [152](152-transaction-category-duplicate-fields.md) | Derive TransactionCategory's category and source from the canonical row | contracts-types | implemented |
| [153](153-receipt-panel-duplicate-id.md) | Remove ReceiptPanel's duplicate transactionId | contracts-types | implemented |
| [154](154-schedule-history-derived-subset.md) | Derive ScheduleHistory's transaction subset inside the component | ui-ux | implemented |
| [155](155-failure-evidence-duplicate-failure.md) | Remove FailureEvidence's duplicate failure prop | contracts-types | superseded |
| [156](156-financial-independence-duplicate-analysis.md) | Derive FinancialIndependenceModal's analysis from its evaluation item | contracts-types | implemented |
| [157](157-flow-sankey-input-contract.md) | Pass FlowSankey its SankeyFlowInput directly | contracts-types | implemented |
| [158](158-flow-date-filter-contract.md) | Keep flow date-window state in one controlled contract | ui-ux | implemented |
| [159](159-workspace-sidebar-pending-prop.md) | Remove WorkspaceSidebar's forwarded pending prop | frontend-state | implemented |
| [160](160-net-worth-summary-checkpoints.md) | Move NetWorthSummary's checkpoint query into NetWorthSummary | frontend-state | implemented |
| [161](161-transaction-row-transfer-state.md) | Group TransactionRow's transfer display state | ui-ux | implemented |
| [162](162-filter-select-label-contract.md) | Replace FilterSelect's parallel label props with options | contracts-types | implemented |
| [163](163-table-pagination-item-noun.md) | Remove TablePagination's unused itemNoun prop | ui-ux | implemented |
| [164](164-purchase-timing-wrapper.md) | Remove PurchaseTiming's one-field wrapper | contracts-types | implemented |
| [165](165-projection-start-wrapper.md) | Use today's date directly for projection starts | frontend-state | implemented |
| [166](166-unused-json-storage-wrapper.md) | Remove the unused JSON storage wrapper | frontend-state | implemented |
| [167](167-unused-reduced-motion-hook.md) | Remove the unused reduced-motion hook | frontend-state | implemented |
| [168](168-unused-balance-check-day.md) | Remove the unused balance-check day helper | frontend-domain | implemented |
| [169](169-schedule-recurrence-wrapper.md) | Use the shared schedule recurrence wording directly | frontend-domain | implemented |
| [170](170-dev-argument-parser-wrappers.md) | Use one argument parser for dev commands | deploy-build-test | implemented |
| [171](171-dev-slot-double-validation.md) | Validate the dev slot once before refresh | deploy-build-test | implemented |
| [172](172-evaluation-path-wrappers.md) | Remove obsolete evaluation path wrappers | backend-domain | implemented |
| [173](173-shared-owner-resource-conversion.md) | Share the owner resource conversion | contracts-types | implemented |
| [174](174-statement-payment-status-wrapper.md) | Use named totals directly for statement payment status | contracts-types | implemented |
| [175](175-unused-account-icon-fallback.md) | Remove the unused account icon fallback component | ui-ux | implemented |
| [176](176-unused-account-editor-meta.md) | Remove the unused account metadata helper | frontend-state | implemented |
| [177](177-unused-single-account-sharing-wrapper.md) | Remove the unused single-account sharing wrapper | backend-api-persist | implemented |
| [178](178-balance-check-import-key.md) | Reuse the balance-check key in model imports | backend-api-persist | implemented |
| [179](179-unused-simplefin-posted-day.md) | Remove the unused SimpleFIN date helper | backend-api-persist | implemented |
| [180](180-finding-status-wording-wrappers.md) | Use shared analysis finding labels directly | frontend-domain | implemented |
| [181](181-safe-spending-amount-wrapper.md) | Format Safe Spending rule amounts directly | ui-ux | implemented |

## Verification of findings 137-164

Implemented in `42fec382`. Findings 140 and 141 were re-verified after the canonical amount-recipe catalog workstream. On `refactor/minimal-architecture`, the frontend typecheck passed (28 and 835 files, no errors), 26 affected frontend test files passed (134 tests), and the AmountBuilder, AddScheduleDialog, and AmountCatalog tests passed (3 files, 23 tests). Finding 155 remains superseded by 139.

## Verification of findings 165-181

Implemented in `86a40a68`. Before rebasing, 202 focused frontend tests, 40 dev tests, the targeted Go checks, and the [end-to-end workflow](https://github.com/SimHoZebs/net-worth-estimator/actions/runs/46183869104) passed. After rebasing, 59 Safe Spending tests, the frontend typecheck, and [hosted Tests](https://github.com/SimHoZebs/net-worth-estimator/actions/runs/46184516856) passed.

## Retired aliases

| Use in findings | Source names grouped under it |
| --- | --- |
| Balance check | Checkpoint, bank observation |
| Range | Stochastic bands, Monte Carlo statistics |
| Recorded history | Actual-only history |
| Transfer information | Transfer peer, transfer-link membership |
| Confirmation dialog | Alert dialog |
| Identity service | Better Auth image, auth image |
| Scenario count | Trial count, run count |
| Saved range | Durable stochastic cache, canonical stochastic artifacts |
| Schedule recurrence | Legacy schedule frequency |
| Numeric amount | Amount literal, decimal expression |
| Data relay | Parent fetch-and-forward, prop drilling, duplicate query observer |
| Draft state | Form state, amount-builder fields, mirrored editor state |
| Status flags | Parallel booleans, sentinel loading values, implicit modes |
| Derived prop | Duplicate source field, copied nested value, one-field wrapper |
| Callback bundle | Repeated action callbacks, value/onChange pairs |
| Pass-through wrapper | Forwarding function, one-line alias |

## Audit history

- Pass-through wrapper audit — 2026-11-28 at `42fec382`.
- Prop API audit — 2026-11-28 at `e0139cdb`.
- Optimization audit — 2026-11-27 at `db35e305`.
- Optimization audit — 2026-11-21 at `7ac73105`.
- Pattern detection audit — 2026-11-18.
- shadcn Base UI migration audits — 2026-11-14.

Implemented and rejected records from these audits are pruned; superseded decisions remain in the index.
