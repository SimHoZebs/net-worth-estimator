"""Locked label-to-category mapping vectors, shared with the Go evalharness.

The tables below transcribe backend/cmd/testing/evalharness/main_test.go
(TestExpectedCategoryForLeaves and TestSplitMitulLeaves) so the Python
mapper is pinned in unit tests as well as by the scorer drift check.
"""
import sys
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))

from datasets import resolve_expected_category, resolve_expected_mitul

# (label, inflow, description, want) — mirrors TestExpectedCategoryForLeaves.
HF_CASES = [
    ("Groceries", False, "PUBLIX #1234", "FOOD_AND_DRINK_GROCERIES"),
    ("Restaurants", False, "LUIGI'S PIZZA", "FOOD_AND_DRINK_DINING_OUT"),
    ("Restaurants", False, "DOORDASH*PHO 99", "FOOD_AND_DRINK_DELIVERY"),
    ("Insurance", False, "TRAVELERS PREMIUM", "GENERAL_SERVICES_INSURANCE"),
    ("Rent", False, "GREYSTAR RENT PMT", "RENT_AND_UTILITIES_HOUSING_BILLS"),
    ("Utilities", False, "PG&E", "RENT_AND_UTILITIES_HOUSING_BILLS"),
    ("Utilities", False, "VERIZON WIRELESS", "RENT_AND_UTILITIES_PHONE"),
    ("Shopping", False, "WAL-MART #0006", "GENERAL_MERCHANDISE_GENERAL_SHOPPING"),
    ("Shopping", False, "BEST BUY 1234", "GENERAL_MERCHANDISE_ELECTRONICS"),
    ("Shopping", False, "AMERICAN EAGLE OUTFITTERS", "GENERAL_MERCHANDISE_CLOTHING_AND_ACCESSORIES"),
    ("Shopping", False, "PETCO 1234", "GENERAL_SERVICES_PETS"),
    ("Shopping", False, "ROVER.COM PET SVCS", "GENERAL_SERVICES_PETS"),
    ("Transportation", False, "SPEEDWAY 5864", "TRANSPORTATION_GAS"),
    ("Transportation", False, "LYFT *TRIP", "TRANSPORTATION_TAXIS_AND_RIDE_SHARES"),
    ("Transportation", False, "CALTRAIN", "TRANSPORTATION_PUBLIC_TRANSIT"),
    ("Transportation", False, "SP PLUS PARKING", "TRANSPORTATION_PARKING_AND_TOLLS"),
    ("Transportation", False, "JIFFY LUBE 137", "TRANSPORTATION_CAR_UPKEEP"),
    ("Transportation", False, "PREAUTHORIZED WITHDRAWAL", "TRANSPORTATION"),
    ("Entertainment", False, "FUBOTV", "ENTERTAINMENT_STREAMING"),
    ("Entertainment", False, "VALVE PURCHASE", "ENTERTAINMENT_GAMES_AND_HOBBIES"),
    ("Entertainment", False, "MINI GOLF", "ENTERTAINMENT"),
    ("Subscription", False, "APPLE TV+", "ENTERTAINMENT_STREAMING"),
    ("Subscription", False, "MONDAY.COM Subscription", "GENERAL_SERVICES_SOFTWARE_AND_SUBSCRIPTIONS"),
    ("Healthcare", False, "CVS", "MEDICAL_PHARMACY"),
    ("Healthcare", False, "CLEVELAND CLINIC MEDICAL", "MEDICAL_CARE"),
    ("Personal Care", False, "CRUNCH FITNESS", "PERSONAL_CARE_GYMS_AND_FITNESS"),
    ("Personal Care", False, "ULTA SALON.COM", "PERSONAL_CARE_HAIR_AND_BEAUTY"),
    ("Personal Care", False, "SEPHORA INC", "PERSONAL_CARE"),
    ("Fees", False, "INTEREST CHARGE", "BANK_FEES_INTEREST_CHARGED"),
    ("Fees", False, "ATM OPERATOR FEE", "BANK_FEES_CHARGES"),
    ("Transfer", False, "Zelle payment to DAVID LI", "TRANSFER_OUT_PAYMENTS_TO_PEOPLE"),
    ("Transfer", True, "Zelle payment from KAREN LEWIS", "TRANSFER_IN_FROM_PEOPLE"),
    ("Transfer", False, "MONTHLY INSTALLMENTS", "TRANSFER_OUT"),
    ("Transfer", True, "PAYPAL INST XFER", "TRANSFER_IN"),
    ("Education", False, "KHAN ACADEMY", "GENERAL_SERVICES"),
    ("Income", True, "PAYROLL", "INCOME"),
    ("Travel", False, "HILTON", "TRAVEL"),
    ("Mortgage", False, "MORTGAGE PAYMENT", "LOAN_PAYMENTS"),
]

