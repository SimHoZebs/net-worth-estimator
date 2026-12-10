"""Dataset constants, loaders, sampling, alias derivation, and the locked label-to-category mapping for the training harness."""

from __future__ import annotations

import random
import re
import shutil
import urllib.request
from collections import defaultdict
from pathlib import Path

PARQUET_NAME = "us-bank-txn-cats-v2.parquet"

PARQUET_URL = (
    "https://huggingface.co/datasets/DoDataThings/us-bank-transaction-categories-v2"
    "/resolve/refs%2Fconvert%2Fparquet/default/train/0000.parquet"
)

# Dataset label -> detector kind ID. Labels without a classifier are omitted,
# meaning the correct outcome is no finding at all.
EXPECTED_KIND = {
    "Income": "income",
    "Rent": "rent",
    "Utilities": "utility",
    "Insurance": "auto-insurance",
}

MAPPED_KINDS = sorted(set(EXPECTED_KIND.values()))

# Dataset label -> category key (locked; mirrors the Go evalharness table).
# Labels that already separate a leaf map to the leaf (Groceries, Restaurants,
# Insurance, Rent and Utilities to HOUSING_BILLS); mixed labels stay at their
# group unless resolve_expected_category separates a leaf by an unambiguous
# descriptor pattern. Transfer is direction-dependent (TRANSFER_IN on inflow,
# TRANSFER_OUT otherwise, with a people-transfer pattern resolving to leaves);
# labels without an entry carry no category expectation.
EXPECTED_CATEGORY = {
    "Income": "INCOME",
    "Rent": "RENT_AND_UTILITIES_HOUSING_BILLS",
    "Utilities": "RENT_AND_UTILITIES_HOUSING_BILLS",
    "Insurance": "GENERAL_SERVICES_INSURANCE",
    "Mortgage": "LOAN_PAYMENTS",
    "Transfer": None,
    "Groceries": "FOOD_AND_DRINK_GROCERIES",
    "Restaurants": "FOOD_AND_DRINK_DINING_OUT",
    "Shopping": "GENERAL_MERCHANDISE_GENERAL_SHOPPING",
    "Transportation": "TRANSPORTATION",
    "Entertainment": "ENTERTAINMENT",
    "Subscription": "ENTERTAINMENT",
    "Healthcare": "MEDICAL_CARE",
    "Travel": "TRAVEL",
    "Education": "GENERAL_SERVICES",
    "Personal Care": "PERSONAL_CARE",
    "Fees": "BANK_FEES_CHARGES",
}

