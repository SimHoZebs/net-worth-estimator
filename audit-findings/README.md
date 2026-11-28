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
| [137](137-account-detail-data-relay.md) | Move account detail data fetching into the detail view | frontend-state | needs-review |
| [138](138-overlay-actions-row-resolution.md) | Split overlay navigation actions from saved-row resolution | frontend-state | needs-review |
| [139](139-evidence-dialog-data-relay.md) | Let evidence targets own their saved-data queries | frontend-state | needs-review |
| [140](140-amount-builder-draft-contract.md) | Give AmountBuilder one controlled draft contract | ui-ux | needs-review |
| [141](141-amount-builder-data-ownership.md) | Move AmountBuilder workspace queries into AmountBuilder | frontend-state | needs-review |
| [142](142-transaction-detail-duplicate-data.md) | Remove TransactionDetail's duplicate transaction fallback | contracts-types | needs-review |
| [143](143-account-editor-detail-state.md) | Replace mirrored account-editor state callbacks with one detail-state contract | ui-ux | needs-review |
| [144](144-pinned-evaluations-loading-gate.md) | Remove PinnedEvaluations' redundant saved-row loading gate | frontend-state | needs-review |
| [145](145-shared-feed-members-relay.md) | Let SharedFeed read its own group members | frontend-state | needs-review |
| [146](146-account-statements-wrapper.md) | Fold AccountStatements into CardStatementsList | frontend-state | needs-review |
| [147](147-purchase-planner-loading-contract.md) | Make PurchasePlanner loading a discriminated state | contracts-types | needs-review |
| [148](148-transaction-item-row-contract.md) | Make TransactionItemRow's mode explicit and group divider props | contracts-types | needs-review |
| [149](149-receipt-extraction-status.md) | Replace ReceiptExtractionAction's status booleans with one status | contracts-types | needs-review |
| [150](150-receipt-image-mutation-state.md) | Replace ReceiptImageActions' mutation booleans with one mutation state | contracts-types | needs-review |
| [151](151-purchase-row-reorder-contract.md) | Group PurchaseRow's reorder controls into one optional contract | contracts-types | needs-review |
| [152](152-transaction-category-duplicate-fields.md) | Derive TransactionCategory's category and source from the canonical row | contracts-types | needs-review |
| [153](153-receipt-panel-duplicate-id.md) | Remove ReceiptPanel's duplicate transactionId | contracts-types | needs-review |
| [154](154-schedule-history-derived-subset.md) | Derive ScheduleHistory's transaction subset inside the component | ui-ux | needs-review |
| [155](155-failure-evidence-duplicate-failure.md) | Remove FailureEvidence's duplicate failure prop | contracts-types | superseded |
| [156](156-financial-independence-duplicate-analysis.md) | Derive FinancialIndependenceModal's analysis from its evaluation item | contracts-types | needs-review |
| [157](157-flow-sankey-input-contract.md) | Pass FlowSankey its SankeyFlowInput directly | contracts-types | needs-review |
| [158](158-flow-date-filter-contract.md) | Keep flow date-window state in one controlled contract | ui-ux | needs-review |
| [159](159-workspace-sidebar-pending-prop.md) | Remove WorkspaceSidebar's forwarded pending prop | frontend-state | needs-review |
| [160](160-net-worth-summary-checkpoints.md) | Move NetWorthSummary's checkpoint query into NetWorthSummary | frontend-state | needs-review |
| [161](161-transaction-row-transfer-state.md) | Group TransactionRow's transfer display state | ui-ux | needs-review |
| [162](162-filter-select-label-contract.md) | Replace FilterSelect's parallel label props with options | contracts-types | needs-review |
| [163](163-table-pagination-item-noun.md) | Remove TablePagination's unused itemNoun prop | ui-ux | needs-review |
| [164](164-purchase-timing-wrapper.md) | Remove PurchaseTiming's one-field wrapper | contracts-types | needs-review |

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

## Audit history

- Prop API audit — 2026-11-28 at `e0139cdb`.
- Optimization audit — 2026-11-27 at `db35e305`.
- Optimization audit — 2026-11-21 at `7ac73105`.
- Pattern detection audit — 2026-11-18.
- shadcn Base UI migration audits — 2026-11-14.

Implemented and rejected records from these audits are pruned; superseded decisions remain in the index.