# (label, description, want) — mirrors TestSplitMitulLeaves.
MITUL_CASES = [
    ("Food & Dining", "Taco Bell #1267", "FOOD_AND_DRINK_DINING_OUT"),
    ("Food & Dining", "Whole Foods Market", "FOOD_AND_DRINK_GROCERIES"),
    ("Food & Dining", "Starbucks", "FOOD_AND_DRINK_COFFEE"),
    ("Food & Dining", "Uber Eats", "FOOD_AND_DRINK_DELIVERY"),
    ("Food & Dining", "Local Bistro Name", "FOOD_AND_DRINK_DINING_OUT"),
    ("Transportation", "BP #3575", "TRANSPORTATION_GAS"),
    ("Transportation", "BART #4799", "TRANSPORTATION_PUBLIC_TRANSIT"),
    ("Transportation", "Greyhound", "TRANSPORTATION"),
    ("Shopping & Retail", "IKEA", "HOME_IMPROVEMENT"),
    ("Shopping & Retail", "Best Buy", "GENERAL_MERCHANDISE_ELECTRONICS"),
    ("Shopping & Retail", "Petco", "GENERAL_SERVICES_PETS"),
    ("Shopping & Retail", "Rover Dog Walking", "GENERAL_SERVICES_PETS"),
    ("Shopping & Retail", "Dollar General", "GENERAL_MERCHANDISE"),
    ("Entertainment & Recreation", "Planet Fitness", "PERSONAL_CARE_GYMS_AND_FITNESS"),
    ("Entertainment & Recreation", "Netflix", "ENTERTAINMENT_STREAMING"),
    ("Entertainment & Recreation", "Golf Course", "ENTERTAINMENT"),
    ("Healthcare & Medical", "Kroger Pharmacy", "MEDICAL_PHARMACY"),
    ("Healthcare & Medical", "Clinic", "MEDICAL_CARE"),
    ("Utilities & Services", "Verizon", "RENT_AND_UTILITIES_PHONE"),
    ("Utilities & Services", "Electric Company", "RENT_AND_UTILITIES"),
    ("Financial Services", "Insurance Branch", "GENERAL_SERVICES_INSURANCE"),
    ("Financial Services", "Tax Preparation", "GENERAL_SERVICES_OTHER_SERVICES"),
    ("Financial Services", "Home Mortgage Loan", "LOAN_PAYMENTS"),
    ("Government & Legal", "IRS Payment", "GOVERNMENT_AND_NON_PROFIT_TAXES_AND_GOVERNMENT_FEES"),
    ("Government & Legal", "Permit Office", "GOVERNMENT_AND_NON_PROFIT"),
    ("Charity & Donations", "Red Cross", "GOVERNMENT_AND_NON_PROFIT_DONATIONS"),
    ("Income", "Payroll", "INCOME"),
]


class TestResolveExpectedCategory(unittest.TestCase):
    def test_hf_moneydata_vectors(self):
        for label, inflow, description, want in HF_CASES:
            with self.subTest(label=label, description=description):
                direction = "inflow" if inflow else "outflow"
                got = resolve_expected_category(label, direction, description)
                self.assertEqual(got, want)


class TestResolveExpectedMitul(unittest.TestCase):
    def test_mitul_vectors(self):
        for label, description, want in MITUL_CASES:
            with self.subTest(label=label, description=description):
                self.assertEqual(resolve_expected_mitul(label, description), want)


if __name__ == "__main__":
    unittest.main()
