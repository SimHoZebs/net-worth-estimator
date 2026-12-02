# Pending settlement and occurrence claims

A pending bank row is an authorization, not a posted charge. Sync stores it
disabled, so it never moves balances. A live hold shows **Pending**; a hold
that vanished without a posted charge shows **Did not post**.

## Settlement decision table

A posted charge that settles a hold updates that hold under its own
id instead of deleting the hold and creating the charge. Settlement preserves
the hold's original **Occurred** date while applying the posted values and the
posted bank key to the same row. Matching uses the posted instant, falling
back to the occurred date when no posted date is available. The activity
list displays the occurred date, and occurrence claims keep that date as
well. A posted charge that reuses its hold's id updates by key.

The join uses the merchant profile: same mirror account, same direction, the
same leading merchant tokens after authorization noise and processor prefixes
are removed, posted within the profile's window, amount within the profile's
band. A hold descriptor that names the authorization (`LYFT *TEMP AUTH
HOLD`) still joins the posted descriptor for the same merchant
(`LYFT *STANDARD`). When both descriptors carry a branch or product token,
the tokens must agree. A single-token hold still lists each variant, and
the uniqueness guard or the owner picks the right one. The pair must be unique.

| Match situation | Outcome |
| --- | --- |
| Unique pair inside the profile window and band, same direction, tokens agree, profile allows auto-convert | Auto-convert: the posted charge updates the hold in place under the hold id |
| Unique pair but the profile forbids auto-convert | Candidate: the owner resolves the group by hand |
| Several candidates for one hold, or several holds for one candidate | Void plus insert: the hold is voided, the charge is inserted, and the owner links or removes either side by hand |
| Zero-amount authorization, direction mismatch, or uncovered account | Never joins; no conversion |

The transaction detail asks the backend for candidates. The browser keeps no
matching rule. The closest candidate is preselected, and the picker keeps
`No link — just remove` available. Removing the hold record leaves the posted
charge unchanged.

### Pending claims on holds

Claiming a pending hold clears pending and enables the row so it
participates. When the claim supplies no posted date, the bank's transaction
instant is copied to posted time. Pending seeds carry no posted time, and
recorded rows require a positive one. The copied instant is explicitly
marked provisional in the sparse `transaction_provisional_postings`
satellite; timestamp equality never decides settlement state. A claim that
supplies a posted date confirms that date immediately. The editor rejects a
claim with no occurrence date instead of saving the row unlinked.

### Settled rows and later bank rows

A posted charge that matches a pending or explicitly provisional claimed hold
joins it the same way, so the claim survives settlement. A settled,
non-provisional claimed row is an owner record and is never a conversion
target for a different-key charge. Refreshes never demote a claimed row back
to a pending seed. Pending refreshes preserve the provisional marker and its
posted instant. The first real same-key posting clears the marker and applies
the final amount and descriptor while preserving the occurred date, even when
the real posted instant equals the occurred instant. Repeat feeds are then
no-ops. Any non-claim owner save clears the marker, so an owner-edited
positive posted date is settled even when it equals occurred time.

### Candidates for holds that never auto-convert

Profiles with `one-to-many` or `many-to-one` capture never auto-convert, and
the same rule applies to any profile with `autoConvert` false. The owner
receives candidates and resolves the group by hand.

## Occurrence claims

A one-time row records an occurrence of a scheduled rule through **Records
an occurrence of** and **Replaces occurrence on**. The claim names the
occurrence the schedule guessed; it never re-dates the row. The occurrence
happened when the transaction happened: recorded rows display and sort by
their own day, and the claim only suppresses the guessed occurrence in
projections. Pending rows accept claims and owner edits while their other values
stay editable: the claim lives outside the synced columns, and the
pending-to-posted conversion keeps the same row id.

The owner may also settle or restore a hold by setting a posted date in the
dates modal, which promotes the row to settled enabled with that posted instant.
There is no manual void; void is a sync-only concept. Clear-only is enforced from
the sync side: the owner cannot set pending or void, and a settled row never
becomes pending or void by an owner write. A pending seed has no posted date.
Setting a posted date while the bank still reports the same pending key is
ephemeral; the next sync refresh restores the bank's pending lifecycle.

Owner lifecycle transition matrix (bank rows only):

| From | Owner action | Result |
| --- | --- | --- |
| Settled | Set pending/void true | Ignored, remains settled |
| Settled | Change dates | Enabled stays as stored |
| Pending | Set a posted date | Settled enabled with that posted date |
| Pending | Set void true | Ignored |
| Void | Set a posted date | Settled enabled with that posted date |
| Void | Set pending true | Ignored |

Void rows are editable and may be restored the same way by setting a posted date.

Validation requires each claimed occurrence to be a scheduled date of an
existing rule, with one claim per rule and date.

After bank sync, an unclaimed row that unambiguously matches one free
occurrence is claimed automatically, with the same stored claim and gates as a
manual link. A schedule created from a confirmed pattern stores that pattern's
normalized merchant key on its promotion, so future movements are matched by
the observed merchant identity instead of the editable schedule name. Renaming
the schedule leaves its automatic claims intact. Schedules with no promotion
keep the name-based match, and every other route, amount, date-window, and
single-winner gate stays unchanged.

## Appendix A: merchant profiles

Settlement behavior is data, not a code branch per merchant.
`backend/internal/simplefin/profiles.json` holds one conservative default
plus a small set of behavior classes: `tipped`, `estimate`, `floor`,
`lodging`, and `split`. Each profile sets the settlement window, amount mode,
capture mode, and whether the pair may auto-convert.

The `merchants` map assigns a merchant key to a profile. Adding a service is
normally one map entry. Adding a new behavior is a new profile, which is rare
and reviewable. The matcher reads the profile for the hold's merchant key.
Unknown merchants keep the default.

Profiles with `one-to-many` or `many-to-one` capture never auto-convert. The
owner receives candidates and resolves the group by hand. The same rule
applies to any profile with `autoConvert` false.

The shared conformance fixture in
`backend/internal/simplefin/testdata/settle-cases.json` is the behavior
contract. It covers renamed authorizations, tips, estimates, gas floors,
longer lodging windows, marketplace splits, and the rejection cases.

## Appendix B: settlement backfill

Bank corrections to settled rows apply automatically. A same-key settled
re-delivery is compared against the last bank-delivered facts in
transaction_source_facts, never against the possibly owner-edited row. When the
bank changed a bank-owned field (amount, posted time, bank description facts),
only those fields update the row. The owner name, category, claim, enabled, and
every other owner edit stay untouched. A changed bank description keeps the
owner name when the owner renamed the row and only refreshes the stored facts.
Unchanged re-deliveries stay no-ops.

For databases that predate the satellite, the offline backfill first applies the
legacy lifecycle and equality conditions, then requires persisted source facts
with `pending` exactly boolean `true` and a present numeric `postedTime` exactly
equal to zero. Both signals are required because a pending feed item can carry a
positive posted timestamp and a settled item can carry zero. Future SimpleFIN
facts persist `pending` from `Transaction.IsPending()`.

Legacy facts with `pending: false`, absent pending, or any other unknown shape
remain unmarked; pre-flag documents normally backfill zero markers. A positive
posted time also stays unmarked even when `pending` is true. Missing facts, a
missing facts table, and non-numeric values remain unknown so owner edits and
exclusions survive. Malformed candidate facts abort the migration before
publication. Equality alone is never applied universally as settlement evidence.
