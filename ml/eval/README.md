# Real-dataset evaluation harness

Proves the payment-pattern pipeline on public data: descriptor rows from a
real labeled dataset are normalized through the existing Go backend
(grouping, recurrence, signals, classifications), scored against dataset
labels, and used to train the online learner. Timing measurements substantiate
the online-learner volume claim.

## Dataset

- Source: `DoDataThings/us-bank-transaction-categories-v2` (Hugging Face).
- License: **MIT** (from the dataset card metadata).
- Content: 68,000 rows, exactly two columns: `description`
  (US bank-statement-format strings such as `[debit] PG&E`,
  `TRAVELERS PREMIUM PPD`, `BROOKFIELD RENT PMT`, `FARMERS INS BILLING`)
  and `category` (17 values: Restaurants, Groceries, Shopping,
  Transportation, Entertainment, Utilities, Subscription, Healthcare,
  Insurance, Mortgage, Rent, Travel, Education, Personal Care, Transfer,
  Income, Fees; 4,000 rows each).
- Honesty note: the card calls it a synthetic dataset. The descriptors are
  synthesized but modeled on real bank formats with 500+ real merchant
  names; the labels are provided. Treat results as evidence about
  descriptor handling, not as production precision/recall.

Second category arm:

- Source: `mitulshah/transaction-categorization` (Hugging Face, gated —
  evaluated from a local copy, never vendored).
- Content: 4,501,043 rows, four columns
  (`transaction_description`/`category`/`country`/`currency`), 10 balanced
  categories (~450k each) of clean merchant-name descriptions (no
  bank-statement noise, no direction markers, no amounts). It trains
  descriptor breadth only — it never replaces owner labels as ground truth.
- Sampling: UNIQUE descriptions per resolved leaf/group key, 4,000 per key
  (fewer only when a key exhausts uniques: the TRANSFER_OUT group has 3),
  fixed seed 7, stratified — 108,162 rows regardless of
  `--slice`/`--full`. Currency is
  carried as-is; amounts are synthesized per-label plausible bases with the
  same ±5% jitter as the HF arm; `months` is 1 (single representative
  occurrence, no payment-series synthesis).

## Category mapping (locked)

HF/MoneyData labels map onto category keys identically in the Go
evalharness and the Python scorer (a mismatch raises): Income→INCOME,
Rent→RENT_AND_UTILITIES_HOUSING_BILLS, Utilities→HOUSING_BILLS (PHONE leaf
on a phone-carrier pattern), Insurance→GENERAL_SERVICES_INSURANCE,
Mortgage→LOAN_PAYMENTS, Transfer→TRANSFER_IN on inflow else TRANSFER_OUT
(people-transfer leaves on a Zelle/Venmo pattern), Groceries→FOOD_AND_DRINK_GROCERIES,
Restaurants→FOOD_AND_DRINK_DINING_OUT (DELIVERY leaf on a delivery pattern),
Shopping→GENERAL_MERCHANDISE_GENERAL_SHOPPING (ELECTRONICS, CLOTHING, or PETS
leaf on those patterns), Transportation→TRANSPORTATION (GAS, RIDESHARE,
TRANSIT, PARKING, BIKES, or CAR_UPKEEP leaf on those patterns),
Entertainment→ENTERTAINMENT (STREAMING, GAMES, or MOVIES leaf on those
patterns), Subscription→STREAMING on a streaming pattern else
SOFTWARE_AND_SUBSCRIPTIONS, Healthcare→MEDICAL_CARE (PHARMACY leaf on a
pharmacy pattern), Travel→TRAVEL, Education→GENERAL_SERVICES,
Personal Care→PERSONAL_CARE (GYMS or HAIR leaf on those patterns),
Fees→BANK_FEES_CHARGES (INTEREST_CHARGED leaf on an interest-charge pattern).
HOME_IMPROVEMENT and GOVERNMENT_AND_NON_PROFIT stay exempt from the
coverage gate by policy — no HF/MoneyData label maps to them; the mitul
arm warms their weights, so they are model-decided on mitul evidence
alone rather than cold-start baseline. Labels map to a leaf only where the label itself separates it;
mixed labels stay at their group unless an unambiguous descriptor pattern
separates a leaf.

