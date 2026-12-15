# Pending settlement and occurrence claims

A pending bank row is an authorization, not a posted charge. Sync stores it
disabled. A live hold shows **Pending**; a hold that vanished without a
posted charge shows **Did not post**. Which rows each surface counts is
defined once as the named participation rules in
[TERMS section B](TERMS.md#b-balance-check); the matrix below is those
rules applied to the six lifecycle states.

## Participation matrix

| State | Execution | Evidence | Confirmed payment | Funding entries | Claimed-average baseline |
| --- | --- | --- | --- | --- | --- |
| Pending, disabled, unclaimed | No | Yes | No | No | No |
| Pending, enabled, claimed | Yes | Yes | No | Yes | Yes |
| Void, disabled | No | No | No | No | No |
| Void, enabled | Yes | No | No | No | No |
| Settled, enabled, unclaimed | Yes | Yes | Yes | Yes | No |
| Settled, owner-disabled | No | No | No | No | No |

The claimed-average column counts claimed rows only, so a settled enabled
claimed row counts there too. A claimed pending hold therefore already
moves balances, funding ledgers, and the claimed-average baseline while a
statement payment still refuses it as unconfirmed credit; that refusal is
the conservative-credit exception named in TERMS, kept deliberately. An
unclaimed pending hold counts only as evidence, and an enabled void row
executes while counting as evidence nowhere.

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
matching rule. Vanished holds receive candidates, and so do live pending
holds in profiles that never auto-convert, using the same merchant-profile
matcher. Pending holds in auto-converting profiles receive an empty list:
they convert on their own and need no picker. The closest candidate is
preselected. Merging moves a lone hold claim to the posted charge when the
charge records none; when both sides claim different occurrences the server
rejects the merge until the owner releases one claim. Removing the hold record
leaves the posted charge unchanged.

### Pending claims on holds

Claiming keeps a pending hold pending and only enables it (see the matrix
above); it stays pending with no fabricated posted date. The normal
same-key settlement fills the real posted date. A claim that supplies a
posted date settles immediately with that date. The editor rejects a claim
with no occurrence date instead of saving the row unlinked.

### Settled rows and later bank rows

A posted charge that matches a pending claimed hold joins it the same way, so
the claim survives settlement. A settled claimed row is never a conversion
target for a different-key charge. Refreshes never demote a claimed row: a
claimed pending hold stays pending enabled, and a claimed settled row stays
settled. The same-key posted charge settles the hold in place while preserving
the occurred date. Repeat feeds are then no-ops.

A claimed hold that vanishes from the feed becomes void and shows **Did not
post**. Its claim no longer suppresses the scheduled occurrence, which returns
to expected.

Bank corrections to settled rows apply automatically. A same-key settled
re-delivery is compared against the last bank-delivered facts in
`transaction_source_facts`, never against the possibly owner-edited row. When
the bank changed the amount or posted time, only those fields update the row.
A changed bank description refreshes only the stored bank facts. The owner
name, category, claim, enabled state, and every other owner edit stay
untouched. Unchanged re-deliveries stay no-ops.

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
Void rows are editable and may be restored the same way by setting a posted
date. The full owner transition table, including the ephemeral-settle
note, is [Appendix B](#appendix-b-owner-lifecycle-edits-and-claimed-average-matching).

Validation requires each claimed occurrence to be a scheduled date of an
existing rule, with one claim per rule and date.

After bank sync, an unclaimed row that unambiguously matches one free
occurrence is claimed automatically, with the same stored claim and gates as a
manual link. A schedule created from a confirmed pattern stores that pattern's
normalized merchant key on its promotion, so future movements are matched by
the observed merchant identity instead of the editable schedule name. Renaming
the schedule leaves its automatic claims intact. Schedules with no promotion
keep the name-based match, and every other route, date-window, and
single-winner gate stays unchanged.

Amount matching depends on the schedule's amount: a literal schedule claims
within ±15% of the literal, and a claimed-average schedule claims within
±15% of its robust-average baseline (with spike handling for rows outside
the band). The full matching arithmetic, including spike allowance and
same-batch counting, is
[Appendix B](#appendix-b-owner-lifecycle-edits-and-claimed-average-matching).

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

## Appendix B: owner lifecycle edits and claimed-average matching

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

Amount matching depends on the schedule's amount. A literal schedule claims a
row whose amount is within ±15% of the literal. A claimed-average schedule
(`claimed-average` amount provider, see the amounts section of
TECHNICAL_OVERVIEW) claims a row within ±15% of its robust-average baseline:
the robust average over the last-window claims, computed by the same function
the provider uses and falling back to the schedule's `fallback` amount when
fewer than two claims are in the window. A row outside ±15% of that baseline
still claims as a spike when simulating its insertion into the same
last-window claims keeps spikes within the schedule's spike allowance and
the new amount is itself an excluded spike (developer configuration
`ClaimedAverageConfig.SpikeAllowance` in `DefaultClaimedAverageConfig`, not a
user setting); otherwise it does not claim. A claim assigned earlier in the
same batch counts toward the window and spike allowance for later
transactions in that batch. Within-±15% candidates beat spike candidates,
and zero or multiple winners still means no automatic claim.
