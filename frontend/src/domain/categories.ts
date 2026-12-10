import type { TransactionCategoryBodyCategory as TransactionCategoryBodyCategoryKey } from "../api/generated/model/transactionCategoryBodyCategory.ts";
import { TransactionCategoryBodyCategory } from "../api/generated/model/transactionCategoryBodyCategory.ts";
import type { TransactionCategoryOutputBodyCategory as TransactionCategoryOutputBodyCategoryKey } from "../api/generated/model/transactionCategoryOutputBodyCategory.ts";
import { TransactionCategoryOutputBodyCategory } from "../api/generated/model/transactionCategoryOutputBodyCategory.ts";

/**
 * Category keys and which keys are assignable come from the generated contract.
 * This map owns display copy for every key; Record exhaustiveness makes a
 * missing label for a new generated key a compile error. Broad groups are
 * sections; only assignable keys can be saved.
 */
export type TransactionCategory = TransactionCategoryOutputBodyCategoryKey;
export type AssignableCategory =
	NonNullable<TransactionCategoryBodyCategoryKey>;
export type TransactionCategorySource = "bank" | "inferred" | "user";

type GroupWithLeaves = Exclude<TransactionCategory, AssignableCategory>;
type LeafCategory = Extract<AssignableCategory, `${GroupWithLeaves}_${string}`>;
type LeaflessCategory = Exclude<AssignableCategory, LeafCategory>;
export type TransactionCategoryGroup = GroupWithLeaves | LeaflessCategory;

export const transactionCategoryLabels: Record<TransactionCategory, string> = {
	INCOME: "Income",
	TRANSFER_IN: "Money in",
	TRANSFER_OUT: "Money out",
	LOAN_PAYMENTS: "Loan payments",
	BANK_FEES: "Fees",
	ENTERTAINMENT: "Fun",
	FOOD_AND_DRINK: "Food",
	GENERAL_MERCHANDISE: "Shopping",
	HOME_IMPROVEMENT: "Home improvement",
	MEDICAL: "Health",
	PERSONAL_CARE: "Personal care",
	GENERAL_SERVICES: "Services",
	GOVERNMENT_AND_NON_PROFIT: "Government & giving",
	TRANSPORTATION: "Getting around",
	TRAVEL: "Travel",
	RENT_AND_UTILITIES: "Home",
	TRANSFER_IN_ACCOUNT_TRANSFER: "Between your accounts",
	TRANSFER_IN_FROM_PEOPLE: "From people",
	TRANSFER_OUT_ACCOUNT_TRANSFER: "Between your accounts",
	TRANSFER_OUT_PAYMENTS_TO_PEOPLE: "Payments to people",
	BANK_FEES_INTEREST_CHARGED: "Interest charged",
	BANK_FEES_CHARGES: "Fees",
	ENTERTAINMENT_STREAMING: "Streaming",
	ENTERTAINMENT_MOVIES_AND_EVENTS: "Movies & events",
	ENTERTAINMENT_GAMES_AND_HOBBIES: "Games & hobbies",
	FOOD_AND_DRINK_GROCERIES: "Groceries",
	FOOD_AND_DRINK_DINING_OUT: "Dining out",
	FOOD_AND_DRINK_COFFEE: "Coffee",
	FOOD_AND_DRINK_DELIVERY: "Delivery",
	GENERAL_MERCHANDISE_CLOTHING_AND_ACCESSORIES: "Clothing & accessories",
	GENERAL_MERCHANDISE_ELECTRONICS: "Electronics",
	GENERAL_MERCHANDISE_GIFTS: "Gifts",
	GENERAL_MERCHANDISE_GENERAL_SHOPPING: "General shopping",
	MEDICAL_PHARMACY: "Pharmacy",
	MEDICAL_CARE: "Care",
	PERSONAL_CARE_GYMS_AND_FITNESS: "Gyms & fitness",
	PERSONAL_CARE_HAIR_AND_BEAUTY: "Hair & beauty",
	GENERAL_SERVICES_INSURANCE: "Insurance",
	GENERAL_SERVICES_SOFTWARE_AND_SUBSCRIPTIONS: "Software & subscriptions",
	GENERAL_SERVICES_PETS: "Pets",
	GENERAL_SERVICES_OTHER_SERVICES: "Other services",
	GOVERNMENT_AND_NON_PROFIT_TAXES_AND_GOVERNMENT_FEES:
		"Taxes & government fees",
	GOVERNMENT_AND_NON_PROFIT_DONATIONS: "Donations",
	TRANSPORTATION_PUBLIC_TRANSIT: "Public transit",
	TRANSPORTATION_GAS: "Gas",
	TRANSPORTATION_PARKING_AND_TOLLS: "Parking & tolls",
	TRANSPORTATION_TAXIS_AND_RIDE_SHARES: "Taxis & ride shares",
	TRANSPORTATION_BIKES_AND_SCOOTERS: "Bikes & scooters",
	TRANSPORTATION_CAR_UPKEEP: "Car upkeep",
	RENT_AND_UTILITIES_HOUSING_BILLS: "Housing bills",
	RENT_AND_UTILITIES_PHONE: "Phone",
};