Mitul labels map identically in Go (`splitMitul`) and Python
(`datasets.resolve_expected_mitul`); a mismatch raises: Food & Dining→FOOD_AND_DRINK
(DELIVERY, GROCERIES, COFFEE, or DINING_OUT leaf on those patterns),
Transportation→the same transport patterns as HF, Shopping & Retail→GENERAL_MERCHANDISE
except IKEA/HOME DEPOT/LOWES descriptions→HOME_IMPROVEMENT and
ELECTRONICS/CLOTHING/PETS patterns→those leaves, Entertainment &
Recreation→ENTERTAINMENT except gym/fitness descriptions→PERSONAL_CARE_GYMS_AND_FITNESS
and STREAMING/GAMES/MOVIES patterns→those leaves,
Healthcare & Medical→MEDICAL_CARE (PHARMACY leaf on a pharmacy pattern),
Utilities & Services→RENT_AND_UTILITIES (PHONE leaf on a phone pattern),
Financial Services→LOAN_PAYMENTS on loan/mortgage words,
GENERAL_SERVICES_INSURANCE on insurance words, OTHER_SERVICES on tax
preparation words, GENERAL_SERVICES on other tax words, TRANSFER_OUT on
withdrawal, else DROP (bare bank/investment names carry no mappable key
and never reach the fixture), Income→INCOME, Government & Legal→GOVERNMENT_AND_NON_PROFIT
(TAXES_AND_GOVERNMENT_FEES leaf on an IRS/DMV pattern), and Charity &
Donations→GOVERNMENT_AND_NON_PROFIT_DONATIONS. Direction is label-derived
(Income inflow, all others outflow); currency rides along as-is.

The data is **never vendored**: the harness downloads the 1.6MB parquet at
eval time into `ml/eval/.cache/` (gitignored) and reuses it on later runs.

## What is real vs synthesized

| Element | Provenance |
| --- | --- |
| Descriptor strings, dataset labels | Real (dataset) |
| `[debit]`/`[credit]` marker | Dataset artifact; stripped by the Go harness, direction only |
| Occurrence dates (monthly series) | Synthesized: fixed base date `2023-01-15`, exact 30-day spacing, deterministic ±1-day wobble, fixed seed 7 |
| Amounts | Synthesized: plausible per-category bases (documented in `backend/cmd/testing/evalharness/main.go`), deterministic ±5% jitter inside detector tolerance |
| Provider alias table | Derived from the dataset's own merchant strings (first-token heuristic mirroring `NormalizedMerchantKey`); hit rate is reported so mismatch is visible |
| Bank-category metadata | Dataset label reused as the bank-category stand-in (drives source-income/source-rent hints; see the `signal_support` split) |

Reproducible: fixed seeds, no wall-clock dependence. Default run samples
≈5,000 rows (4,998 after stratified per-category rounding, seed 7);
`--full` processes all 68,000.

## How to run

From the repo root toolchain (Go; Python via `uv` with the `eval`
dependency group declaring `pyarrow` and `openpyxl`):

```bash
cd ml && uv run --group eval eval/harness.py --slice 5000
uv run --group eval eval/harness.py --full   # all 68k rows
uv run --group eval eval/harness.py \
  --source all --moneydata-path <path/to/laramee26openBankTransactionData.xlsx> \
  --mitul-path <path/to/transaction-categorization/default/train/0000.parquet> \
  --slice 5000 --export-seed /absolute/path/to/task-scratch/seed.sqlite3
```

`--source` selects `hf-v2` (default), `moneydata` (needs `--moneydata-path`),
`mitul` (needs `--mitul-path`, defaults to the path above), or `all`
(per-source reports plus a combined seed phase).

## Regenerate the canonical seed

Seed export (canonical recipe: per-source interleaved payment baseline
orders — mitul excluded, its single occurrences carry no recurrence signal —
followed by per-source interleaved category orders: HF, then MoneyData, then
mitul; fixed seeds) trains a kept store, then
writes a seed database containing ONLY the model row (warm weights,
counts, generation, revision) with events/checkpoints emptied. Export fails loudly unless every payment classifier kind
and every non-exempt category kind (groups and leaves) clears its coverage
minimum (50 emitted training events). The exempt kinds are documented in
`training.CATEGORY_COVERAGE_EXEMPT`: HOME_IMPROVEMENT and
GOVERNMENT_AND_NON_PROFIT have no HF label (the mitul arm warms them, so
they are model-decided on mitul evidence alone), and the gifts,
bikes-and-scooters, and interest-charged leaves emit fewer than 50
training events in the canonical sources. Exempt means weakly evidenced,
not cold: only gifts (1 event) and interest-charged (0) answer at
cold-start baseline; the other exempt kinds are model-decided on thin
evidence until production feedback strengthens them.
The harness also writes a probe set (`--seed-probe`)
covering payment, HF/MoneyData category, and mitul category requests (200
each) and verifies that a fresh load of
the seed evaluates the probe identically to the in-memory trained state. The canonical seed is versioned at `ml/seed.sqlite3` (see
`docs/eval-datasets.md` for provenance). Reproducibility covers weights,
counts, revision, and decisions; the `generation` UUID is preserved verbatim
and differs per export.

Run the full recipe from the repository root. It writes the export and probe
to a private task scratch directory outside the checkout, never directly over
the versioned seed.

