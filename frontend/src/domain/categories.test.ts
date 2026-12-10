import { expect, it } from "vitest";
import { TransactionCategoryBodyCategory } from "../api/generated/model/transactionCategoryBodyCategory.ts";
import { TransactionCategoryOutputBodyCategory } from "../api/generated/model/transactionCategoryOutputBodyCategory.ts";
import {
	categoryGroup,
	isAssignableCategory,
	transactionCategoryGroupDisplayOrder,
	transactionCategoryLabel,
	transactionCategoryLabels,
	transactionCategoryPickerOptions,
	transactionCategorySourceLabel,
	transactionCategorySourceOf,
	type AssignableCategory,
	type TransactionCategoryGroup,
} from "./categories.ts";

const generatedCategoryKeys = [
	...new Set(Object.values(TransactionCategoryOutputBodyCategory)),
].sort();
const generatedAssignableKeys = Object.values(TransactionCategoryBodyCategory)
	.filter((key): key is AssignableCategory => key !== null)
	.sort();

const expectedGroupDisplayOrder: TransactionCategoryGroup[] = [
	"FOOD_AND_DRINK",
	"TRANSPORTATION",
	"RENT_AND_UTILITIES",
	"GENERAL_MERCHANDISE",
	"GENERAL_SERVICES",
	"ENTERTAINMENT",
	"MEDICAL",
	"PERSONAL_CARE",
	"TRAVEL",
	"GOVERNMENT_AND_NON_PROFIT",
	"BANK_FEES",
	"LOAN_PAYMENTS",
	"HOME_IMPROVEMENT",
	"INCOME",
	"TRANSFER_IN",
	"TRANSFER_OUT",
];

it("labels every generated key in plain language and falls back to unknown keys", () => {
	expect(Object.keys(transactionCategoryLabels).sort()).toEqual(
		generatedCategoryKeys,
	);
	expect(transactionCategoryLabel("FOOD_AND_DRINK")).toBe("Food");
	expect(transactionCategoryLabel("MEDICAL")).toBe("Health");
	expect(transactionCategoryLabel("FOOD_AND_DRINK_GROCERIES")).toBe(
		"Groceries",
	);
	expect(transactionCategoryLabel("FOOD_AND_DRINK_DINING_OUT")).toBe(
		"Dining out",
	);
	expect(transactionCategoryLabel("TRANSPORTATION_GAS")).toBe("Gas");
	expect(transactionCategoryLabel("TRANSPORTATION_PARKING_AND_TOLLS")).toBe(
		"Parking & tolls",
	);
	expect(transactionCategoryLabel("RENT_AND_UTILITIES_HOUSING_BILLS")).toBe(
		"Housing bills",
	);
	expect(transactionCategoryLabel("BANK_FEES_CHARGES")).toBe("Fees");
	expect(transactionCategoryLabel("TRAVEL")).toBe("Travel");
	expect(transactionCategoryLabel("TRANSFER_IN_ACCOUNT_TRANSFER")).toBe(
		"Between your accounts",
	);
	expect(transactionCategoryLabel("TRANSFER_OUT_ACCOUNT_TRANSFER")).toBe(
		"Between your accounts",
	);
	expect(transactionCategoryLabel("TRANSFER_OUT_PAYMENTS_TO_PEOPLE")).toBe(
		"Payments to people",
	);
	expect(transactionCategoryLabel("TRANSFER_IN_FROM_PEOPLE")).toBe(
		"From people",
	);
	expect(transactionCategoryLabel("FUTURE_CATEGORY")).toBe("FUTURE_CATEGORY");
	expect(transactionCategoryLabel(null)).toBeNull();
});

it("resolves leaves and provisional group hints through their group", () => {
	expect(categoryGroup("FOOD_AND_DRINK_GROCERIES")).toBe("FOOD_AND_DRINK");
	expect(categoryGroup("FOOD_AND_DRINK_DINING_OUT")).toBe("FOOD_AND_DRINK");
	expect(categoryGroup("TRANSPORTATION_PUBLIC_TRANSIT")).toBe("TRANSPORTATION");
	expect(categoryGroup("TRANSPORTATION_GAS")).toBe("TRANSPORTATION");
	expect(categoryGroup("TRANSPORTATION_TAXIS_AND_RIDE_SHARES")).toBe(
		"TRANSPORTATION",
	);
	expect(categoryGroup("TRANSFER_IN_ACCOUNT_TRANSFER")).toBe("TRANSFER_IN");
	expect(categoryGroup("TRANSFER_OUT_PAYMENTS_TO_PEOPLE")).toBe("TRANSFER_OUT");
	expect(categoryGroup("FOOD_AND_DRINK")).toBe("FOOD_AND_DRINK");
	expect(categoryGroup("TRANSFER_IN")).toBe("TRANSFER_IN");
	expect(categoryGroup("INCOME")).toBe("INCOME");
	expect(categoryGroup("FUTURE_CATEGORY")).toBe("FUTURE_CATEGORY");
});

