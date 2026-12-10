import type { SpendingAllocation } from "@/api/generated/model/spendingAllocation.ts";
import type { SpendingGroup } from "@/api/generated/model/spendingGroup.ts";
import type { SpendingReview } from "@/api/generated/model/spendingReview.ts";
import {
	transactionCategoryGroupDisplayOrder,
	transactionCategoryLabels,
} from "@/domain/categories.ts";

/** One tappable Spending row: a category, a needs-a-category subtotal, or
 * the Uncategorized row. Labels come from the frontend label map only;
 * keys stay permanent identifiers. */
export interface SpendingDisplayRow {
	key: string;
	label: string;
	categoryKey: string | null;
	total: number | null;
	count: number;
	average: number | null;
	typical: number | null;
	transactionIds: string[];
	/** Partial allocations by transaction ID, signed dollars as served.
	 * A transaction absent here allocates in full to this row. */
	allocations: ReadonlyMap<string, number>;
}

function allocationAmounts(
	allocations: readonly SpendingAllocation[] | null | undefined,
): Map<string, number> {
	const amounts = new Map<string, number>();
	for (const allocation of allocations ?? []) {
		amounts.set(allocation.transactionId, allocation.amount);
	}
	return amounts;
}

export interface SpendingSection {
	group: string;
	label: string;
	total: number | null;
	count: number;
	average: number | null;
	typical: number | null;
	categories: SpendingDisplayRow[];
	needsCategory: SpendingDisplayRow | null;
}

const groupRank = new Map<string, number>(
	transactionCategoryGroupDisplayOrder.map((key, index) => [key, index]),
);

/** Server groups arrive in contract order; the Spending tab presents them
 * in the frontend spending-first display order. Unknown groups sort last
 * in their incoming relative order. */
export function orderedSpendingGroups(
	groups: readonly SpendingGroup[],
): SpendingGroup[] {
	return groups
		.map((group, index) => ({ group, index }))
		.sort((a, b) => {
			const rank =
				(groupRank.get(a.group.group) ?? Number.MAX_SAFE_INTEGER) -
				(groupRank.get(b.group.group) ?? Number.MAX_SAFE_INTEGER);
			return rank !== 0 ? rank : a.index - b.index;
		})
		.map(({ group }) => group);
}

/** Sections for the Spending tab. A needs-a-category row appears whenever
 * the server counts group-key rows in the group, whatever source stored
 * them; this model only forwards the served fields. */
export function buildSpendingSections(
	review: SpendingReview,
): SpendingSection[] {
	return orderedSpendingGroups(review.groups ?? []).map((group) => {
		const needsCount = group.needsCategoryCount ?? 0;
		return {
			group: group.group,
			label: transactionCategoryLabels[group.group],
			total: group.total,
			count: group.count,
			average: group.average,
			typical: group.typical,
			categories: (group.categories ?? []).map((category) => ({
				key: `category:${category.category}`,
				label: transactionCategoryLabels[category.category],
				categoryKey: category.category,
				total: category.total,
				count: category.count,
				average: category.average,
				typical: category.typical,
				transactionIds: category.transactionIds ?? [],
				allocations: allocationAmounts(category.allocations),
			})),
			needsCategory:
				needsCount > 0
					? {
							key: `needs:${group.group}`,
							label: "Needs a category",
							categoryKey: null,
							total: group.needsCategoryTotal,
							count: needsCount,
							average: null,
							typical: null,
							transactionIds: group.needsCategoryTransactionIds ?? [],
							allocations: allocationAmounts(group.needsCategoryAllocations),
						}
					: null,
		};
	});
}

/** The Uncategorized row, present only when transactions are uncategorized. */
export function uncategorizedDisplayRow(
	review: SpendingReview,
): SpendingDisplayRow | null {
	const row = review.uncategorized;
	if (!row || row.count <= 0) return null;
	return {
		key: "uncategorized",
		label: "Uncategorized",
		categoryKey: null,
		total: row.total,
		count: row.count,
		average: row.average,
		typical: row.typical,
		transactionIds: row.transactionIds ?? [],
		allocations: allocationAmounts(row.allocations),
	};
}