```bash
repo=$PWD
scratch_root="$HOME/.local/share/opencode/scratch"
umask 077
mkdir -p "$scratch_root"
scratch=$(mktemp -d "$scratch_root/nwe-seed.XXXXXX")
cd ml
uv run --group eval \
  eval/harness.py --source all \
  --moneydata-path /absolute/path/to/laramee26openBankTransactionData.xlsx \
  --mitul-path /absolute/path/to/transaction-categorization/default/train/0000.parquet \
  --full --cache-dir "$scratch/evalboth" \
  --export-seed "$scratch/seed.sqlite3"
uv run python eval/seed_export.py verify \
  --seed "$scratch/seed.sqlite3" \
  --probe "$scratch/evalboth/seed-probe.json"
```

Review the combined seed summary and verification before replacing the
repository artifact. After explicit authorization, copy the verified export
deliberately from the same `ml/` working directory:

```bash
install -m 0600 "$scratch/seed.sqlite3" "$repo/ml/seed.sqlite3"
sha256sum "$repo/ml/seed.sqlite3"
```

Then update the seed hash and size in `eval/store/manifest.json` and any changed
provenance counts in `docs/eval-datasets.md`. Run `python3 eval/store/verify.py`
from `ml/` after those records match the copied seed. Standalone use remains
`python eval/seed_export.py export --src ... --dest ...` and
`python eval/seed_export.py verify --seed ... --probe ...`.

Stages: (1) download parquet, (2) sample + build fixture (rows + alias
table), (3) Go harness expands each descriptor into a monthly occurrence
series and runs `PaymentPatterns{}.Analyze` nil-resolver plus
`.WithProviders` with a `MapProviderResolver`, and emits one
`categorization.CategoryJudgmentRequests` set per descriptor for the
category arm, (4) Python scores deterministic output vs labels, trains
throwaway `PaymentModelStore` instances (`ML_MODEL_PATH` under `/tmp`),
(5) optionally exports a verified seed DB (`--export-seed`), and
(6) writes `ml/eval/.cache/report.json` plus a stdout summary. The harness
touches only `PaymentModelStore.state/evaluate/observe` (stable API).

## How to read the report

- `deterministic.<arm>.per_kind`: precision/recall/F1 per kind against
  dataset labels (pair-counted: one confusion pair per predicted kind, so
  an extra uncertain finding on an already-correct transaction costs
  precision); `accuracy` is the stricter exact-predicted-set match;
  `confusion` shows rent-vs-utility-vs-insurance cross-talk;
  `none_clean_rate` is the true-negative rate on labels with no classifier
  (Mortgage, Groceries, ...).
- `alias_hit_rate`: fraction of alias-covered (utility/insurance) provider-arm
  findings that gained a provider signal. Low values mean the alias keys
  missed and the descriptor-vs-provider comparison is void.
- `signal_support`: requests carrying descriptor/provider backing vs
  hint-only requests (every observed signal is `regular-cadence`,
  `source-income`, or `source-rent`). Hint-only requests move between
  supported and uncertain on policy changes with no descriptor evidence
  changing; a recall gap concentrated there is a hint-coverage story, not
  a model story.
- `strength` (per expected kind): finding counts split into detector-
  `strong` (supported on its own evidence) vs `moderate` (uncertain
  candidate). A support→candidate policy demotion shows up as a
  strong→moderate migration with recall unchanged.
- `learner.<arm>`: strict accuracy before/after training on the same
  requests (`uncertain` counts as wrong), lift, and per-event train/eval
  latency (median/p90) with peak RSS. `pre` is the
  cold-start baseline (decisive domain rules); small post-training volumes
  typically show a negative strict lift because the undertrained model
  hedges `uncertain` — watch `decisive_rate` recover as event volume grows
  rather than reading early negative lift as model damage.
- `category_deterministic`: cold-start keyword-policy baseline per
  category key (precision/recall/F1, confusion): only support-backed kinds
  predict; uncertain and missing predictions count as wrong wherever an
  expectation exists; `accuracy` is the stricter exact-predicted-set match;
  `none_clean_rate` is the true-negative rate on rows with no mapped
  category (MoneyData unmapped rows).
- `category_learner.<arm>`: strict accuracy before/after training on the
  same category requests (`confirm` the expected kind — a leaf row also
  confirms its group — `reject` other emitted kinds for the same
  transaction, with a group-only label neutral on that group's leaves),
  lift, and per-event latency. Small volumes show the same negative strict lift as the payment
  arms while the undertrained model hedges `uncertain`; watch
  `decisive_rate` recover as event volume grows.
- `seed`: always `null` in the persisted report; the combined export summary (path, revision, counts, `verification.identical`) is printed to stdout by `--export-seed`.

## Interpreting results

- **Provider arm >> descriptor arm on utility/insurance**: alias-catalog
  gap. Extend provider resolution rather than tuning the model.
- **Misses concentrated on short merchants** (e.g. `PG&E` normalizes to
  no grouping token): stream-identity limit in `NormalizedMerchantKey`, an
  unsuitable-workload boundary.
- **Recall misses with no request at all**: streams the detector never
  emitted never reach the learner; training only corrects emitted
  decisions, it cannot invent coverage.
