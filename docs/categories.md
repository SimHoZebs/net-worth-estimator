# Transaction Categories

A transaction holds one user-facing category. This is separate from Evidence
Analysis claims: a transaction may be BNPL, recurring, and a transfer at the same
time, but it has at most one category assignment.

## Keys and labels

Category keys are permanent identifiers. Stored assignments, the feedback
journal, the API contract, and the learner (request kinds
`category:<KEY>`) all hold the key, never the display name. Labels live only
in the frontend label map, so renaming what a category is called changes one
label and needs no data conversion, contract change, or retraining. Never
rename a key to match new wording, even when the key and the label drift
apart.

Changing what a category means does need training work, whatever its key:
merging categories maps old labels forward, and splitting one needs new
labels for the affected rows before the learner can tell the parts apart.

## Supported set

The server owns a fixed set of Plaid personal finance primary categories. The
keys live in `backend/internal/types/category.go`; there is no category
taxonomy table.

The 16 Plaid primary keys are **groups**. A broad group such as
`FOOD_AND_DRINK` is not a category: groups are display sections and the
learner's internal hierarchy, in this display and tie-break order:

- `INCOME`, `TRANSFER_IN`, `TRANSFER_OUT`, `LOAN_PAYMENTS`, `BANK_FEES`,
  `ENTERTAINMENT`, `FOOD_AND_DRINK`, `GENERAL_MERCHANDISE`,
  `HOME_IMPROVEMENT`, `MEDICAL`, `PERSONAL_CARE`, `GENERAL_SERVICES`,
  `GOVERNMENT_AND_NON_PROFIT`, `TRANSPORTATION`, `TRAVEL`,
  `RENT_AND_UTILITIES`

**Assignable keys** are the specific leaves prefixed by their group, plus the
four leafless groups `INCOME`, `LOAN_PAYMENTS`, `HOME_IMPROVEMENT`, and
`TRAVEL` (39 keys in total). User and bank assignments must hold an assignable
key, and so must a receipt item's category, which may also be empty for no
category. The leaves are:

- `FOOD_AND_DRINK`: `GROCERIES`, `DINING_OUT`, `COFFEE`, `DELIVERY`
- `TRANSPORTATION`: `PUBLIC_TRANSIT`, `GAS`, `PARKING_AND_TOLLS`,
  `TAXIS_AND_RIDE_SHARES`, `BIKES_AND_SCOOTERS`, `CAR_UPKEEP`
- `RENT_AND_UTILITIES`: `HOUSING_BILLS`, `PHONE`
- `GENERAL_MERCHANDISE`: `CLOTHING_AND_ACCESSORIES`, `ELECTRONICS`, `GIFTS`,
  `GENERAL_SHOPPING`
- `GENERAL_SERVICES`: `INSURANCE`, `SOFTWARE_AND_SUBSCRIPTIONS`, `PETS`,
  `OTHER_SERVICES`
- `ENTERTAINMENT`: `STREAMING`, `MOVIES_AND_EVENTS`, `GAMES_AND_HOBBIES`
- `MEDICAL`: `PHARMACY`, `CARE`
- `PERSONAL_CARE`: `GYMS_AND_FITNESS`, `HAIR_AND_BEAUTY`
- `BANK_FEES`: `INTEREST_CHARGED`, `CHARGES` (outflow only; interest inflows
  are never fees)
- `GOVERNMENT_AND_NON_PROFIT`: `TAXES_AND_GOVERNMENT_FEES`, `DONATIONS`
- `TRANSFER_OUT`: `ACCOUNT_TRANSFER`, `PAYMENTS_TO_PEOPLE`
- `TRANSFER_IN`: `ACCOUNT_TRANSFER`, `FROM_PEOPLE`