it("identifies only generated assignable keys, not broad groups or unknowns", () => {
	for (const key of generatedAssignableKeys) {
		expect(isAssignableCategory(key)).toBe(true);
	}
	for (const key of generatedCategoryKeys) {
		if (generatedAssignableKeys.includes(key as AssignableCategory)) continue;
		expect(isAssignableCategory(key)).toBe(false);
	}
	expect(isAssignableCategory("FOOD_AND_DRINK")).toBe(false);
	expect(isAssignableCategory("TRANSFER_IN")).toBe(false);
	expect(isAssignableCategory("TRANSFER_OUT")).toBe(false);
	expect(isAssignableCategory("INCOME")).toBe(true);
	expect(isAssignableCategory("LOAN_PAYMENTS")).toBe(true);
	expect(isAssignableCategory("HOME_IMPROVEMENT")).toBe(true);
	expect(isAssignableCategory("TRAVEL")).toBe(true);
	expect(isAssignableCategory("FUTURE_CATEGORY")).toBe(false);
	expect(isAssignableCategory(null)).toBe(false);
});

it("lists every group exactly once in spending-first display order", () => {
	expect(transactionCategoryGroupDisplayOrder).toEqual(
		expectedGroupDisplayOrder,
	);
	expect(new Set(transactionCategoryGroupDisplayOrder).size).toBe(
		transactionCategoryGroupDisplayOrder.length,
	);
	expect([...transactionCategoryGroupDisplayOrder].sort()).toEqual(
		[...expectedGroupDisplayOrder].sort(),
	);
});

it("offers every assignable key once, sectioned by group in display order with leaves in generated order", () => {
	const renderedKeys = transactionCategoryPickerOptions.flatMap((option) =>
		option.kind === "group"
			? option.options.map((leaf) => leaf.value)
			: [option.value],
	);

	expect(new Set(renderedKeys).size).toBe(renderedKeys.length);
	expect([...renderedKeys].sort()).toEqual(generatedAssignableKeys);
	expect(renderedKeys.every(isAssignableCategory)).toBe(true);
	expect(
		transactionCategoryPickerOptions.every((option) =>
			option.kind === "group"
				? option.options.every((leaf) => isAssignableCategory(leaf.value))
				: isAssignableCategory(option.value),
		),
	).toBe(true);
	expect(
		transactionCategoryPickerOptions.some((option) =>
			option.kind === "group"
				? generatedAssignableKeys.includes(option.key as AssignableCategory)
				: false,
		),
	).toBe(false);
	expect(
		transactionCategoryPickerOptions.map((option) =>
			option.kind === "group" ? option.key : option.value,
		),
	).toEqual(expectedGroupDisplayOrder);

	const generatedOrder = Object.values(TransactionCategoryBodyCategory).filter(
		(key): key is AssignableCategory => key !== null,
	);
	for (const option of transactionCategoryPickerOptions) {
		if (option.kind !== "group") continue;
		expect(option.options.map((leaf) => leaf.value)).toEqual(
			generatedOrder.filter((key) => categoryGroup(key) === option.key),
		);
	}
});

it("keeps display grouping order and section labels", () => {
	expect(
		transactionCategoryPickerOptions.map((option) => option.label),
	).toEqual([
		"Food",
		"Getting around",
		"Home",
		"Shopping",
		"Services",
		"Fun",
		"Health",
		"Personal care",
		"Travel",
		"Government & giving",
		"Fees",
		"Loan payments",
		"Home improvement",
		"Income",
		"Money in",
		"Money out",
	]);

	const food = transactionCategoryPickerOptions.find(
		(option) => option.kind === "group" && option.key === "FOOD_AND_DRINK",
	);
	expect(food).toMatchObject({
		kind: "group",
		key: "FOOD_AND_DRINK",
		label: "Food",
		options: [
			{ value: "FOOD_AND_DRINK_GROCERIES", label: "Groceries" },
			{ value: "FOOD_AND_DRINK_DINING_OUT", label: "Dining out" },
			{ value: "FOOD_AND_DRINK_COFFEE", label: "Coffee" },
			{ value: "FOOD_AND_DRINK_DELIVERY", label: "Delivery" },
		],
	});
});

it("names every assignment source and ignores unknown values", () => {
	expect(transactionCategorySourceOf("bank")).toBe("bank");
	expect(transactionCategorySourceOf("inferred")).toBe("inferred");
	expect(transactionCategorySourceOf("user")).toBe("user");
	expect(transactionCategorySourceOf("other")).toBeNull();
	expect(transactionCategorySourceLabel("bank")).toBe("From your bank");
	expect(transactionCategorySourceLabel("inferred")).toBe("Suggested");
	expect(transactionCategorySourceLabel("user")).toBe("Set by you");
	expect(transactionCategorySourceLabel(null)).toBe("Not categorized");
});
