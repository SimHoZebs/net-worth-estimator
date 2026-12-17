# Background Analysis

This guide uses **Analysis** and **Evaluation** as defined in the glossary's
[Evaluation](TERMS.md#e-evaluation) and [Analysis](TERMS.md#f-income-evidence) sections.

## Lifecycle

SimpleFIN saves source transaction facts alongside its ordinary bank writes. It
never calls an analyzer. The independent backend worker checks durable evidence
revisions every 15 seconds, including an immediate pass at startup. Balance-only
updates and identical repeat feeds do not change that revision.

The worker claims one user-scoped run, loads the current evidence into an
in-memory `AnalysisSnapshot`, releases the database transaction, and computes.
It publishes findings in a separate transaction only if the input revision still
matches. Changed inputs supersede the run. Failed analysis does not roll back
sync or remove previous findings. Expired one-minute leases permit recovery after
interruption. Failed runs retry after at least 30 seconds. Computation receives a
20-second context deadline. The in-memory snapshot is not saved as a per-run
database record or exposed as a snapshot by the public API.

`backend/internal/analysis` owns definitions and the worker. Its persistence port
is `store.AnalysisStore`. Each definition registers through the one
`analysis.Definitions()` function and reuses the lifecycle.
The current worker rechecks the changed user's saved evidence. For payment
streams, classification, judgment reuse, and ranking are incremental: only
streams touched by changed bank facts re-derive statistics and judgments, and
findings publish per stream. Stream detection itself is a full pass: grouping
and transfer pairing still run over every transaction on each pass. Unchanged
input revisions skip the user without loading prior findings. It does not
require a broker or external API.

## Persistence and privacy

- `transaction_source_facts` retains the full bank description, optional payee
  and memo, original decimal amount, currency, and source timestamps. Selected
  string metadata fields are allowlisted. Owner label edits do not rewrite it.
- `analysis_inputs` holds a monotonic user-scoped revision. Fact changes,
  deletion, and pending/void lifecycle changes invalidate analysis.
- `analysis_runs` records execution metadata: analysis type, producer version,
  input revision, state, timestamps, lease, and problem. Retain 128 recent runs
  plus runs that findings or feedback still reference. It does not retain the
  input snapshot, so a historical run cannot reconstruct deleted input.
- `analysis_findings` holds one current finding per analysis, transaction, and
  finding kind. Rechecks preserve identity, first detection, dismissal, and user review.
  Unsupported findings become withdrawn. Their original detection provenance
  stays intact. Active findings become stale when relevant evidence changes.
- `analysis_feedback` is an append-only answer history. Each event records its
  verified actor, action, original prediction, detector version, run, input revision,
  and resulting review. Referenced run metadata survives ordinary run pruning.
  Feedback is private evidence for later evaluation, not automatic retraining.
- `analysis_transfer_links` plus `analysis_transfer_link_members` hold one
  user-confirmed opposite-leg pair per two rows: legs store normalized with
  one membership row per leg, so one leg belongs to at most one link.
  Confirming records acceptance for the reviewed finding in the same write;
  unlinking leaves the finding in place for a later decision. Transaction or
  finding deletion cascades the links that name them; a user clear removes
  links with the model rows; model replacement preserves links whose legs
  are bank rows the import contract preserves.

All records belong to the existing verified user scope. Transaction deletion
removes its dependent facts, findings, feedback, and transfer links. A user clear also removes runs while
retaining the monotonic input revision. Model replacement preserves evidence for
bank rows that the import contract preserves. Other users remain untouched.
Private refreshes copy evidence including transfer links. Financial-only sample publication excludes it.
Database backups contain sensitive source descriptions and retained Analysis
findings and feedback. Historical run rows retain revisions and metadata, not
copies of transaction input. SQLite WAL files and backups can retain deleted
data; this feature does not promise secure erasure from those locations.

Evidence capture starts on the next ordinary sync. Known settled transaction
keys can receive metadata without overwriting owner edits. The existing 90-day
fetch window limits historical backfill. Previously discarded source text cannot
be recovered from older display labels alone.

## BNPL detection

BNPL means purchase-linked deferred or installment financing. Provider identity,
financing evidence, and transaction role remain distinct.

- A recognized provider plus an explicit product descriptor produces **Likely
  BNPL**. An explicit source `LOAN_PAYMENTS_BNPL` category can also supply evidence.
- Three or four equal withdrawals approximately two weeks apart from a recognized
  financing provider produce **Possible BNPL**, not a verified plan.
- Generic PayPal and Shop Pay recurrence does not establish financing. Provider
  names alone, immediate-payment descriptors, conflicting identities, pending
  authorizations, and void rows do not produce BNPL flags.
- Refunds remain distinct from repayments. A positive amount alone does not
  establish a refund. Missing flags do not establish the absence of BNPL debt.

The catalog and pattern rules are deterministic local heuristics. Their strengths
are qualitative, not calibrated probabilities. No accuracy guarantee exists.
This detection does not reconstruct plans, allocate bundled repayments, infer
remaining balances, or require equal payments for every BNPL product.

Findings only annotate transactions. They never create schedules, enable
imported transactions, create debt accounts, change account values, or change
projection identities. A future model-editing action requires explicit review
and save.

## Card-kind suggestion

Card-kind is an account-scoped suggestion, not a financial-model mutation. After
a sync changes bank evidence, the worker rechecks and may suggest that an account
should be declared a credit card. The declared kind stays authoritative: nothing
auto-changes it, and an account already declared `credit_card` gets no suggestion.

- Signals are considered in this order: the bridge's own account type hint, a
  known card issuer name, and debt-like balance behavior. The type hint is
  allowlisted source metadata from the bridge account's free-form `type`, never
  a label we infer. Issuer names come from a catalog of normalized merchant keys,
  following the BNPL provider catalog pattern, matched against the bridge account
  name and institution. Debt-like balance behavior is a bank-reported negative
  posted balance paired with a positive available credit figure.
- A name alone never decides. At least one non-name signal, the bridge type hint
  or debt-like balance, is required before a finding is emitted. Both non-name
  signals together make a **strong** suggestion; either one alone is **moderate**.
  An issuer name only adds to the stated basis.
- There is one finding per candidate account. Its evidence carries plain-language
  reasons and the bank transaction IDs behind them, and it carries the linked
  model account ID in `accountId`. It anchors to one of the account's bank
  transactions so it reuses the existing `analysis_findings` row identity.
- The detector reuses the shared lifecycle and tables: sync bumps the evidence
  revision, the worker claims and publishes, and claim, supersede, stale,
  withdraw, dismissal, feedback, and run retention behave like every other
  analysis type. No scheduler, broker, kind mutation endpoint, or new persistence
  is introduced.
- `GET /v1/analysis-findings` exposes the suggestion through `accountId`. Its
  optional `accountIds` filter looks up account-scoped findings without a second
  endpoint. Confirm saves through the existing account kind write in the account
  editor; dismiss goes through the existing finding dismiss and feedback writes.

## Provisioning classification and notices

Provisioning classification is the separate decision made once, at first sync,
when a bridge account has no model account yet. It applies silently: there is
no confirmation step, and the account is created with the inferred kind. The
decision is nevertheless recorded and reviewable.

- `accountkind.InferAccountKindWithSignals` makes the same decision
  `InferAccountKind` always made (bridge type hint, then name and institution
  wording, then brokerage institution, then negative balance at a known card
  issuer; never property; ambiguity stays cash) and also names the signal
  codes that fired under rule version `account-kind-v1`.
- In the same transaction as account creation, provisioning appends one
  `account_classifications` row: bridge and model account ids, decision time,
  actor `system`, rule version, decided kind, signal codes, one grouping key
  per provisioning call, and outcome `active`. The account carries kind
  provenance `system`. Every provisioned kind is logged for data; a re-sync
  of the same bridge account creates no duplicate row.
- Only `credit_card` decisions notify. `GET
  /v1/account-classification-notices` returns the active, non-dismissed
  credit-card classifications grouped by sync batch, newest first, with the
  account's current name and kind and plain-language reasons mapped from the
  signal codes. The **Activity** summary below the Inbox list shows them in
  an **Account notices** section that is absent when empty. Dismiss (`POST
  /v1/account-classification-notices/{id}/dismiss`, or the batch dismiss for
  one sync) only stamps `dismissed_at`; it records no label about the
  decision. The notice shows the account icon and a kind picker instead of
  the reasons or an Undo button: picking another kind writes through the
  ordinary synced-account update, which closes the outcome as `corrected`
  with owner provenance and refuses a leave-a-card switch with live
  allocations, exactly as the editor does.
- Undo (`POST /v1/account-classification-notices/{id}/revert`, no longer
  offered in the Inbox) succeeds only
  while the outcome is still active, the account still sits at the classified
  kind, and provenance is still `system`. It restores the pre-classification
  kind (cash at provisioning), sets provenance `owner`, and closes the outcome
  as `reverted`; retrying an applied revert is idempotent success, and a
  stale undo is refused with 409 and changes nothing. An ordinary editor
  write that changes the kind closes the outcome as `corrected` with owner
  provenance, while a write resubmitting the same kind preserves `system`
  provenance. Superseding a synced account with a manual profile carries the
  manual account's provenance and closes any active outcome as `superseded`.
  Once provenance is `owner`, nothing re-classifies the account automatically.
- The later-evidence suggestion above is unchanged: for an account that
  already exists, strong or moderate card-kind evidence stays a finding the
  owner confirms in the editor. Provisioning classification never runs again
  on an existing account, and there is no later auto-promotion in this
  version.

## Closing-day detection

Closing-day detection infers a card's statement closing day from bank
evidence and fills it when the day is unknown. It is the one Analysis
that may fill a model field, and only an unknown card day the owner never
touched.

- A candidate is a declared credit card, or carries a card-kind non-name
  signal (the bridge card type or debt-like balance), so a result is ready
  before the owner confirms the kind. A cash account without card signals
  gets no finding.
- The detector replays the card's balance at the end of each candidate
  close from the nearest bank balance observation plus posted settled
  facts between, the same forward-or-reverse rule as derived statements.
  Pending and void rows are excluded; a missing or unparseable amount in
  the replayed span leaves that close unknown instead of guessed.
- A card credit (an inflow to the card) that is not a refund or reversal
  matches the cycle whose close is the most recent close of that day
  strictly before the payment's posted date, at most about 35 days back,
  when the owed balance at that close is positive and the payment equals
  it to the cent. Partial and round payments never match. A card debit
  whose description indicates an interest or finance charge posts on the
  closing date and votes its posted day-of-month for that cycle, clamped
  to shorter months the same way closes are.
- The score for a day is the number of distinct cycles explained by
  matches or interest charges. The detector publishes a finding only for
  a single winning day with at least one explained cycle: strong with two
  or more cycles, moderate with one. A tie stays unpublished as ambiguous.
- The finding carries the detected day as structured data plus
  plain-language evidence naming the matched payments or interest charges
  and their transaction IDs. When the stored day is known and differs, the
  evidence says so and the finding stays a finding only.
- Detection fills an unknown day at publish time: for each active strong
  finding whose account is a declared credit card with no day and no
  provenance, the publish transaction sets the day and marks it detected.
  Confirming the card kind fills the same way: an account write that makes
  an account a credit card without setting a day takes the current active,
  non-dismissed, strong finding for that account when its provenance is
  still empty. An explicit day in the same write wins and is owner-set.
  Fills never overwrite a known day, never write moderate results, never
  write when the provenance is owner, and never write from dismissed or
  rejected findings. An owner clear leaves the day empty with owner
  provenance, which blocks later auto-fill.

## Recurring detection

Recurring means repeated payments and deposits with an approximately regular
cadence. Merchant identity, cadence evidence, and forecast schedules remain distinct.

- Weekly, biweekly, monthly, quarterly, and annual patterns are detected from
  settled bank evidence grouped per the [shared stream identity](payment-patterns.md#boundaries),
  with occurrence minimums per the [shared recurrence assessment](payment-patterns.md#boundaries).
- Each occurrence carries its own finding. Its evidence lists every occurrence
  in the pattern plus the estimated cadence and typical source amount, so the
  user can inspect the full basis without trusting a single row.
- Merchant-name variants share one pattern through merchant-key normalization;
  small amount and timing differences stay inside a stated tolerance while a
  far-off gap or outlier amount breaks the pattern. The cadence thresholds and
  tolerances are heuristics with qualitative strength, not calibrated
  probabilities. No accuracy guarantee exists.
- Confirm and reject corrections apply to recurring findings without rewriting
  immutable source facts. Plan duration stays BNPL-specific and never corrects
  a recurrence claim. Editing cadence or amount estimates beyond confirm and
  reject is an open product decision.
- A fortnightly installment series may hold both a Possible BNPL claim and a
  biweekly recurring claim on the same transactions. Withdrawing, confirming,
  or rejecting one producer's claim never disturbs the independent claim.

Like BNPL, recurring findings never create schedules or change the
financial model. Creating a forecast schedule from a confirmed pattern is a
separate explicit action with its own review.

## Income detection

Income means an external inflow that plausibly funds the model. Repetition is
an independent assessment, not a prerequisite for explicit income evidence.
Deposit, cadence, estimate, and provenance stay distinct per `TERMS.md` `F`.
The Go observation extractor is deterministic and owns evidence. A provider-neutral
judgment boundary can refine strength using a model, rules, or an asynchronous
human queue. The feature never selects an algorithm or interprets a probability.

- Inflows are assessed from settled bank evidence grouped per the
  [shared stream identity](payment-patterns.md#boundaries), with repetition
  minimums per the [shared recurrence assessment](payment-patterns.md#boundaries).
  The short merchant label is for display, not the payment-stream identity.
  Payroll descriptors and source income categories separate distinct streams
  before amount filtering, so small payments from an employer cannot suppress
  its payroll. Annualized estimate
  is the median source amount times periods per year (52, 26, 12, 4, 1).
- A payroll descriptor (payroll, salary, paycheck, direct deposit, direct
  deposit abbreviation, ACH credit) supports income even for one observation.
  A source category that maps to `INCOME` is an uncertain candidate, as is
  regular cadence alone. Without repetition, cadence and annual estimate remain
  unestablished rather than extrapolated from one payment.
- Internal transfers confirmed as strong pairs by the transfer detector are
  excluded (the exact opposite-leg rule: same absolute amount, opposite
  direction, different account, within seven days, with no rival on either
  side or picked as a clear winner over its rivals). Both legs of an
  owner-confirmed transfer link are excluded as well, strong or not. A leg
  with only ambiguous rivals stays in its payment stream.
  Refunds, reversals, chargebacks, and returns
  are excluded by marker. Pending, void, zero, invalid, and undated rows
  never form patterns.
- Each occurrence carries its own finding. Its evidence lists every
  occurrence in the pattern plus the estimated cadence and typical source
  amount, so the basis is inspectable from one row.
  Pattern review, including tabs, rows, chips, dialogs, and the answer
  lifecycle, follows [payment-patterns.md](payment-patterns.md).
- The highest candidate with established repetition is marked `income.main-inflow:annualized`
  and described as the main consistent inflow. Other candidates keep
  `income.inflow:annualized`. Ranking is by annualized estimate desc with
  merchant and cadence tie breaks, so the user does not have to state the
  main inflow. Ranking is withheld when candidates have different or missing
  currencies because source amounts cannot be compared without conversion.
  Confirm records only the answer and never creates a schedule; the card's
  forecast actions create or link schedules and record confirmation.
- Cross-claim independence holds: a deposit may carry recurring, income,
  and transfer claims without competing. Withdrawing, confirming, or
  rejecting one kind never disturbs the others.

## Replaceable judgment providers

Income and rent now share the [payment-stream classification pipeline](payment-patterns.md).

`judgment.Provider.Open` owns implementation-specific preparation and returns
a session with an opaque revision and an evaluator. `PaymentPatterns` sees only domain
evidence and `ready`, `pending`, or `unavailable` judgments. Learning is optional:
response-only and human-queue adapters do not implement a training API. Request
shape, batching, judgment schema, revision freshness, and feedback delivery
follow the [provider contract](judgment-providers.md).

- Feature scaling and categorical encoding belong inside a provider, never
  the detector, API, store, or UI.
- A pending judgment publishes deterministic findings with `judgment-pending`.
  Unavailability publishes deterministic findings with `judgment-unavailable`.
  Both follow the [lifecycle retry rule](#lifecycle); neither blocks the worker
  or invents a user's answer.
- Explicit confirm/reject feedback remains an immutable, owner-scoped audit
  event with the original request and run. Providers may consume it or ignore
  it. Hide and restore are never labels. API reviews never wait on a provider.
- User bank evidence and review decisions stay owner-scoped regardless of the
  provider. Provider judgments never mutate the financial model or another
  person's explicit answer.

The default composition uses the neutral HTTP protocol when
`ML_JUDGMENT_URL` is set. With no URL, detection is deterministic. Deploying
a different compatible service at that URL changes no detector, persistence,
or UI code. In-process adapters implement the same Provider port. See
[the provider contract](judgment-providers.md) for replacement and privacy rules.

The supplied implementation is the ML service in `ml`. It alone
owns scaling, probability thresholds, example counts, and one
shared online-learning model per deployment. Those details are absent from the
application contract. See `ml/README.md` for its private storage and
deployment requirements.

## Pattern to new schedule

A repeating or payment pattern becomes planned cash flow through an explicit schedule
action: preview, then create or link. Saving also records acceptance of the
pattern in the same database transaction. No standalone confirmation is required.
Previewing or cancelling never records acceptance. Observed patterns
and forecast definitions stay different resources: findings and feedback
remain the evidence, schedules remain the forecast.

- `GET /v1/analysis-findings/{id}/pattern-to-new-schedule-preview` describes the schedule the
  pattern would create (name, amount, schedule, start) plus the forecast
  movements behind it and the recorded evidence. The plan stays visible
  before acceptance, with creation available directly. Daily, weekly, biweekly,
  monthly, quarterly, and annual patterns are creatable; only unknown cadences
  get a plain-language reason instead.
- `POST /v1/analysis-findings/{id}/pattern-to-new-schedule` creates the approved
  schedule through the ordinary finance row-write contract (validation,
  revision, last-write-wins). It accepts an active, non-dismissed finding and refuses a
  second active schedule for the same pattern with 409.
- One active generated schedule belongs to one confirmed source pattern. The
  record lives in `analysis_promotions` beside the evidence, never inside the
  financial rows. It also stores the normalized merchant key from the finding,
  which bank-sync auto-claim uses to recognize future movements of the pattern.
  Renaming the generated schedule therefore does not break its automatic
  occurrence claims. Disabling or deleting the schedule leaves findings and
  feedback intact; a disabled or deleted schedule frees the pattern for a
  replacement.
- The generated schedule starts on the oldest recorded movement. Creation claims
  each recorded movement onto its occurrence, so approval never duplicates bank
  facts as forecast movements. `Upcoming` lists the six scheduled dates after the
  latest movement. Creation reads evidence only; preview is available in
  read-only mode while approval requires write permission.
- Confirm and reject corrections apply to every independent claim kind.
  Plan duration stays BNPL-specific and never corrects a recurrence claim.

### Bulk schedule creation

The pattern review queue's **Review** tab adds one **Create N schedules** action
for many patterns at once. Every review row whose pattern is creatable — active,
non-dismissed, no active promoted schedule, and `pattern-to-new-schedule-preview`
reporting `creatable` — gets a checkbox, and each row shows the schedule name,
amount, cadence, and account its preview would create. Rows start
unchecked; the user checks each row to create, and nothing is saved
without that explicit review. The action calls the existing
`POST /v1/analysis-findings/{id}/pattern-to-new-schedule` once per selected
finding sequentially, reusing the same request builder and invalidation as the
single-row dialog. Per-row success, failure, and already-scheduled results render
inline; a 409 or failure on one row does not stop the rest. A partially failed
batch can be retried without duplicating schedules because an already-created
schedule is no longer creatable and the server rejects a second active schedule
for the same pattern with 409. The same analysis-findings and workspace queries
are invalidated once at the end of the batch, not per row. The single-row
dialog behavior is unchanged.

Setup installs `analysis_promotions` alongside the other Analysis tables;
runtime rejects an incomplete schema. A
user clear removes pattern-to-new-schedule records with the model rows they name.

## Pattern to existing schedule

A repeating or payment pattern can also claim an existing schedule's occurrences instead
of creating a new schedule. Each recorded movement becomes a manual
`TransactionClaim` against its nearest free scheduled occurrence, so the
projection stops double-counting and the recorded rows stay intact.

- `GET /v1/analysis-findings/{id}/pattern-to-existing-schedule-preview?scheduleId=...`
  maps every occurrence to its nearest unused scheduled date (oldest
  first, skipped months stay skipped) with a plain-language reason when
  the schedule is disabled, routing differs, the schedule is already
  claimed by another source, or no distinct occurrence can match every
  movement. There is no drift tolerance: picking a schedule means the
  pattern IS that schedule. The schedule generates through the latest
  movement plus one recurrence period so a late-drifting last payment
  still has an occurrence. When a recorded movement predates the rule
  start, the schedule start moves back whole recurrence periods
  (preserving the cadence anchor: day-of-month, weekday set, interval)
  until stepping one more period would make the first occurrence farther
  from the earliest movement; a rule end date before the latest movement
  extends whole periods to cover it. Preview exposes the persisted
  `scheduleStartDate` (with `scheduleStartDateMoved`) and, when changed,
  `scheduleEndDate` (with `scheduleEndDateMoved`). Preview is available
  in read-only mode, like new-schedule preview.
- `POST /v1/analysis-findings/{id}/pattern-to-existing-schedule` with `{scheduleId}`
  accepts an active, non-dismissed finding and applies all claims, pattern
  acceptance, and any schedule start/end move through the ordinary finance
  validation boundary in one atomic store write
  (concurrent additions serialize on a process-wide mutex). Already-correct
  claims stay put. Conflict — any enabled transaction NOT in this pattern's
  occurrence IDs already claims this rule — rejects the addition with HTTP
  409 and a plain-language message; preview reports `claimable: false` with
  `conflict: true`; disabled rows claim nothing, so their dates stay free.
  Success returns the claimed rows, finance warnings, and the
  model revision. Retries are idempotent.
- Adding never creates schedules or rewrites amounts or names. It sets
  `claim.scheduleId` plus `claim.occurrenceDate`, exactly as the
  manual occurrence link in TransactionDetail does, but for the whole
  pattern at once, and moves the schedule `startDate` (earlier) and
  `endDate` (later) by whole recurrence periods when required so every
  claim names a real scheduled occurrence; the same write persists the
  adjusted schedule row through the ordinary schedule update. Clearing a
  claim stays a manual single-row edit. This action creates no promotion
  record. The claims it writes still teach auto-claim the pattern
  descriptors, because a schedule without a promotion derives its merchant
  keys from its participating claimed transactions.

## Transfer matching

Transfer means one internal money movement observed as two opposite legs on
different accounts. The detector pairs legs by exact absolute amount, opposite
direction, and transaction dates within 7 days. Every surviving pair scores
deterministically on date proximity, outflow-before-inflow order, amount
rarity, descriptive signals (transfer wording, shared account tails or
reference tokens, card-payoff symmetry), and provider continuity, with a heavy
penalty for refund and reversal markers. A greedy pass claims the
highest-scoring pairs first so one leg never matches twice. A matched pair
with no rival at all, or a clear scoring winner at or above threshold, produces
a **strong** match; every other leg with candidates produces a **moderate**
match that lists all candidates ranked best-first for review.

- The 7-day window is decided: both sides of a transfer between owned
  accounts are logged as one movement, but the two records do not arrive in
  sync, so legs can be days apart.
- Amounts match exact to the cent by decision. Near-matches from fees or
  currency conversion stay unmatched; they are never surfaced as candidates.
- An unmatched leg emits no finding. Missing legs are never fabricated.
- Same-account opposite legs are corrections or refunds, not transfers.
- Pending, void, non-USD, zero, invalid, and undated rows never match.
- Each leg carries its own finding, so transfer evidence coexists with BNPL
  and other independent claims on one transaction. Dismissal survives
  detector reruns; repeated imports refresh the same findings.
- A ranked candidate becomes one movement through explicit review:
  `POST /v1/analysis-findings/{id}/transfer-pair` with `{peerTransactionId}`
  wires the finding's leg to a detector-ranked peer from its
  `Evidence[0].TransactionIDs`. The pair must be opposite settled legs on
  different accounts: exact absolute cents, USD, timestamps within 7 days,
  and single-sided bank routes. Same-sign pairs are out of scope and rejected
  with a reason naming that limitation. Confirming records acceptance for
  the finding in the same database write; confirming the same pair again
  returns the same link. A second link touching either leg replaces the
  first, and `DELETE /v1/transfer-links/by-leg/{transactionId}` unlinks.
  `GET /v1/transfer-links` lists the private confirmed pairs. Writes need
  permission and a writable server; cross-user IDs return 404.
- Confirmed pairs render count-once in flows: an in-window external outflow
  plus an external inflow with equal absolute realized amounts collapses
  into one transfer edge from the outflow account to the inflow account,
  carrying both dated source records, and the class totals move with it
  (transfer up, inflow and outflow down) so reconciliation still agrees.
  Pairs that do not classify as external and opposite stay on their own
  edges; unlinking restores the two legs. The projection timeline applies
  the same netting to same-date linked actuals so its transfer, inflow, and
  outflow totals agree with flows. The flow graph nets over its whole
  window, so a cross-day pair still collapses there; the timeline classifies
  each date separately, so cross-day legs keep their own date rows and only
  same-date legs net — the window sums still agree.
- Open: whether review stays a ranked candidate list in the findings or
  becomes a dedicated pair-picker.

## API and interface

- `GET /v1/analyses` reads execution status without starting work. Each
  non-idle type also carries `changes`: the bank facts it reads anew. The
  window starts after the type's latest succeeded run and runs through the
  revision a running run reads, the current revision a queued type reads
  next, or the revision a finished run read. It lists at most the newest 100
  transaction IDs with each change kind and the full `total`. The dirty set
  keeps only each fact's latest change, so a fact changed again moves to the
  next window. Payments recomputes per stream from each stream's consumed
  revision, so its window lists what changed since its last succeeded run
  rather than exactly the streams it recomputes. The Activity summary below
  the Inbox list shows these changes with the matching active findings as
  each type's conclusion,
  and reports a conclusion as unavailable when the findings read cannot cover
  every listed transaction.
- The runner logs `analysis run started` with the change window and up to 20
  changed transaction IDs. After completion it reads the saved run and logs
  `analysis run finished` with duration, state, problem, finding count, and up
  to 20 flagged transaction IDs when the run published, or `analysis run not
  published` when the store superseded, failed, or removed it. Log lines carry
  IDs only, never descriptions or amounts.
- `GET /v1/analysis-findings` reads paginated findings. `transactionIds` accepts up to
  200 comma-separated IDs for batch lookup. `limit` is at most 100. `cursor`
  selects the next page. Responses remain private and uncached.
- `PATCH /v1/analysis-findings/{id}` saves `{dismissed: boolean}`. It requires
  write permission and a writable server. Cross-user IDs return 404. Dismissal
  changes evidence presentation only, not the financial-model revision. Its
  `hide`/`restore` events remain separate from explicit positive/negative labels.
- `POST /v1/analysis-findings/{id}/feedback` accepts `requestId`, `runId`,
  `revision`, and `action`. `confirm` records Yes. `reject` records No and
  dismisses the flag. Confirm and reject apply to every independent claim
  kind; `set-duration` requires a confirmed BNPL answer and a
  `duration` of `{count, unit}` with an integer count of 1–5200 and weeks or months.
  Duration means the total plan term, not remaining payments or a repayment schedule.
  Writes require permission and a writable server. An exact request-ID retry
  returns the original event. Reuse with different data, or a changed run/review,
  returns 409. Yes/No also reject changed source inputs. Invalid answers return 422.
  Request IDs use canonical lowercase UUID spelling. Feedback events stay in
  the append-only store as private evidence; there is no read endpoint. No raw
  bank snapshots or feedback leave the application for external training.

Configuration's **Analysis** tab lists findings with reasons and uncertainty. Transaction
lists batch-load flags. Transaction details ask only whether the payment is BNPL
from the provider, with Yes/No buttons. Yes asks “How long is the plan?” and saves
weeks or months. Saved answers show a compact provider/duration summary with a
Change action. No removes the prompt. Configuration can restore a rejected finding
for another answer. Restore clears a rejection, but preserves positive confirmation.
Unreviewed stale, dismissed, and withdrawn findings do not flag rows. Confirmed
findings show **BNPL** and survive stale/withdrawn inference. Rejected findings stay
suppressed across detector reruns. Pending, void, and recurring rows keep their
existing exclusions. Browser refreshes read results only; they never run analysis.

## Deployment and verification

Back up the application database. Stop the API. Run the existing explicit
`setupdb` command before starting the new server. Setup installs
`transaction-analysis-v1`, `analysis-feedback-v1`, and
`analysis-transfer-links-v1`; runtime rejects an incomplete schema. Restore a
compatible backup for schema rollback.

Container releases run that setup through `api-boot.sh` before the server
starts. A pending schema upgrade would run through the shared
`deploy/migrate.sh` frame on a verified candidate copy before API startup. See
[the migration contract](../deploy/MIGRATIONS.md). The backend's HTTP Analysis
routes live in `backend/internal/api/analyses`, under the shared Huma write policy.

Tests cover source retention, known-key backfill, independent execution,
restart recovery, leases, stale publication, withdrawal, dismissal, isolation,
import/clear behavior, explicit setup, passive reads, and unchanged deterministic
and seeded stochastic runs. Feedback tests cover immutable history, retries,
revision conflicts, user isolation, schema upgrades, restart, and retained evidence.
Browser tests cover Yes/No, duration edits, lost-response retries, read-only access,
keyboard focus, and accessibility. They use synthetic bank records
through the production mapper, persistence, worker, API, and generated client.
Run the completion gates in `TESTING.md`.