An inferred assignment may additionally hold the key of a group that has
leaves as a provisional hint when the learner knows the group but no leaf
applies. Such a hint is never a final category. The leafless groups
(`INCOME`, `LOAN_PAYMENTS`, `HOME_IMPROVEMENT`, `TRAVEL`) are assignable, so
an inferred value holding one of them is a final category, not a hint. The categorize request enum is exactly the
assignable set (39 keys); reads use all keys (16 groups plus 35 leaves, 51
in total): transaction rows and the categorize response expose the full
key set, so a group value there is an inferred hint. `BANK_FEES` and
`BANK_FEES_*` are money-out only on every path (see Precedence). Mixed
merchants resolve to their predominant use, not the group:
Costco and QFC are `FOOD_AND_DRINK_GROCERIES`, Amazon, Target, and Walmart
are `GENERAL_MERCHANDISE_GENERAL_SHOPPING`, and Walgreens and CVS are
`MEDICAL_PHARMACY`.

Bank detail is preserved in `transaction_source_facts` when the provider sends
it as a string of at most 500 characters. Object-valued or oversized `extra`
values are dropped. Only the mapped primary key is stored and returned.

## Precedence

1. A user assignment always wins. It must hold an assignable key.
2. A supported bank value replaces an inferred value. A bank value resolves
   only to assignable keys.
3. An inferred value fills only when no assignment exists. It may hold a
   leaf, an assignable leafless group, or a group hint.
4. Otherwise the transaction stays uncategorized.

`BANK_FEES` and `BANK_FEES_*` are money-out only, enforced by one shared
direction check (`CategoryDirectionAllowed`, direction from
`source_account_id`): a user assignment on an inflow is rejected and the
categorize API answers 422; a bank hint naming a fee key on an inflow is
unsupported, clears any previous bank assignment, and falls through to the
classifier without failing the sync; the classifier batch rejects a fee
assignment on an inflow; and the learner never judges `BANK_FEES` for an
inflow because its question is outflow-only.

Clearing a user assignment restores the last supported bank value. Without a
supported bank value, the assignment is removed and the classifier may run
again.

## Storage

`transaction_categories` is a sidecar table keyed by user and transaction. It stores
`category`, `source` (`bank`, `inferred`, or `user`), `producer`, and
`updated_at`. Transaction deletion cascades. Category writes never change the
financial model, the model revision, or a projection.

`category_evaluations` stores one explicit outcome per examined transaction:
`assigned`, `evaluated`, or `deferred`. It records the evidence fingerprint,
classifier version, attempt count, retry time, sanitized problem code, and
evaluation time. It stores no descriptors, facts, amounts, or credentials.
`category_scan_progress` stores one durable `(posted_time, transaction_id)`
keyset cursor per user. `category_feedback` is the owner-choice journal described
below.

All four category tables are additive current-schema tables. Fresh databases
create them during setup, and existing databases gain missing tables and
triggers on the first category read or write without converting rows.
Transaction and user deletion cascade to the evaluation and journal rows.
Source-facts changes and
transaction name, source, or source-account changes delete the evaluation and
any inferred assignment, while user and bank assignments keep precedence. An
explicit user assign or clear deletes the evaluation in the same sidecar
transaction.

## Bank values

SimpleFIN v2 has no standard category field. `extra.category` is
provider-specific. The adapter keeps it as source evidence and maps only
assignable values onto the fixed set: an exact assignable key first, then a
detailed value whose leaf prefix (or leafless-group prefix) is assignable,
then common aliases mapped to leaves. A bank value that resolves only to a
group with leaves (a bare group, or a detailed value under one) is not
assignable, so it falls through to the classifier rather than being stored.
Aliases that named only a group with no unambiguous leaf were dropped.
An unknown value likewise falls through to the classifier.

SimpleFIN v2 adds structured errors and connections, not categories. The
planned merchant category code is not available from the Bridge. The sync
uses protocol version 2 and keeps `extra.category` as provider evidence.

## Asynchronous classifier

`backend/internal/categorization` owns the classifier seam. The current
implementation is a deterministic keyword classifier, versioned as
`keyword-v5`. It assigns a leaf where a leaf rule applies; where only a
group rule applies it assigns the group as an inferred hint.

