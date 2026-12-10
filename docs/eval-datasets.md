# Evaluation datasets and the seeded learner

The payment-pattern detector and the seeded learner are proven on public
labeled data before production feedback arrives. This document records
what data, what is real versus synthesized, and how the deployable seed
was produced. No dataset is vendored into the repo; the harness downloads
at eval time into a gitignored cache.

Machine-readable registry: `ml/eval/store/manifest.json` records each
source with row counts, sampling recipes, mapping pointers, seed hashes,
and regeneration commands; `ml/eval/store/README.md` covers verification.
No raw rows live there.

## Sources

| Source | Rows | License / attribution | Use |
| --- | --- | --- | --- |
| `DoDataThings/us-bank-transaction-categories-v2` (Hugging Face) | 68,000 descriptions, 17 categories, 4,000 each | MIT | Descriptor breadth: US statement formats across our exact kinds (Rent, Utilities, Insurance, Income) plus true-negative categories |
| Laramee MoneyData (`laramee26openBankTransactionData.xlsx`, Mendeley `dnxtg6n4rv`, mirror `kaggle.com/datasets/ank1r0/bank-transactions-dataset`) | 6,567 real transactions, one UK account | CC BY 4.0 — cite Firat et al., *MoneyVis: Open Bank Transaction Data and Beyond*, EuroVis Short Papers 2023 | Real timelines and amounts; UK direct-debit recurrence (water, broadband); UK descriptor generalization; year-over-year recurrence |
| `mitulshah/transaction-categorization` (Hugging Face, gated — local copy, never vendored) | 4,501,043 rows, 10 balanced categories (~450k each); eval sample 108,162 unique descriptions (4,000 per resolved leaf/group key, TRANSFER_OUT group 3) | Gated, license unconfirmed — eval-use only | Clean merchant-name descriptor breadth (no statement noise, no direction markers); per-key category coverage incl. HOME_IMPROVEMENT and GOVERNMENT_AND_NON_PROFIT |

Ruled out, on record: IEEE-CIS (masked columns, fraud-only — no purpose
signal); `ziadatalabs/FreeFinancialTransactions50M` (no description column —
useless for classification, volume-only); `Or4kool/transactions_data`
(813 rows, South-African rails — too small and off-distribution).

## Real vs synthesized (HF v2 arm)

| Element | Provenance |
| --- | --- |
| Descriptor strings, dataset labels | Real dataset |
| `[debit]`/`[credit]` marker | Dataset artifact; stripped before grouping, direction only |
| Occurrence dates (monthly series) | Synthesized: fixed base date, exact 30-day spacing, deterministic ±1-day wobble, fixed seed |
| Amounts | Synthesized per-category plausible bases with ±5% jitter (inside detector tolerance) |
| Provider alias table | Derived from the dataset's own merchant strings (first-token heuristic mirroring `NormalizedMerchantKey`); hit rate reported so mismatch is visible |

## Real vs synthesized (MoneyData arm)

Descriptions, direction (from the debit/credit columns), and the mapped
expected label are real; occurrence timing and amounts are still
synthesized by the Go harness, so this arm tests UK descriptor and label
generalization today. Wiring real timelines through is tracked future
work. Category mapping (documented judgment calls): water/energy/broadband
bills, council tax, and TV licence → Utilities; LV/Assurant/Zurich/Aviva →
Insurance; Principality/NatWest/Santander → Mortgage (no classifier:
true-negative check); one Peter Alan row → Rent; Swansea University rows →
Income. Expect descriptor misses on UK-specific wording (`VIRGIN MEDIA`
has no generic utility words; `SWANSEA UNI - PAY` has no payroll words) —
those are resolver-alias and descriptor-coverage findings, not model
failures.

## Real vs synthesized (mitul arm)