export interface TransactionCategoryLeafOption {
	value: AssignableCategory;
	label: string;
}

export interface TransactionCategoryPickerGroup {
	kind: "group";
	key: TransactionCategoryGroup;
	label: string;
	options: TransactionCategoryLeafOption[];
}

export interface TransactionCategoryPickerItem {
	kind: "item";
	value: AssignableCategory;
	label: string;
}

export type TransactionCategoryPickerOption =
	| TransactionCategoryPickerGroup
	| TransactionCategoryPickerItem;

type HasNoDuplicateGroupKeys<T extends readonly unknown[]> =
	T extends readonly [infer Head, ...infer Tail]
		? Head extends Tail[number]
			? false
			: HasNoDuplicateGroupKeys<Tail>
		: true;

/** A group order is accepted only when it lists every group and repeats none. */
type ExactlyOnceGroupOrder<T extends readonly TransactionCategoryGroup[]> =
	Exclude<TransactionCategoryGroup, T[number]> extends never
		? HasNoDuplicateGroupKeys<T> extends true
			? T
			: "duplicate group key"
		: "missing group key";

function defineGroupDisplayOrder<
	const T extends readonly TransactionCategoryGroup[],
>(order: T & ExactlyOnceGroupOrder<T>): T {
	return order;
}

/**
 * Frontend-only group order for the picker: spending groups first, income and
 * transfers last. The generated contract order is unchanged, so backend
 * tie-breaks and leaf order inside a group stay as generated.
 */
export const transactionCategoryGroupDisplayOrder = defineGroupDisplayOrder([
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
] as const);

const groupDisplayRank = new Map<TransactionCategoryGroup, number>(
	transactionCategoryGroupDisplayOrder.map((key, index) => [key, index]),
);

const generatedCategoryKeys: TransactionCategory[] = [
	...new Set(Object.values(TransactionCategoryOutputBodyCategory)),
];
const generatedAssignableKeys: AssignableCategory[] = Object.values(
	TransactionCategoryBodyCategory,
).filter((key): key is AssignableCategory => key !== null);
const assignableCategoryKeys = new Set<string>(generatedAssignableKeys);

/** Leaves are prefixed by their group; derive the server's leaf-to-group map
 * from the generated full key set instead of maintaining a second taxonomy. */
const leafGroups = new Map<TransactionCategory, TransactionCategory>();
for (const key of generatedCategoryKeys) {
	const group = generatedCategoryKeys.find((candidate) =>
		key.startsWith(`${candidate}_`),
	);
	if (group !== undefined) leafGroups.set(key, group);
}

function buildPickerOptions(): TransactionCategoryPickerOption[] {
	const output: TransactionCategoryPickerOption[] = [];
	for (const key of generatedAssignableKeys) {
		const group = leafGroups.get(key as TransactionCategory);
		if (group === undefined) {
			output.push({
				kind: "item",
				value: key,
				label: transactionCategoryLabels[key as TransactionCategory],
			});
			continue;
		}
		let section = output.find(
			(option): option is TransactionCategoryPickerGroup =>
				option.kind === "group" && option.key === group,
		);
		if (section === undefined) {
			section = {
				kind: "group",
				key: group as TransactionCategoryGroup,
				label: transactionCategoryLabels[group],
				options: [],
			};
			output.push(section);
		}
		section.options.push({
			value: key,
			label: transactionCategoryLabels[key as TransactionCategory],
		});
	}
	// Sections and leafless items follow the display order; leaves inside a
	// section keep the generated contract order they were pushed in.
	return output.sort((a, b) => {
		const aKey = (
			a.kind === "group" ? a.key : a.value
		) as TransactionCategoryGroup;
		const bKey = (
			b.kind === "group" ? b.key : b.value
		) as TransactionCategoryGroup;
		return (
			(groupDisplayRank.get(aKey) ?? Number.MAX_SAFE_INTEGER) -
			(groupDisplayRank.get(bKey) ?? Number.MAX_SAFE_INTEGER)
		);
	});
}

/** Assignable keys sectioned by their group in display order, with leaves in
 * generated contract order inside each group. Leafless assignable keys stay
 * as their own items; no broad group is a value. */
export const transactionCategoryPickerOptions = buildPickerOptions();

export function categoryGroup(key: string): string {
	const trimmed = key.trim();
	return leafGroups.get(trimmed as TransactionCategory) ?? trimmed;
}

export function isAssignableCategory(
	key: string | null | undefined,
): key is AssignableCategory {
	return key != null && assignableCategoryKeys.has(key);
}

export function transactionCategoryLabel(
	category: string | null | undefined,
): string | null {
	if (!category) return null;
	return transactionCategoryLabels[category as TransactionCategory] ?? category;
}

export function transactionCategorySourceOf(
	source: string | null | undefined,
): TransactionCategorySource | null {
	return source === "bank" || source === "inferred" || source === "user"
		? source
		: null;
}

export function transactionCategorySourceLabel(
	source: TransactionCategorySource | null,
): string {
	switch (source) {
		case "bank":
			return "From your bank";
		case "inferred":
			return "Suggested";
		case "user":
			return "Set by you";
		default:
			return "Not categorized";
	}
}