When `ML_JUDGMENT_URL` names a judgment endpoint, both mains compose a
composite classifier: keywords answer first and the learner
(`ml-categories-v2`) backfills only what keywords skip, so the model can
add labels but never replace a keyword answer. `ML_CATEGORIES=0` forces
keyword-only. A learner provider failure defers only the skipped transactions
with the sanitized `provider_error` code; keyword assignments remain assigned.
Every classifier call returns an outcome for every input. Keyword misses and ML
no-request, uncertain, or unsupported results are terminal `evaluated` outcomes.
Pending, unavailable, malformed batches, and provider failures defer the affected
transactions with the sanitized `provider_error` code. Context cancellation
remains an error. The learner fills only eligible
uncategorized rows, never bank or user assignments, the same as keywords. Each
stored assignment records the producer that made it, while the evaluation records
the classifier composition version (`composite/ml-categories-v2+keyword-v5`).

The learner judges group kinds and leaf kinds. A transaction emits only the
leaf kinds its leaf descriptor signals support, plus its group kind as
fallback; the leafless assignable groups (`INCOME`, `LOAN_PAYMENTS`,
`HOME_IMPROVEMENT`, `TRAVEL`) stay single kinds. Selection prefers a
supported confident leaf over its own group, with the group display order
breaking ties across groups, so a learner answer lands as a leaf where a
leaf was judged and as an inferred group hint where only the group was.
Deferral is per kind: a pending leaf never blocks a ready group answer and
a pending group never blocks its ready leaf, while a pending kind of an
earlier group blocks a later group's pick. The versioned seed in the repo
carries the leaf-trained weights: the candidate was trained and measured
off-deployment first (see [eval datasets](eval-datasets.md)) and then
installed as the repo seed in the same change, so code and model reach
production together. Installing that seed into a live deployment stays a
separate operator step (see Install runbook below), because boot never
overwrites a learner database that recorded feedback.

The learner previously opened judgment sessions with no training feedback, so
user overrides did not train the learner yet; warm weights came from the
regenerated seed. Matured owner labels now train through the journal below.
Measured on 282 owner-reviewed prod rows (266
emitting requests; 16 emit none and stay uncategorized) with the real
components: keyword alone labels 84 correctly with zero wrong; with
learner backfill 232 are correct with 6 new errors on rows that would
otherwise stay uncategorized. Held-out public descriptors score 0.91
confident precision on unseen merchants, so the model generalizes rather
than memorizing training rows.

A periodic worker scans eligible bank transactions in ascending
`(posted_time, transaction_id)` keyset order from the durable per-user cursor.
It processes at most one candidate batch per user per run so a large backlog
cannot starve other users. Terminal evaluations are excluded, and deferred
evaluations become eligible only when their retry time arrives. Reaching the end
wraps to the head once for that scan, which picks up backdated new rows and
explicit clears. An interrupted run resumes from the last committed cursor.

Classification happens outside the publication transaction. The worker then
re-reads current name, direction, and exact source-facts JSON, compares the
deterministic evidence fingerprint, and publishes each current outcome plus the
cursor in one short batch transaction. Stale results create neither a category
nor an evaluation, but the examined cursor still advances. Assigned outcomes use
the conditional inferred upsert and never replace user or bank rows. Deferred
attempts back off exponentially from 15 seconds to a one-hour cap; terminal
outcomes clear the retry time.

Legacy inferred assignments without an evaluation are not automatically queued.
Changed evidence removes the stale inferred assignment and evaluation so the row
can be classified again.

The worker does not classify recurrence rules. Owner-authored transactions are
also skipped; the user can still assign a category to those transactions through
the API.

### Keyword rules

The keyword classifier and the learner descriptor signals share one descriptor
text and one needle matcher. A needle padded with spaces matches whole tokens
rather than substrings, following the `" INS "` precedent. That boundary form
keeps `SPA` out of `SPAXX`, `IRS` out of `FIRST`, `TAX` and `TAXES` out of
`TAXI`, and `METRO` out of `METROPOLIS`, while the bare words still fire for a
day spa, an IRS payment, estimated taxes, and Valley Metro. A Metropolis
Parking descriptor classifies as `TRANSPORTATION_PARKING_AND_TOLLS` through its
`PARKING` word, which is checked before the transit rule.