# Leaf key -> group key (mirrors types.CategoryLeaves).
LEAF_TO_GROUP = {
    "FOOD_AND_DRINK_GROCERIES": "FOOD_AND_DRINK",
    "FOOD_AND_DRINK_DINING_OUT": "FOOD_AND_DRINK",
    "FOOD_AND_DRINK_COFFEE": "FOOD_AND_DRINK",
    "FOOD_AND_DRINK_DELIVERY": "FOOD_AND_DRINK",
    "TRANSPORTATION_PUBLIC_TRANSIT": "TRANSPORTATION",
    "TRANSPORTATION_GAS": "TRANSPORTATION",
    "TRANSPORTATION_PARKING_AND_TOLLS": "TRANSPORTATION",
    "TRANSPORTATION_TAXIS_AND_RIDE_SHARES": "TRANSPORTATION",
    "TRANSPORTATION_BIKES_AND_SCOOTERS": "TRANSPORTATION",
    "TRANSPORTATION_CAR_UPKEEP": "TRANSPORTATION",
    "RENT_AND_UTILITIES_HOUSING_BILLS": "RENT_AND_UTILITIES",
    "RENT_AND_UTILITIES_PHONE": "RENT_AND_UTILITIES",
    "GENERAL_MERCHANDISE_CLOTHING_AND_ACCESSORIES": "GENERAL_MERCHANDISE",
    "GENERAL_MERCHANDISE_ELECTRONICS": "GENERAL_MERCHANDISE",
    "GENERAL_MERCHANDISE_GIFTS": "GENERAL_MERCHANDISE",
    "GENERAL_MERCHANDISE_GENERAL_SHOPPING": "GENERAL_MERCHANDISE",
    "GENERAL_SERVICES_INSURANCE": "GENERAL_SERVICES",
    "GENERAL_SERVICES_SOFTWARE_AND_SUBSCRIPTIONS": "GENERAL_SERVICES",
    "GENERAL_SERVICES_PETS": "GENERAL_SERVICES",
    "GENERAL_SERVICES_OTHER_SERVICES": "GENERAL_SERVICES",
    "ENTERTAINMENT_STREAMING": "ENTERTAINMENT",
    "ENTERTAINMENT_MOVIES_AND_EVENTS": "ENTERTAINMENT",
    "ENTERTAINMENT_GAMES_AND_HOBBIES": "ENTERTAINMENT",
    "MEDICAL_PHARMACY": "MEDICAL",
    "MEDICAL_CARE": "MEDICAL",
    "PERSONAL_CARE_GYMS_AND_FITNESS": "PERSONAL_CARE",
    "PERSONAL_CARE_HAIR_AND_BEAUTY": "PERSONAL_CARE",
    "BANK_FEES_INTEREST_CHARGED": "BANK_FEES",
    "BANK_FEES_CHARGES": "BANK_FEES",
    "GOVERNMENT_AND_NON_PROFIT_TAXES_AND_GOVERNMENT_FEES": "GOVERNMENT_AND_NON_PROFIT",
    "GOVERNMENT_AND_NON_PROFIT_DONATIONS": "GOVERNMENT_AND_NON_PROFIT",
    "TRANSFER_OUT_ACCOUNT_TRANSFER": "TRANSFER_OUT",
    "TRANSFER_OUT_PAYMENTS_TO_PEOPLE": "TRANSFER_OUT",
    "TRANSFER_IN_ACCOUNT_TRANSFER": "TRANSFER_IN",
    "TRANSFER_IN_FROM_PEOPLE": "TRANSFER_IN",
}

# Every category kind (groups then leaves, mirroring types.AllCategoryKeys):
# the scoring kinds and the seed coverage gate list. HOME_IMPROVEMENT and
# GOVERNMENT_AND_NON_PROFIT stay exempt from the coverage gate by policy
# (see training.CATEGORY_COVERAGE_EXEMPT); no HF label maps to them.
CATEGORY_KINDS = [
    "INCOME", "TRANSFER_IN", "TRANSFER_OUT", "LOAN_PAYMENTS", "BANK_FEES",
    "ENTERTAINMENT", "FOOD_AND_DRINK", "GENERAL_MERCHANDISE",
    "HOME_IMPROVEMENT", "MEDICAL", "PERSONAL_CARE", "GENERAL_SERVICES",
    "GOVERNMENT_AND_NON_PROFIT", "TRANSPORTATION", "TRAVEL",
    "RENT_AND_UTILITIES",
    "TRANSFER_IN_ACCOUNT_TRANSFER", "TRANSFER_IN_FROM_PEOPLE",
    "TRANSFER_OUT_ACCOUNT_TRANSFER", "TRANSFER_OUT_PAYMENTS_TO_PEOPLE",
    "BANK_FEES_INTEREST_CHARGED", "BANK_FEES_CHARGES",
    "ENTERTAINMENT_STREAMING", "ENTERTAINMENT_MOVIES_AND_EVENTS",
    "ENTERTAINMENT_GAMES_AND_HOBBIES",
    "FOOD_AND_DRINK_GROCERIES", "FOOD_AND_DRINK_DINING_OUT",
    "FOOD_AND_DRINK_COFFEE", "FOOD_AND_DRINK_DELIVERY",
    "GENERAL_MERCHANDISE_CLOTHING_AND_ACCESSORIES",
    "GENERAL_MERCHANDISE_ELECTRONICS", "GENERAL_MERCHANDISE_GIFTS",
    "GENERAL_MERCHANDISE_GENERAL_SHOPPING",
    "MEDICAL_PHARMACY", "MEDICAL_CARE",
    "PERSONAL_CARE_GYMS_AND_FITNESS", "PERSONAL_CARE_HAIR_AND_BEAUTY",
    "GENERAL_SERVICES_INSURANCE",
    "GENERAL_SERVICES_SOFTWARE_AND_SUBSCRIPTIONS", "GENERAL_SERVICES_PETS",
    "GENERAL_SERVICES_OTHER_SERVICES",
    "GOVERNMENT_AND_NON_PROFIT_TAXES_AND_GOVERNMENT_FEES",
    "GOVERNMENT_AND_NON_PROFIT_DONATIONS",
    "TRANSPORTATION_PUBLIC_TRANSIT", "TRANSPORTATION_GAS",
    "TRANSPORTATION_PARKING_AND_TOLLS",
    "TRANSPORTATION_TAXIS_AND_RIDE_SHARES",
    "TRANSPORTATION_BIKES_AND_SCOOTERS", "TRANSPORTATION_CAR_UPKEEP",
    "RENT_AND_UTILITIES_HOUSING_BILLS", "RENT_AND_UTILITIES_PHONE",
]