Descriptions, currency (as-is: USD/GBP/AUD/CAD/INR), and the mapped
expected label are real; direction is label-derived (Income inflow, all
others outflow — descriptions carry no marker), occurrence timing is a
single representative occurrence (`months=1`, no payment-series synthesis),
and amounts are per-label plausible bases with the same ±5% jitter as the
HF arm. Sampling is UNIQUE descriptions per resolved leaf/group key (4,000
per key; the TRANSFER_OUT group has only 3 unique withdrawal strings in
the source), fixed seed 7, keys in sorted order. Locked mapping: labels
map to a leaf where the label itself separates it, and mixed labels stay
at their group unless an unambiguous descriptor pattern separates a leaf
(the same patterns as the HF mapper in `ml/eval/datasets.py`): Food &
Dining→FOOD_AND_DRINK (DELIVERY/GROCERIES/COFFEE/DINING_OUT patterns),
Transportation→TRANSPORTATION (GAS/RIDESHARE/TRANSIT/PARKING/BIKES/CAR_UPKEEP
patterns), Shopping & Retail→GENERAL_MERCHANDISE except
IKEA/HOME DEPOT/LOWES→HOME_IMPROVEMENT and ELECTRONICS/CLOTHING/PETS
patterns→those leaves, Entertainment & Recreation→ENTERTAINMENT except
gym/fitness→PERSONAL_CARE_GYMS_AND_FITNESS and
STREAMING/GAMES/MOVIES patterns→those leaves, Healthcare &
Medical→MEDICAL_CARE (PHARMACY pattern), Utilities &
Services→RENT_AND_UTILITIES (PHONE pattern), Financial
Services→LOAN_PAYMENTS on loan/mortgage, GENERAL_SERVICES_INSURANCE on
insurance words, GENERAL_SERVICES_OTHER_SERVICES on tax-preparation
words, GENERAL_SERVICES on other tax words, TRANSFER_OUT on withdrawal,
else DROP (bare bank/investment names never reach the fixture),
Income→INCOME, Government & Legal→GOVERNMENT_AND_NON_PROFIT
(TAXES_AND_GOVERNMENT_FEES on an IRS/DMV pattern), and Charity &
Donations→GOVERNMENT_AND_NON_PROFIT_DONATIONS. Expect recall misses where
a clean merchant name carries no keyword evidence and emits no request at
all (single generic words, short names) — a descriptor-coverage finding,
not a model failure.

## The seed (`ml/seed.sqlite3`)