Leaf rules are ordered and whitelist-based. Delivery (`UBER EATS`,
`DOORDASH`, `GRUBHUB`) precedes rideshare and dining, so a delivery
descriptor naming the restaurant still leaves as delivery. Fuel brands and
`SAFEWAY FUEL` precede groceries, so a fuel descriptor is
`TRANSPORTATION_GAS`. Groceries include Whole Foods, Trader Joe's, Safeway,
H Mart, Publix, QFC, and Costco. Coffee (Starbucks, `COFFEE`, and TST*
vendors named for a cafe or coffee shop) precedes dining out, whose TST*
default follows only after the coffee check and whose `SQ *` vendors are
whitelisted one by one. Parking precedes public transit. ORCA card
descriptors (`ORC*…`, for example `ORC*REGIONAL 4`) are
`TRANSPORTATION_PUBLIC_TRANSIT`, in both the keyword rule and the
transport descriptor signal. Amazon
marketplace, Amazon.com, Target, and Walmart are
`GENERAL_MERCHANDISE_GENERAL_SHOPPING`, after the Amazon Web Services
software carve-out and the Amazon deposit income carve-out. Walgreens and
CVS are `MEDICAL_PHARMACY`. Where no leaf rule applies but a group rule
does (a bare `AMAZON` outflow or a mixed food-and-fuel stop), the
classifier leaves the group as an inferred hint.

Ordered carve-outs keep brand needles from capturing their own exceptions.
Amazon Web Services is `GENERAL_SERVICES_SOFTWARE_AND_SUBSCRIPTIONS` before
the bare `AMAZON` merchandise case, and Amazon deposit and payroll inflows
are `INCOME`. Safeway Fuel is `TRANSPORTATION_GAS` before the Safeway
grocery case. Costco descriptors are `FOOD_AND_DRINK_GROCERIES` in the
keyword classifier and `COSTCO` no longer appears in the merchandise
descriptor signal, so the keyword and learner sides agree at the group.
Dividend inflows are `INCOME`.

The fee-descriptor signal includes `ANNUAL MEMBERSHIP FEE` and `LATE FEE`,
so the learner judges `BANK_FEES` for those outflows as well as for
overdraft and service-fee wording.

The transfer and loan rules cover the large patterns that previously emitted
no signal. Zelle and Venmo payments to a person are
`TRANSFER_OUT_PAYMENTS_TO_PEOPLE` and receipts from a person are
`TRANSFER_IN_FROM_PEOPLE`. A `PAYMENT TO` descriptor that also names a
`CARD` is `TRANSFER_OUT_ACCOUNT_TRANSFER` when money leaves, and a
`THANK YOU` payment credit inflow is `TRANSFER_IN_ACCOUNT_TRANSFER`.
Sallie Mae descriptors and loan autopays are `LOAN_PAYMENTS`, while a bare
autopay with no loan wording is not captured by the loan rule. The SoFi
pair is an internal transfer by owner decision: a `SOFI ACHPAYMENT`
outflow is `TRANSFER_OUT_ACCOUNT_TRANSFER` and the matching interest and
late fee inflow is `TRANSFER_IN_ACCOUNT_TRANSFER`. `ACCTVERIFY` and
reinvestment descriptors likewise take the account-transfer leaf for their
direction. A contribution inflow matches none of these rules and stays
uncategorized. In the descriptor signals, a Safeway Fuel descriptor
suppresses the food signal. An Amazon Web Services descriptor, including one
that names only the `AWS` token, suppresses the merchandise signal and emits
the services signal instead. An Amazon deposit inflow suppresses the
merchandise signal and emits the payroll signal, matching the keyword rule.
The model keeps training on competing signals for every other overlap.

### Reprocess

Classifier and model version changes do not requeue stored outcomes by
themselves. After a composition change the operator runs the one-time
`category-reprocess` tool against a verified candidate copy of the database,
as recorded in [deploy/MIGRATIONS.md](../deploy/MIGRATIONS.md). The tool
deletes every inferred assignment and every non-deferred evaluation and resets
the scan cursors, while keeping deferred evaluations, bank assignments, and
the feedback journal untouched. User assignments holding an assignable key
are likewise untouched. Stored keys are checked verbatim, so a key with
surrounding whitespace is not assignable and is converted like any other
non-assignable stored key (a broad group, a padded key, or an unknown
key). Automatic conversion uses the current keyword classifier on the
row's current bank evidence and stays within the stored group. A row with
no such leaf refuses the run without writing and prints the row IDs: the
operator starts with `--dry-run`, collects the unresolved IDs, and
supplies `--map ID=KEY` for each. An explicit map is an owner decision,
validated as assignable, and may target any assignable key, including a
leaf of another group. The candidate must be checkpointed (absent or
empty `-wal`): a non-empty WAL is refused before any connection opens, so
the refusal leaves the main file, `-wal`, and `-shm` byte-identical;
planning then runs read-only and the tool re-plans inside its write
transaction before writing. Its postconditions prove every protected row
unchanged in count and content except the converted user rows, which
change exactly from the stored key to the planned key, before the
candidate may be published. The worker then reclassifies from the head
with the current composition. The exact operator procedure lives in the
[category-reprocess README](../backend/scripts/one-time/category-reprocess/README.md).