# Descriptor patterns separating leaves inside mixed public labels. Each
# pattern is mirrored in the Go evalharness; a mismatch raises in scoring.
# Patterns name unambiguous brands or words only: rows matching nothing
# stay at the label's group (or its label-mapped leaf where the label
# itself separates).
DELIVERY_RE = re.compile(r"UBER EATS|DOORDASH|GRUBHUB|POSTMATES", re.IGNORECASE)
GROCERIES_RE = re.compile(
    r"WHOLE FOODS|WHOLEFDS|TRADER JOE|\bSAFEWAY\b|KROGER|ALDI|H MART|"
    r"PUBLIX|\bQFC\b|COSTCO|SUPERMARKET|GROCERY|GROCERIES", re.IGNORECASE)
COFFEE_RE = re.compile(r"\b(COFFEE|STARBUCKS)\b|CAFE|CAFFE|ESPRESSO|MATCHA", re.IGNORECASE)
DINING_RE = re.compile(
    r"RESTAURANT|MCDONALD|KFC|BURGER|TACO|PIZZA|CHICKEN|DOMINO|CHIPOTLE|"
    r"SUBWAY|STEAKHOUSE|BISTRO|\bDELI\b|NOODLE|SUSHI|RAMEN", re.IGNORECASE)
PARKING_RE = re.compile(r"\b(PARKING|TOLL)\b|GOODTOGO|GOOD TO GO|SP PLUS", re.IGNORECASE)
BIKES_RE = re.compile(r"\b(LIME|VANMOOF|BIKE|BIKES|SCOOTER|BICYCLE)\b", re.IGNORECASE)
GAS_RE = re.compile(
    r"\b(SHELL|CHEVRON|EXXON|MOBIL|SPEEDWAY|ARCO|VALERO|MURPHY|PETROLEUM|FUEL)\b|"
    r"PHILLIPS 66|\bBP\b|GAS STATION|SAFEWAY FUEL", re.IGNORECASE)
RIDESHARE_RE = re.compile(r"\b(LYFT|UBER|TAXI)\b", re.IGNORECASE)
CAR_UPKEEP_RE = re.compile(
    r"CAR WASH|AUTO REPAIR|OIL CHANGE|JIFFY LUBE|ADVANCE AUTO", re.IGNORECASE)
TRANSIT_RE = re.compile(
    r"\b(TRANSIT|CALTRAIN|BART|MARTA|DART|MTA|METRO|FERRY)\b|ORC\*", re.IGNORECASE)
STREAMING_RE = re.compile(
    r"\b(NETFLIX|SPOTIFY|HULU|DISNEY|ROKU|FUBOTV|PEACOCK)\b|PRIME VIDEO|APPLE TV",
    re.IGNORECASE)
GAMES_RE = re.compile(r"STEAM|PLAYSTATION|XBOX|NINTENDO|VALVE", re.IGNORECASE)
MOVIES_RE = re.compile(
    r"\b(CINEMA|THEATER|THEATRE|AMC|REGAL|TICKETMASTER|CINEMARK|SHOWBOX)\b",
    re.IGNORECASE)