1,515,520 bytes of SQLite containing only the `model` row: warm weights
and per-kind example counts from training on the full HF v2 set plus all
of MoneyData plus the 108,162-row mitul sample (232,384 stream-level
events: 4,156 payment-pattern plus 228,228 single-transaction category —
57,763 HF, 1,760 MoneyData, 168,705 mitul), interleaved per source with
payment orders first (mitul excluded: single occurrences carry no
recurrence signal) then category orders HF, MoneyData, mitul. This seed
teaches group and leaf kinds (`ml-categories-v2`); it supersedes the
group-only seed (55,425 events over the 48,003-row mitul sample).
Coverage gate enforced at export per the
[canonical seed procedure](../ml/eval/README.md#regenerate-the-canonical-seed);
actuals per kind follow (payment actual: income 2,924, rent 208, utility 551, auto-insurance 473;
category group actual: INCOME 1,612, TRANSFER_IN 1,585, TRANSFER_OUT 5,787,
LOAN_PAYMENTS 2,551, BANK_FEES 1,143, ENTERTAINMENT 9,047, FOOD_AND_DRINK
17,265, GENERAL_MERCHANDISE 13,669, HOME_IMPROVEMENT 4,043, MEDICAL 8,953,
PERSONAL_CARE 5,867, GENERAL_SERVICES 9,037, GOVERNMENT_AND_NON_PROFIT 7,899,
TRANSPORTATION 21,480, TRAVEL 1,580, RENT_AND_UTILITIES 11,845; leaf
actuals clear 50 emitted events except the exempt leaves below, the
lowest non-exempt being GENERAL_SERVICES_PETS 69). HOME_IMPROVEMENT and
GOVERNMENT_AND_NON_PROFIT stay exempt from the 50-event gate by policy
(no HF label maps to them; the mitul arm warms them with 4,043 and 7,899
examples respectively, so they are model-decided on mitul evidence
alone), and GENERAL_MERCHANDISE_GIFTS (1), TRANSPORTATION_BIKES_AND_SCOOTERS
(13), and BANK_FEES_INTEREST_CHARGED (0) are exempt leaves under the
documented policy in `training.CATEGORY_COVERAGE_EXEMPT` — exempt means
weakly evidenced, and only gifts and interest-charged answer at
cold-start baseline. Probe of 600 requests (200 payment + 200
HF/MoneyData category + 200 mitul category) evaluates identically
in-memory vs fresh load (600/600), verified standalone after export.

## Prod-label fine-tune and the keyword-first default

A read-only copy of the prod app database (17MB, owner-only handling, never
committed) supplied 282 owner-reviewed labels across 12 keys (12 answers
given directly by the owner, 262 confident assistant proposals the owner
delegated, 8 flagged guesses; 16 rows emit no request and stay
uncategorized). Training on 80% with the warm seed reproduces the known
small-volume hedge (train set itself scores mostly uncertain), so the seed
was deliberately not re-exported from prod labels and no prod data entered
the repo. The enable decision was measured instead, with real components on
all 266 emitting groups: keyword alone 84 correct with zero wrong;
keyword-first with learner backfill 232 correct with 6 new errors on rows
that would otherwise stay uncategorized (joint correct 87.2%). Held-out
public merchants never trained on score 0.91 confident precision with 85%
production-outcome correct, so the model generalizes rather than
memorizing. Keyword-first ordering (learner can add, never replace) plus
the ML_CATEGORIES=0 kill switch is the shipped default on that evidence.

## Leaf seed measurement

A candidate seed teaching leaf kinds was trained off-deployment through
the canonical recipe into private scratch, measured below, and then
installed as the versioned seed above in the same change, so code and
model reach production together. No production learner database was
touched by the measurement; installing the baked seed into a live
deployment follows the install runbook in [categories](categories.md).

The candidate was measured on a private answer key of 418 production
transactions with owner-approved, double-blind agent labels on the 39
assignable keys (labels stay in private scratch; only these counts enter
the repo): FOOD_AND_DRINK_DINING_OUT 79, GENERAL_MERCHANDISE_GENERAL_SHOPPING 61,
FOOD_AND_DRINK_GROCERIES 55, FOOD_AND_DRINK_COFFEE 32,
GENERAL_SERVICES_SOFTWARE_AND_SUBSCRIPTIONS 18, TRANSFER_IN_ACCOUNT_TRANSFER 18,
TRANSFER_OUT_ACCOUNT_TRANSFER 17, TRANSPORTATION_BIKES_AND_SCOOTERS 16,
TRANSFER_OUT_PAYMENTS_TO_PEOPLE 12, INCOME 12, ENTERTAINMENT_MOVIES_AND_EVENTS 12,
TRAVEL 10, TRANSPORTATION_GAS 10, GOVERNMENT_AND_NON_PROFIT_TAXES_AND_GOVERNMENT_FEES 6,
LOAN_PAYMENTS 5, GENERAL_SERVICES_OTHER_SERVICES 5,
RENT_AND_UTILITIES_HOUSING_BILLS 5, ENTERTAINMENT_STREAMING 5,
GENERAL_MERCHANDISE_CLOTHING_AND_ACCESSORIES 4, GENERAL_SERVICES_INSURANCE 4,
MEDICAL_PHARMACY 4, TRANSPORTATION_PARKING_AND_TOLLS 4,
TRANSPORTATION_TAXIS_AND_RIDE_SHARES 4, GENERAL_MERCHANDISE_ELECTRONICS 3,
ENTERTAINMENT_GAMES_AND_HOBBIES 3, TRANSPORTATION_PUBLIC_TRANSIT 3,
GENERAL_SERVICES_PETS 3, PERSONAL_CARE_HAIR_AND_BEAUTY 2,
GENERAL_MERCHANDISE_GIFTS 2, MEDICAL_CARE 1, BANK_FEES_CHARGES 1,
FOOD_AND_DRINK_DELIVERY 1, TRANSFER_IN_FROM_PEOPLE 1, and
RENT_AND_UTILITIES_PHONE, PERSONAL_CARE_GYMS_AND_FITNESS,
BANK_FEES_INTEREST_CHARGED, GOVERNMENT_AND_NON_PROFIT_DONATIONS, and
HOME_IMPROVEMENT at 0 each. Requests and keyword
outcomes came from the real Go builder and classifier, judgments from
the real learner over seed copies, and candidate selection from the real
Go classifier code. Confident precision is measured over the rows each
configuration labels.

| Configuration | Leaf-exact | Group-correct | Wrong | Uncategorized | Confident precision exact (group) |
| --- | --- | --- | --- | --- | --- |
| keyword-v5 alone | 358 | 373 | 5 | 40 | 0.9471 (358/378; group 0.9868) |
| Current composition (keyword + group learner) | 358 | 374 | 5 | 39 | 0.9446 (358/379; group 0.9868) |
| Interim composition (keyword + old seed, new leaf requests/selection) | 364 | 379 | 5 | 34 | 0.9479 (364/384; group 0.9870) |
| Candidate composition (keyword + leaf learner) | 364 | 379 | 5 | 34 | 0.9479 (364/384; group 0.9870) |

The interim configuration (the old seed under the new builder and
selection) is identical to the candidate on this answer key, because
untrained leaf kinds answer from the baseline support-signal rule
whenever their leaf signal fires. The +6 leaf-exact margin is therefore
directional: it comes from the new signals and selection, not from the
retrained weights alone. The candidate labels 6 of the 40 keyword misses,
all leaf-exact, with no new wrong rows; the margin is small because
keyword-v5 already labels 378 of 418 rows. The leaf learner alone is more
conservative than the group learner (172 leaf-exact, 227 group-correct,
12 wrong, 179 uncategorized), so the keyword-first composition is what
carries the gain. On held-out data the interim baseline is weaker than
the candidate trained weights: held-out ML-only with the old seed marks
448 rows wrong (leaf-kind exact precision 0.7912, labeled-row group
precision 0.8628) against the candidate's 36 wrong (below), which is the
candidate's actual contribution. Held-out public precision for the candidate, on 4,800
unique mitul descriptions never sampled into its training (200 per
resolved key): leaf-kind confident precision 0.9152 (1,393/1,522
supported+strong leaf judgments exact; 0.9817 on leaf-expected rows) and
group-level confident precision 0.9773 (3,705/3,791).

The candidate carries 232,384 events (4,156 payment plus 228,228 category:
HF 57,763, MoneyData 1,760, mitul 168,705), its probe verified 600/600
identical, and every non-exempt group and leaf clears the 50-event gate
(lowest non-exempt: GENERAL_SERVICES_PETS 69). Exempt by the documented policy in
`training.CATEGORY_COVERAGE_EXEMPT`, with canonical emitted-event counts:
HOME_IMPROVEMENT 4,043 and GOVERNMENT_AND_NON_PROFIT 7,899 (exempt by
policy: no HF label maps to them), GENERAL_MERCHANDISE_GIFTS 1,
TRANSPORTATION_BIKES_AND_SCOOTERS 13, and BANK_FEES_INTEREST_CHARGED 0 (no canonical Fees descriptor carries
interest-charge wording). Exempt means weakly evidenced, not cold: only
GENERAL_MERCHANDISE_GIFTS (1 event) and BANK_FEES_INTEREST_CHARGED (0)
answer at cold-start baseline; the other exempt kinds are model-decided
on thin evidence until production feedback strengthens them.

Post-replay measurement is deferred to install time: no production
journal snapshot was available in scratch, and the production journal
has 6 rows, so replaying it onto the candidate at install time (see the
install runbook in [categories](categories.md)) is the measurement that
counts; its effect is bounded to those rows' expanded items.

Regenerate through the [canonical seed procedure](../ml/eval/README.md#regenerate-the-canonical-seed).
It exports to a private task scratch directory, verifies the seed and probe, and
requires a separate deliberate copy to `ml/seed.sqlite3`. Never export directly
over the versioned seed as a drive-by. Removing the seed requires removing the
Dockerfile `COPY` and the `ML_SEED_PATH` env together, or every image build fails.

Generalization check (held-out distribution, not train-set accuracy):
a learner trained on HF-only baseline findings scores 10/11 on
MoneyData agreeing probes (utility 7/7 including UK merchants, income
3/3; the single miss is the lone rent row, which carries no rent
signal in any dialect — a documented descriptor gap, not a model
failure).

## Boot behavior (`deploy/northflank/runtime.py`)

Seed wiring is live: at boot the runtime installs the baked seed over a
missing or unlearned live database, keeps a database that recorded
feedback, and fails loud on corruption.

The ML service starts before the Go server. When `ML_SEED_PATH` points at
the baked seed, it is installed as `ML_MODEL_PATH` only if the live
database is missing or shows zero learning (empty `events` table). A
database that recorded feedback is never overwritten; a corrupt one fails
loud for the operator. `ML_SEED_DISABLE=1` skips seeding. The Northflank
image sets `ML_SEED_PATH=/app/ml/seed.sqlite3`; the default Go-only image
has no learner and is unaffected.