## API and interface

`GET /v1/transactions` adds `category` and `categorySource` to each transaction row.
Missing values mean uncategorized. Reads use all keys: the read enums
(transaction rows and the categorize response) carry the full key set (16
groups plus 35 leaves), and a group value there is an inferred hint, never
a final category.

`POST /v1/transactions/{id}/categorize` accepts `{"category": "<key>"}` or
`{"category": null}` to clear a user override. The categorize request
enum is exactly the assignable set; a group key or any unknown key is
rejected with the validation error. A `BANK_FEES_*` key on an inflow is
likewise rejected with 422. It
requires an authenticated session on a writable server, and works on pending
bank rows. It does not replace the transaction row and does not touch the
financial model.

The transaction detail shows the category as one row beside the other
transaction fields. The picker is a grouped list of assignable keys only:
sections follow the frontend group display order, spending groups first
(Food, Getting around, Home, Shopping, and so on, with Money in and Money out
last), and leaves inside a section keep generated contract order. Leafless
assignable keys (`INCOME`, `LOAN_PAYMENTS`, `HOME_IMPROVEMENT`, and `TRAVEL`)
appear as their own items. No broad group is selectable.
Every item has a Lucide icon; leaves use their group's icon unless a
leaf-specific icon clarifies the choice. The source stays in the row's
accessible label, and a reset action appears when the user set the category.
The control saves immediately, so it stays separate from the transaction form.

An inferred row holding a broad-group provisional hint shows
`<Group label> · needs a category` in muted style with the source label, not
as a final category. Opening the picker lets the owner choose a leaf, with the
hinted group's section available; choosing a leaf saves that assignable key.
A user or bank row never shows this state.

Receipt items reuse the same grouped picker and the same assignable set. An
item's category is an assignable key or empty for no category, offered as a
**No category** choice in the picker; it is a form field in the receipt draft,
so it saves only with the draft or confirmation, never immediately. Over HTTP
the item category must already be a verbatim enum key or empty — a broad
group, free text, or padded value fails request validation with 422 before the
handler runs — and the frontend trims the draft value before sending. Below
that boundary the receipt service trims extraction results once and requires
verbatim membership in the assignable set, rejecting a broad group or any
other value in extraction results, drafts, and confirmed details. See
[receipt evidence](receipts.md).

## Boundaries

- Recurrence rules have no category. Occurrences inherit nothing in this
  version.
- Owner-authored transactions are not auto-classified.
- Model replacement deletes and reinserts transactions. The cascade drops every
  sidecar assignment, including user overrides on bank rows that the import
  preserves. Bank values return on the next sync; inferred values return when
  the worker scans again.
- Classifier or model revision changes do not requeue evaluated rows. Changed
  evidence, an explicit user clear, or the one-time `category-reprocess`
  operator tool does; `producer` records the version that made the current
  assignment.
- An explicit "uncategorized, do not suggest" state is not implemented.

## Journal

Every owner assign and clear appends one row to `category_feedback` in the
same SQLite transaction as the sidecar write: a journal failure rolls the
sidecar write back, so the two never diverge. The row records `action`
(`assign` or `clear`), the assigned key (for a clear, the removed key, or
null when the clear removed nothing), plus a snapshot of the bank row at
review time (`name`, `direction`, `facts_json`) and `created_at` unix
seconds. Setup creates the table for fresh databases and requires its current
shape for existing databases; runtime reads never repair it.
Deletes cascade exactly like the sidecar: removing a transaction or a user drops its
journal rows. Normal paths never update or delete journal rows. Bank and
inferred writes are not journaled; only owner choices train.