PHONE_RE = re.compile(r"VERIZON|AT&T|T-MOBILE|TMOBILE", re.IGNORECASE)
PHARMACY_RE = re.compile(r"\b(PHARMACY|CVS|WALGREENS)\b|RITE AID", re.IGNORECASE)
ELECTRONICS_RE = re.compile(r"BEST BUY|ELECTRONICS|\bCAMERA\b", re.IGNORECASE)
CLOTHING_RE = re.compile(
    r"CLOTHING|UNIQLO|TJMAXX|TJ MAXX|AMERICAN EAGLE|APPAREL", re.IGNORECASE)
PETS_RE = re.compile(
    r"\b(ROVER|PETCO|PETSMART|PETPEOPLE)\b|PET SUPPLIES|URBAN ANIMAL", re.IGNORECASE)
GYM_RE = re.compile(r"\b(GYM|FITNESS|EQUINOX|CROSSFIT)\b", re.IGNORECASE)
HAIR_RE = re.compile(r"\b(SALON|BARBER|SPA)\b|ULTA|SALLY BEAUTY", re.IGNORECASE)
INTEREST_CHARGE_RE = re.compile(r"INTEREST CHARGE", re.IGNORECASE)
PEOPLE_TRANSFER_RE = re.compile(r"\b(ZELLE|VENMO)\b", re.IGNORECASE)


def _transport_leaf(description: str) -> str:
    """Leaf separated by descriptor pattern inside a Transportation label."""
    if PARKING_RE.search(description):
        return "TRANSPORTATION_PARKING_AND_TOLLS"
    if BIKES_RE.search(description):
        return "TRANSPORTATION_BIKES_AND_SCOOTERS"
    if GAS_RE.search(description):
        return "TRANSPORTATION_GAS"
    if RIDESHARE_RE.search(description) and "UBER EATS" not in description.upper():
        return "TRANSPORTATION_TAXIS_AND_RIDE_SHARES"
    if CAR_UPKEEP_RE.search(description):
        return "TRANSPORTATION_CAR_UPKEEP"
    if TRANSIT_RE.search(description):
        return "TRANSPORTATION_PUBLIC_TRANSIT"
    return "TRANSPORTATION"

# Locked mitul label-to-category mapping (mirrors the Go evalharness table).
# Shopping & Retail rows matching the home-improvement pattern map to
# HOME_IMPROVEMENT; Entertainment & Recreation rows matching the gym pattern
# map to the gyms leaf; Financial Services splits by key words (loan,
# insurance, tax preparation, tax, withdrawal) and every other Financial
# Services row DROPs (bare bank/investment names carry no mappable key).
# Mixed labels otherwise stay at their group unless a shared descriptor
# pattern separates a leaf. "Income" and "Transportation" collide with HF
# labels but map identically, so the scorer routes by label membership
# without ambiguity.
MITUL_HOME_RE = re.compile(r"\b(IKEA|HOME DEPOT|LOWES)\b", re.IGNORECASE)

MITUL_GYM_RE = re.compile(r"\b(GYM|FITNESS|PLANET FITNESS)\b", re.IGNORECASE)

MITUL_LOAN_RE = re.compile(r"\b(LOAN|MORTGAGE)\b", re.IGNORECASE)

MITUL_INS_RE = re.compile(r"\b(INSURANCE|TAX)\b", re.IGNORECASE)

MITUL_WD_RE = re.compile(r"WITHDRAWAL", re.IGNORECASE)

MITUL_INSURANCE_RE = re.compile(r"\b(INSURANCE|INS)\b", re.IGNORECASE)

MITUL_TAX_PREP_RE = re.compile(r"TAX PREP", re.IGNORECASE)

MITUL_GOV_TAX_RE = re.compile(r"\b(IRS|DMV)\b", re.IGNORECASE)

MITUL_LABELS = {
    "Food & Dining", "Transportation", "Shopping & Retail",
    "Entertainment & Recreation", "Healthcare & Medical",
    "Utilities & Services", "Financial Services", "Income",
    "Government & Legal", "Charity & Donations",
}

MITUL_PER_KEY = 4000


