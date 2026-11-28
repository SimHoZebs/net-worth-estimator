# Integration edge-case gates

Companion to [the release gates](release-gates.md). That document owns the
ship/no-ship checklist; this one owns the hostile half of the integration
tier: the fixture packs, the edge-case suite, and the dataset × identity
matrix runner. Nothing here replaces the unit gates, focused browser regressions, or
the manual tier below.

## Tiers

- Unit: no servers, no daemon, no credentials. Go tests that stay below a
  real boundary, vitest, config contract tests. Entry point:
  `scripts/test --unit`.
- Integration: real collaborators across at least one real boundary — real
  SQLite, the real production routers, the real backend over real HTTP.
  Entry points: `scripts/test --integration` (browser suite),
  `backend/scripts/verify.sh` (backend suites, including the edge-case
  suite), and `scripts/test --matrix` (the dataset × identity matrix).
- End-to-end: the disposable automated gate with a real provider, real
  images, and a real browser over disposable state (entry point
  `scripts/test --e2e`; see [the e2e gate](e2e-gate.md)). The edge-case
  suite stays one tier below it on purpose: no provider round trip, so it
  runs in seconds without Docker or credentials. Whatever the e2e gate
  cannot cover stays manual: physical passkeys and phone recovery (the
  [manual checklist](authentication.md#manual-physical-device-and-recovery-checklist)),
  live external delivery, and any production mutation.

## Fixture packs

Versioned synthetic datasets under `backend/testdata/integration/v1`, one
concern per file. Synthetic by construction: no production rows, no real
credentials, no real counterparties. A pack is an ordered sequence of seeds:
a model seed, an optional safe-spending settings seed, and optional
harness-specific seeds for sync state and bank
feeds. The loader applies the model and settings
seeds and exposes the rest by kind. Every pack documents its concern and what
breaks if mishandled; the loader refuses packs whose version envelope is not
v2, so a format change mints a new version alongside — loaders never migrate
old packs in place.

| Pack | Concern | Breaks if mishandled |
| ---- | ------- | -------------------- |
| penny-zero | Sub-cent and zero amounts; a 1-cent total across three | Remainders dropped or rounded away move money; zero rows treated as missing hide rows and break totals |
| currencies | JPY (0-decimal), KWD/BHD (3-decimal), USD/EUR (2-decimal), sub-cent dust | 100x yen over-allocation, fils rounded away, inexact per-currency remainders |
| duplicates | Identical merchant names and amounts across days | Name-plus-amount dedupe collapses distinct days, corrupting balances |
| lifecycle | Pending, voided, and settled bank rows via the real sync apply path | Void rows resurrected into balances/feeds; pending shared as settled; deleted rows reappearing on re-sync |
| timezones | UTC midnight ± seconds, month/year edges, leap day | Off-by-one day grouping pushes rows into the wrong interval, filter, or period |
| unicode | Multi-byte, emoji, combining marks, right-to-left names | Mid-rune truncation, normalization drift, broken feed/total encoding |
| overlong | 280+ rune names, emoji-heavy names | Silent truncation, column errors, broken review/search |
| recurring | Monthly template with skipped month, amount drift, early actual | Phantom or missing occurrences corrupt forecasts; drift snapped back to template |
| transfers | Legs days apart plus round-amount decoys | Wrong legs paired by amount; mismatched legs inflate inflow and outflow |
| backdated | Transaction times months before posted times | Reordered history shifts balances, checkpoints, and intervals |
| cursors | Stale sync and mail-scan cursors with newer rows present | Reprocesses duplicate rows or resurrect dead ones |
| missing-data | Outflow-only model, debt account with no terms | Missing income read as zero; unknown liabilities dropped from totals |
| ledger | Fixed household ledger with hand-computed sums for completeness journeys: every surface must show the seed's known rows | Dropped, duplicated, or miscounted seed rows; merged lookalikes; resurrected phantoms |
| negative-net-worth | Sustained negative net worth with volatile debt-driven swings below zero | Charts or domains assuming a $0 floor; backwards compact signs; dropped negative layers or unformattable sub-zero tooltips |
| safe-spending | Card spending thresholds, pace projection, and a savings-goal crossing | Missing income selection, card charges, or savings goal hides the dividers and pace |
| safe-spending-shortfall | A recurring bill the cash balance cannot fulfill | Missing raised savings goal or income selection hides the unfulfilled row |

### Seed coverage for new features

Every feature lands with fixture-seed coverage for its data shape. When no existing pack or seed kind can express what the feature needs (new account topology, new bank-feed shape, new row-to-row link, etc.), the same branch adds the missing pack or seed kind plus the harness support to load it. A feature that cannot be seeded cannot be demonstrated in demo, browser specs, or captures; extend the seeds, never land around them. Bank-feed seeding is not limited to one bridge account: the fixture reset accepts `bankAccountTransactions`, a per-bridge list of `{bridgeAccountId, bridgeName?, modelAccountId, transactions}` alongside the legacy `bankTransactions`. Each entry becomes one bridge account on the shared fixture connection mapped to its model account; unknown model accounts and duplicate bridges answer 400, entries with no transactions are skipped, and reset saves one account link per entry (the single `syncLink` still applies on its own, with entries winning a shared bridge). This closed the earlier transfer-pair gap, when the harness mapped all bank rows to one checking account: seeding a checking outflow leg plus a loan inflow leg, the shape cross-account transfer-pair linking needs, now works from the same reset call.

Loading per harness:

- Store and API tests: `integrationfixtures.SeedUser` (throwaway database,
  applies the model and settings seeds like the browser reseed) or
  `integrationfixtures.Model` plus the harness's own setup. The edge-case
  suite seeds `INTEGRATION_PACK` automatically when set. Harness-specific
  seeds are read through the pack accessors (`BankFeeds`, `LedgerExpected`,
  `SyncState`).
- Browser harness (observed regression specs only):
  `INTEGRATION_PACK=<pack>` in the environment. The
  fixtureapi harness applies the pack's model and settings seeds on its own isolated ports and throwaway database; the
  Playwright config forwards the variable explicitly. Empty keeps the default
  fixture. A re-added regression spec would run against this harness.
- Manual demo: `scripts/dev demo --pack safe-spending` starts the same
  fixture API and Vite on isolated ports, sets the browser clock to the pack's
  anchor date, and opens a headed browser. `safe-spending-shortfall` shows the
  unfulfilled recurring bill. It never touches the dev stack or owner data.
- Bulk rows: `INTEGRATION_BULK=<NxM[:seed]>` in the environment, or `bulk`
  on one reset call. The harness injects tagged synthetic accounts beside
  the pack baseline through the same additive builder the Go leg
  uses (`InjectBulk`); reset clears them with the baseline. Per-call
  overrides beat the environment; empty disables bulk.

## Matrix runner

`scripts/test --matrix` extends the existing entry point (no new top-level
command): one suite run per dataset-pack × identity-set combination.

```bash
scripts/test --matrix
scripts/test --matrix --packs=base,unicode,timezones --identities=full,duo --repeat=3
scripts/test --matrix --packs=all --identities=full
scripts/test --matrix --packs=unicode --browser
scripts/test --matrix --packs=unicode --bulk=20x200:7
```

Defaults: packs `base,unicode` (base is the suite default seed),
identities `full,duo,solo`, repeat 1, no bulk. Identity sets: solo (owner only),
duo (owner plus second user), full (owner, second user, provisioned guest,
removed ex-member). All identities are synthetic per-run subjects on
throwaway databases, never reused across runs.

Isolation: the Go leg uses throwaway SQLite files and httptest HTTP only —
no servers, no fixed ports, no canonical stack, no tailnet or issuer
changes. The `--browser` leg runs observed regression specs per pack (or
reports an empty baseline if none exist). Use `--specs=` to select a spec;
duo/full journeys run in the Go suite.

## Uncovered by automation (never faked green)

The shared gaps have one owner in
[Uncovered by automation (never faked green)](release-gates.md#4-uncovered-by-automation-never-faked-green).
This tier adds no separate device or passkey item. Its tier-specific notes are
that the automation seam stays at the sync-apply and fetch boundaries, with the
lifecycle pack covering everything downstream, and that the local stand-in
covers OCR while the real upload, storage, review, and link paths around it are
exercised.