A full offline model refresh copies the current category sidecar, journal,
evaluations, and cursor after source facts so invalidation triggers do not erase
the copied state. A financial-only public copy keeps transaction categories but
excludes source facts, feedback, evaluations, and scan progress.

Row IDs are the zero-padded sequence (`%020d`), so lexicographic order is
sequence order.

## Quarantine and supersession

Maturation and expansion live in the journal-backed `judgment.FeedbackSource`
in the categorization package; the store stays dumb and returns rows only.
Two gates apply at `Page` time:

- Quarantine: only rows created at least 14 days ago are eligible. Fresh
  rows stop the page with the cursor held behind them, so a hasty
  correction, duplicate tap, or mislabeled row never becomes a weight before
  the owner has lived with it. Journal sequence order matches creation
  order, so unmatured rows are always the tail.
- Latest wins: only the newest row per transaction expands. Older rows are
  absorbed by advancing past them, so a changed mind never trains the label
  it replaced.

Each matured, latest row expands to one training item per request the
rebuilt serving request set emits. A leaf assignment confirms the leaf
kind and rejects every other emitted kind except the confirmed leaf's own
group, which stays neutral. The asymmetry with public training is
deliberate: public leaf rows also confirm their group, because a public
leaf label evidences group membership, while owner leaf feedback stays
neutral on its group so an owner's choice does not move the fallback kind
they did not judge. A journal row already holding a group key
(legacy, or a leafless assignable group) confirms that group kind and is
neutral on that group's leaves (no leaf of the group is rejected),
matching the public training rule for group-only labels. A clear expands
to rejects only with no exclusion — a clear of a leaf rejects that leaf
and its group among the emitted kinds — since the owner endorsed nothing.
When the assigned kind emits no request (direction-gated or signal-free),
the row contributes rejects only (for a leaf, still excluding its group;
for a group, still excluding its leaves);
a clear that removed nothing contributes nothing, and a latest row that
expands to zero items still advances the checkpoint past itself. The expansion rebuilds
requests with `CategoryJudgmentRequests` on the stored snapshot:
deterministic, and the same builder as serving. The request builder
emits the 16 group kinds plus every leaf kind its signals support.

Item event IDs share the row's sequence prefix as `f"{seq:020d}:{slot:02d}"`
(slot 00 is the confirm when the assigned kind emits a request; otherwise
rejects start at 00), so IDs are unique
and strictly ordered within `(after, cursor]`, and the page cursor is the
last emitted item ID. Every item carries run ID `category-feedback`.
Unmatured tail rows stop the page with the cursor behind them; superseded
rows advance the cursor past them without emitting. Pages are row-atomic
within one code version: a page flushes only whole journal rows within
its limit, and a single row larger than the limit is emitted whole, so
one journal row's expanded items are never split across pages and
training batches cannot skip or duplicate slots. A cursor left inside a
row by an older splitting version drops that row's remainder and advances
past the row instead of resuming inside it.

The journal only records; it never writes the learner directly. Matured
rows train through session-open delivery (see Delivery below), and seed
promotion happens only through the off-deployment recipe in the
Promotion loop below.

## Delivery

`MLClassifier` carries an optional `Feedback` training source, set per tick
by the worker from the scoped store and the owner. The next per-`Classify`
session open delivers the matured journal rows and judges in the same call:
no new goroutines, no signature changes. Nil keeps the original behavior
(immediately-complete empty source), and keyword-only compositions never
implement the setter, so they never train. The source owner is
`categorization:<user>`: payment checkpoints use the bare user ID against
the same deployment-wide learner, and sharing one would interleave two
unrelated event-ID streams under one checkpoint.

## Promotion loop

Matured labels promote through the existing seed recipe, not through a live
write path:

1. Export matured journal labels (quarantined, latest-per-transaction).
2. Train a candidate model off-deployment.
3. Verify the gates (quarantine, supersession).
4. Seed swap with a backup of the replaced database, following the
   [canonical seed procedure](../ml/eval/README.md#regenerate-the-canonical-seed)
   for `ml/seed.sqlite3`; provenance is recorded in `docs/eval-datasets.md`.

The learner never writes its own seed; an operator performs the swap.

## Install runbook (leaf seed)

Code and candidate model reach production together: the release image
bakes the versioned seed, and boot installs it only over a missing or
unlearned learner database. To install the baked seed into a live
deployment that already recorded feedback, the shipping session runs
this install immediately after the release verifies, in the same
session: any row classified in between was judged by the old learner
under the new code, and those interim assignments persist until the
reprocess in step 7.

The live learner database runs in WAL mode, and boot's seed install
deletes the `-wal`, `-shm`, and `-journal` sidecars beside the target
before copying the seed, so the swap must handle all three files, never
the main file alone:

1. Release the code (the image carries the new `ml/seed.sqlite3` at
   `ML_SEED_PATH`). Record the learner's current `/state` revision
   (its generation) for the proof in step 6.
2. Open the maintenance window: create the `/data/waypoint-maintenance`
   marker and restart the service. At a boot with the marker present,
   the runtime serves maintenance and starts neither the API nor the
   ML sidecar, so both writers are stopped before any file moves.
3. Copy all three files aside — on Northflank the live path is
   `/data/ml-v2.sqlite3` (named by `ML_MODEL_PATH`) plus its `-wal` and
   `-shm` sidecars — into a private backup directory on the volume
   (mode 700). This copy-all-three method is the chosen one; do not
   checkpoint-and-copy. Run every copy, removal, and later restore as
   the app user (uid and gid 10001, for example through
   `northflank exec … --user 10001 --group 10001`), or `chown 10001:10001`
   what you restore, so the runtime can open the files. Verify the copy
   opens and recorded learning: opening the copied database reports
   `events > 0`.
4. Remove all three files from the live path.
5. Clear the maintenance marker and restart, so boot installs the
   baked seed as the live learner database.
6. Verify the install, not just readiness: `/readyz` returning `ok`
   proves only the API, because the runtime tolerates ML provider
   failure and keeps serving. Require runtime log proof — the line
   `northflank runtime: installed learner seed from /app/ml/seed.sqlite3`
   — or a changed ML `/state` revision/generation against step 1. Then
   require journal replay evidence for both learners: the payment
   learner shares this database and is reseeded by the same swap, and
   both the `categorization:<user>` category checkpoints and the bare
   user payment checkpoints are fresh in the seed copy, so matured
   journal rows redeliver on the next ticks under the unchanged
   quarantine and latest-wins rules. Delivery rides a judgment session,
   which opens only when a worker tick has candidates, so the replay
   proof comes after step 7 creates them: after the first post-reprocess
   rescan tick, require both owners' `checkpoints` cursors to have
   advanced and the learner revision to have incremented.
7. Run the one-time `category-reprocess` tool unconditionally after
   the install, on a verified candidate copy of the app database,
   publishing only after its postconditions pass. Unconditional,
   because any candidate classified during the window — however short,
   if step 2 followed the release immediately — carries an old-learner
   judgment under the new code; reprocess clears inferred assignments
   and evaluations so history is reclassified with the leaf seed
   (user and bank rows and the journal are untouched, deferred
   evaluations are kept), and the worker rescans.

Rollback: open the maintenance window again (marker plus restart, so
nothing writes), delete the live seed database and its `-wal`/`-shm`/
`-journal` sidecars, restore all three backed-up files as uid 10001 to the live
path, clear the marker, and restart.

## Training gates

Two levers, never confused:

- `ML_CATEGORIES=0` forces keyword-only judging. It controls judging: the
  learner stops answering, while delivery is moot.
- `ML_TRAINING=0` pauses all matured-feedback delivery. It controls
  learning: both the payment and the category paths behave as
  immediately-complete empty sources while the gate is off. The default
  (unset or any other value) trains.

## Payment parity

`paymentFeedbackSource` enforces the same 14-day quarantine and
latest-wins per judgment request. Payment answers are single-shot
immutable, so latest-wins is a no-op safeguard; the quarantine is the
behavior change: fresh payment answers wait out the quarantine instead of
training on day zero, and the page holds its cursor behind them. Existing
learned databases keep their weights; only new feedback is gated.