def resolve_expected_mitul(label: str, description: str) -> str:
    """Locked mitul label-to-category mapping; "" means DROP or unknown.

    Mixed labels stay at their group unless an unambiguous descriptor
    pattern separates a leaf (the same patterns as the HF mapper).
    """
    if label == "Food & Dining":
        if DELIVERY_RE.search(description):
            return "FOOD_AND_DRINK_DELIVERY"
        if GROCERIES_RE.search(description):
            return "FOOD_AND_DRINK_GROCERIES"
        if COFFEE_RE.search(description):
            return "FOOD_AND_DRINK_COFFEE"
        if DINING_RE.search(description):
            return "FOOD_AND_DRINK_DINING_OUT"
        return "FOOD_AND_DRINK"
    if label == "Transportation":
        return _transport_leaf(description)
    if label == "Shopping & Retail":
        if MITUL_HOME_RE.search(description):
            return "HOME_IMPROVEMENT"
        if ELECTRONICS_RE.search(description):
            return "GENERAL_MERCHANDISE_ELECTRONICS"
        if CLOTHING_RE.search(description):
            return "GENERAL_MERCHANDISE_CLOTHING_AND_ACCESSORIES"
        if PETS_RE.search(description):
            return "GENERAL_SERVICES_PETS"
        return "GENERAL_MERCHANDISE"
    if label == "Entertainment & Recreation":
        if MITUL_GYM_RE.search(description):
            return "PERSONAL_CARE_GYMS_AND_FITNESS"
        if STREAMING_RE.search(description):
            return "ENTERTAINMENT_STREAMING"
        if GAMES_RE.search(description):
            return "ENTERTAINMENT_GAMES_AND_HOBBIES"
        if MOVIES_RE.search(description):
            return "ENTERTAINMENT_MOVIES_AND_EVENTS"
        return "ENTERTAINMENT"
    if label == "Healthcare & Medical":
        if PHARMACY_RE.search(description):
            return "MEDICAL_PHARMACY"
        return "MEDICAL_CARE"
    if label == "Utilities & Services":
        if PHONE_RE.search(description):
            return "RENT_AND_UTILITIES_PHONE"
        return "RENT_AND_UTILITIES"
    if label == "Financial Services":
        if MITUL_LOAN_RE.search(description):
            return "LOAN_PAYMENTS"
        if MITUL_INSURANCE_RE.search(description):
            return "GENERAL_SERVICES_INSURANCE"
        if MITUL_TAX_PREP_RE.search(description):
            return "GENERAL_SERVICES_OTHER_SERVICES"
        if MITUL_INS_RE.search(description):
            return "GENERAL_SERVICES"
        if MITUL_WD_RE.search(description):
            return "TRANSFER_OUT"
        return ""
    if label == "Income":
        return "INCOME"
    if label == "Government & Legal":
        if MITUL_GOV_TAX_RE.search(description):
            return "GOVERNMENT_AND_NON_PROFIT_TAXES_AND_GOVERNMENT_FEES"
        return "GOVERNMENT_AND_NON_PROFIT"
    if label == "Charity & Donations":
        return "GOVERNMENT_AND_NON_PROFIT_DONATIONS"
    return ""


def resolve_expected_category(
    label: str, direction: str, description: str = ""
) -> str:
    """Locked label-to-category mapping; Transfer follows the row direction.

    Mixed labels stay at their group unless an unambiguous descriptor
    pattern separates a leaf. Mirrors the Go evalharness exactly.
    """
    inflow = direction == "inflow"
    if label == "Transfer":
        if PEOPLE_TRANSFER_RE.search(description):
            return (
                "TRANSFER_IN_FROM_PEOPLE" if inflow
                else "TRANSFER_OUT_PAYMENTS_TO_PEOPLE"
            )
        return "TRANSFER_IN" if inflow else "TRANSFER_OUT"
    if label == "Restaurants" and DELIVERY_RE.search(description):
        return "FOOD_AND_DRINK_DELIVERY"
    if label == "Utilities" and PHONE_RE.search(description):
        return "RENT_AND_UTILITIES_PHONE"
    if label == "Shopping":
        if ELECTRONICS_RE.search(description):
            return "GENERAL_MERCHANDISE_ELECTRONICS"
        if CLOTHING_RE.search(description):
            return "GENERAL_MERCHANDISE_CLOTHING_AND_ACCESSORIES"
        if PETS_RE.search(description):
            return "GENERAL_SERVICES_PETS"
        return "GENERAL_MERCHANDISE_GENERAL_SHOPPING"
    if label == "Transportation":
        return _transport_leaf(description)
    if label == "Entertainment":
        if STREAMING_RE.search(description):
            return "ENTERTAINMENT_STREAMING"
        if GAMES_RE.search(description):
            return "ENTERTAINMENT_GAMES_AND_HOBBIES"
        if MOVIES_RE.search(description):
            return "ENTERTAINMENT_MOVIES_AND_EVENTS"
        return "ENTERTAINMENT"
    if label == "Subscription":
        if STREAMING_RE.search(description):
            return "ENTERTAINMENT_STREAMING"
        return "GENERAL_SERVICES_SOFTWARE_AND_SUBSCRIPTIONS"
    if label == "Healthcare":
        if PHARMACY_RE.search(description):
            return "MEDICAL_PHARMACY"
        return "MEDICAL_CARE"
    if label == "Personal Care":
        if GYM_RE.search(description):
            return "PERSONAL_CARE_GYMS_AND_FITNESS"
        if HAIR_RE.search(description):
            return "PERSONAL_CARE_HAIR_AND_BEAUTY"
        return "PERSONAL_CARE"
    if label == "Fees":
        if INTEREST_CHARGE_RE.search(description):
            return "BANK_FEES_INTEREST_CHARGED"
        return "BANK_FEES_CHARGES"
    return EXPECTED_CATEGORY.get(label, "")

# Alias derivation: dataset categories whose merchants resolve to a provider
# signal through the real MapProviderResolver seam.
ALIAS_SIGNAL = {
    "Utilities": "utility-provider",
    "Insurance": "insurance-provider",
}

BASE_DATE = "2023-01-15"

SEED = 7

# paymentStreamText/paymentReferenceToken/NormalizedMerchantKey reduce a description to
# the first surviving token, so the alias key for a fixture row is the first
# token of length >= 3 that is not all digits, a reference token, or "dept".
# This mirrors backend/internal/domain/merchant_key.go closely enough for exact
# MapProviderResolver keys; the harness reports the alias hit rate so any
# mismatch is visible instead of silent.
REFERENCE_TOKEN = re.compile(r"^(?:[a-z]{0,4}[0-9x]{4,}|[a-f0-9]{12,64})$")


def merchant_token(raw_description: str) -> str:
    text = raw_description
    for prefix in ("[debit]", "[credit]"):
        if text.startswith(prefix):
            text = text[len(prefix):]
            break
    # Trailing bank references never affect the first token; the domain-suffix
    # rule (brilliant.org -> brilliant) only splits tokens, which the generic
    # cleanup below already does.
    cleaned = re.sub(r"[^a-z0-9]", " ", text.lower())
    for token in cleaned.split():
        if len(token) < 3 or token.isdigit():
            continue
        if token == "dept" or REFERENCE_TOKEN.match(token):
            continue
        return token
    return ""


def download_parquet(cache: Path, url: str) -> Path:
    dest = cache / PARQUET_NAME
    if dest.exists():
        return dest
    cache.mkdir(parents=True, exist_ok=True)
    tmp = dest.with_suffix(".part")
    with urllib.request.urlopen(url) as response, open(tmp, "wb") as out:
        shutil.copyfileobj(response, out)
    tmp.rename(dest)
    return dest


def load_rows(parquet_path: Path) -> list[dict]:
    import pyarrow.parquet as pq

    table = pq.read_table(parquet_path, columns=["description", "category"])
    return [
        {"description": r["description"], "category": r["category"]}
        for r in table.to_pylist()
    ]


def sample_rows(rows: list[dict], count: int, seed: int) -> list[dict]:
    if count <= 0 or count >= len(rows):
        return list(rows)
    rng = random.Random(seed)
    by_category: dict[str, list[dict]] = defaultdict(list)
    for row in rows:
        by_category[row["category"]].append(row)
    per_cat = max(1, count // len(by_category))
    sampled: list[dict] = []
    for category in sorted(by_category):
        pool = by_category[category]
        rng.shuffle(pool)
        sampled.extend(pool[:per_cat])
    rng.shuffle(sampled)
    return sampled[:count]


def build_aliases(rows: list[dict]) -> list[dict]:
    aliases: dict[str, str] = {}
    for row in rows:
        signal = ALIAS_SIGNAL.get(row["category"])
        if not signal:
            continue
        token = merchant_token(row["description"])
        if token and token not in aliases:
            aliases[token] = signal
    return [{"match": m, "signal": s} for m, s in sorted(aliases.items())]


def load_moneydata(xlsx_path: Path) -> list[dict]:
    """MoneyData (Laramee, CC BY 4.0) rows mapped onto fixture schema.

    Real UK bank descriptions, real direction from the debit/credit
    columns; occurrence timing and amounts are still synthesized by the
    Go harness (documented limitation — this arm tests descriptor and
    label generalization, not timelines). Category is the mapped expected
    label so the Go expectedKinds and alias derivation work unchanged;
    mapped values are inert to source-category signals.
    """
    try:
        import openpyxl
    except ImportError as exc:
        raise SystemExit(
            "moneydata source needs openpyxl: uv run --group eval ..."
        ) from exc
    wb = openpyxl.load_workbook(xlsx_path, read_only=True, data_only=True)
    ws = wb["Anonymized Original with Catego"]
    header = [c.value for c in next(ws.rows)]
    col = {name: i for i, name in enumerate(header)}
    hints = [
        (("WATER", "ENERGY", "GAS", "VIRGIN MEDIA", "TALKTALK", "COUNC",
          "C.TAX", "TV LICENCE"), "Utilities"),
        (("LV LIFE", "ASSURANT", "ZURICH", "AVIVA", "LVFS"), "Insurance"),
        (("PRINCIPALITY", "NATWEST", "SANTANDER", "MORTGAGE",
          "DEZREZ"), "Mortgage"),
        (("PETER ALAN",), "Rent"),
        (("SWANSEA UNI", "UNIV OF NOTTINGHAM",
          "SWANSEA UNIVERSITY"), "Income"),
    ]
    rows = []
    for record in ws.iter_rows(min_row=2, values_only=True):
        raw_desc = record[col["Transaction Description"]]
        if raw_desc is None or (isinstance(raw_desc, float) and raw_desc != raw_desc):
            continue
        desc = str(raw_desc).strip()
        if not desc:
            continue
        debit = record[col["Debit Amount"]]
        credit = record[col["Credit Amount"]]
        if debit not in (None, ""):
            prefix = "[debit]"
        elif credit not in (None, ""):
            prefix = "[credit]"
        else:
            continue
        upper = desc.upper()
        label = ""
        for substrings, mapped in hints:
            if any(s in upper for s in substrings):
                label = mapped
                break
        rows.append({"description": f"{prefix} {desc}", "category": label})
    return rows

MONEYDATASET_ID = "Laramee MoneyData (Mendeley dnxtg6n4rv, CC BY 4.0)"


def load_mitul(parquet_path: Path, per_key: int = MITUL_PER_KEY,
                seed: int = SEED) -> list[dict]:
    """Mitul transaction-categorization rows mapped onto fixture schema.

    Clean merchant-name descriptions (no bank-statement noise, no direction
    markers, no amounts); the Go harness derives direction from the label
    (Income inflow, all others outflow) and drops Financial Services rows
    with no mappable key. Sampling is per mapped key over UNIQUE
    descriptions (per_key per key, fewer only when a key exhausts uniques),
    fixed seed, keys in sorted order. Currency rides along as-is.
    """
    import pyarrow.parquet as pq

    table = pq.read_table(
        parquet_path,
        columns=["transaction_description", "category", "currency"],
    )
    pool: dict[str, dict[str, tuple[str, str]]] = defaultdict(dict)
    for record in table.to_pylist():
        desc = (record["transaction_description"] or "").strip()
        if not desc:
            continue
        key = resolve_expected_mitul(record["category"], desc)
        if not key:
            continue
        if desc not in pool[key]:
            pool[key][desc] = (
                record["category"], record["currency"] or "USD",
            )
    rng = random.Random(seed)
    rows = []
    for key in sorted(pool):
        descs = sorted(pool[key])
        rng.shuffle(descs)
        for desc in descs[:per_key]:
            label, currency = pool[key][desc]
            rows.append({
                "description": desc,
                "category": label,
                "currency": currency,
            })
    return rows
