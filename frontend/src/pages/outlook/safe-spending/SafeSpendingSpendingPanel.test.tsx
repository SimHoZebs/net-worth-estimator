import { fireEvent, render, screen, within } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { SpendingReview } from "@/api/generated/model/spendingReview.ts";
import type { TransferLink } from "@/api/generated/model/transferLink.ts";
import type { Account, Transaction } from "@/domain/model.ts";
import { financialModelFixture } from "@/mocks/financialModel.ts";
import { transaction } from "@/mocks/safeSpendingTestBuilders.ts";
import {
	spendingActivity,
	spendingReviewFixture,
	spendingRow,
} from "@/mocks/spendingReview.ts";
import { SafeSpendingSpendingPanel } from "./SafeSpendingSpendingPanel.tsx";

const queryState = vi.hoisted(() => ({
	links: [] as TransferLink[],
}));

vi.mock("@/state/analyses.ts", () => ({
	useTransferLinks: () => ({ data: { links: queryState.links } }),
}));
vi.mock("@/state/savedState.ts", () => ({
	useSavedAccounts: () => [],
	useSavedTransactions: () => [],
}));
vi.mock("../../../components/analysis/TransactionAnalysis.tsx", () => ({
	TransactionAnalysisProvider: ({ children }: { children: ReactNode }) =>
		children,
	useTransactionBNPL: () => undefined,
}));
vi.mock("../../../components/activity/TransactionDetail.tsx", () => ({
	TransactionDetail: ({
		transaction,
		onClose,
	}: {
		transaction: { name: string };
		onClose: () => void;
	}) => (
		<div role="dialog" aria-label={transaction.name}>
			<button type="button" onClick={onClose}>
				Close detail
			</button>
		</div>
	),
}));

const checking: Account = financialModelFixture.accounts[0]!;
const card: Account = {
	...financialModelFixture.accounts[5]!,
	id: "card",
	name: "Test card",
	kind: "credit_card",
	maxBalance: null,
};
const accounts = [checking, card];

function saved(id: string, overrides: Partial<Transaction> = {}): Transaction {
	return transaction(id, { name: id, ...overrides });
}

function groceriesIds(count: number): string[] {
	return Array.from({ length: count }, (_, index) => `grocery-${index + 1}`);
}

/** Backend order is TRANSPORTATION first; display order must reorder. */
function baseReview(overrides: Partial<SpendingReview> = {}): SpendingReview {
	const groceries = groceriesIds(14);
	return spendingReviewFixture({
		total: 352,
		count: 16,
		groups: [
			{
				group: "TRANSPORTATION",
				total: 40,
				count: 2,
				average: 20,
				typical: null,
				needsCategoryTotal: 0,
				needsCategoryCount: 0,
				needsCategoryTransactionIds: [],
				categories: [
					{
						category: "TRANSPORTATION_PUBLIC_TRANSIT",
						total: 40,
						count: 2,
						average: 20,
						typical: null,
						transactionIds: ["transit-1", "transit-2"],
					},
				],
				transactionIds: ["transit-1", "transit-2"],
			},
			{
				group: "FOOD_AND_DRINK",
				total: 352,
				count: 16,
				average: 22,
				typical: null,
				needsCategoryTotal: 30,
				needsCategoryCount: 2,
				needsCategoryTransactionIds: ["needs-1", "needs-2"],
				categories: [
					{
						category: "FOOD_AND_DRINK_GROCERIES",
						total: 322,
						count: 14,
						average: 23,
						typical: 210,
						transactionIds: groceries,
					},
				],
				transactionIds: [...groceries, "needs-1", "needs-2"],
			},
			{
				group: "GENERAL_MERCHANDISE",
				total: null,
				count: 3,
				average: null,
				typical: null,
				needsCategoryTotal: 0,
				needsCategoryCount: 0,
				needsCategoryTransactionIds: [],
				categories: [
					{
						category: "GENERAL_MERCHANDISE_GENERAL_SHOPPING",
						total: null,
						count: 3,
						average: null,
						typical: null,
						transactionIds: ["shop-1", "shop-2", "shop-3"],
					},
				],
				transactionIds: ["shop-1", "shop-2", "shop-3"],
			},
		],
		uncategorized: {
			total: 18,
			count: 1,
			average: 18,
			typical: null,
			transactionIds: ["mystery-shop"],
		},
		merchants: [
			{
				merchantKey: "corner-store",
				name: "Corner Store",
				total: 50,
				count: 3,
				transactionIds: ["shop-1", "shop-2", "transit-1"],
			},
		],
		recurring: [
			{
				scheduleId: "streaming-schedule",
				scheduleName: "Streaming",
				transactionId: "transit-1",
				date: "2026-11-10",
				name: "transit-1",
				spendingAmount: 15,
			},
		],
		activity: spendingActivity({
			spending: groceries
				.slice(0, 2)
				.map((id) => spendingRow(id, { amount: 23, spendingAmount: 23 })),
			total: 46,
			count: 2,
		}),
		anchoredActivity: [
			...groceries.slice(2).map((id) => spendingRow(id)),
			...[
				"needs-1",
				"needs-2",
				"transit-1",
				"transit-2",
				"shop-1",
				"shop-2",
				"shop-3",
				"mystery-shop",
			].map((id) => spendingRow(id)),
		],
		...overrides,
	});
}

function baseSaved(extra: Transaction[] = []): Transaction[] {
	return [
		...groceriesIds(14).map((id) => saved(id)),
		saved("needs-1", {
			category: "FOOD_AND_DRINK",
			categorySource: "inferred",
		}),
		saved("needs-2", {
			category: "FOOD_AND_DRINK",
			categorySource: "inferred",
		}),
		saved("transit-1", {
			category: "TRANSPORTATION_PUBLIC_TRANSIT",
			claimScheduleId: "streaming-schedule",
			claimOccurrenceDate: "2026-11-10",
		}),
		saved("transit-2"),
		saved("shop-1"),
		saved("shop-2"),
		saved("shop-3"),
		saved("mystery-shop", { fromId: checking.id }),
		...extra,
	];
}

function Panel({
	review,
	savedRows,
}: {
	review: SpendingReview;
	savedRows: Transaction[];
}) {
	return (
		<SafeSpendingSpendingPanel
			review={review}
			accounts={accounts}
			transactions={savedRows}
			readOnly={false}
			transactionOrder="newest"
		/>
	);
}

beforeEach(() => {
	queryState.links = [];
});

describe("safe spending Spending tab", () => {
	it("presents groups in frontend display order with row figures and typical", () => {
		render(<Panel review={baseReview()} savedRows={baseSaved()} />);
		const food = screen.getByRole("heading", { name: "Food" });
		const gettingAround = screen.getByRole("heading", {
			name: "Getting around",
		});
		const shopping = screen.getByRole("heading", { name: "Shopping" });
		expect(
			food.compareDocumentPosition(gettingAround) &
				Node.DOCUMENT_POSITION_FOLLOWING,
		).toBeTruthy();
		expect(
			gettingAround.compareDocumentPosition(shopping) &
				Node.DOCUMENT_POSITION_FOLLOWING,
		).toBeTruthy();

		const groceriesButton = screen.getByRole("button", {
			name: /Groceries/,
		});
		expect(groceriesButton.textContent).toContain("$322.00");
		expect(groceriesButton.textContent).toContain("14 × $23.00 avg");
		expect(groceriesButton.textContent).toContain("usually $210.00");

		// Null typical renders no comparison text.
		const transitSection = screen.getByRole("region", {
			name: "Getting around",
		});
		expect(within(transitSection).queryByText(/usually/)).toBeNull();
		expect(
			within(transitSection).getByRole("button", {
				name: /Public transit/,
			}).textContent,
		).toContain("$40.00");
	});

	it("renders unknown totals as Unavailable, never zero", () => {
		render(<Panel review={baseReview()} savedRows={baseSaved()} />);
		const shoppingRow = screen.getByRole("button", {
			name: /General shopping/,
		});
		expect(shoppingRow.textContent).toContain("Unavailable");
		expect(shoppingRow.textContent).not.toContain("$0.00");
	});

	it("shows needs-a-category and uncategorized rows that drill into transactions", () => {
		render(<Panel review={baseReview()} savedRows={baseSaved()} />);
		const needs = screen.getByRole("button", { name: /Needs a category/ });
		expect(needs.textContent).toContain("$30.00");
		fireEvent.click(needs);
		expect(screen.getByText("needs-1")).toBeTruthy();
		expect(screen.getByText("needs-2")).toBeTruthy();

		const uncategorized = screen.getByRole("button", {
			name: /Uncategorized/,
		});
		// The section heading is label-only, like Top merchants; the single
		// Uncategorized row carries the count, average, and total once.
		const uncategorizedSection = screen.getByRole("region", {
			name: "Uncategorized",
		});
		expect(
			within(uncategorizedSection).getAllByText("$18.00", { exact: true }),
		).toHaveLength(1);
		expect(
			within(uncategorizedSection).getAllByText("1 × $18.00 avg"),
		).toHaveLength(1);
		expect(
			within(uncategorizedSection).getByRole("heading", {
				name: "Uncategorized",
			}),
		).toBeTruthy();
		expect(uncategorized.textContent).toContain("$18.00");
		expect(uncategorized.textContent).toContain("1 × $18.00 avg");
		fireEvent.click(uncategorized);
		expect(screen.getByText("mystery-shop")).toBeTruthy();
	});

	it("opens the shared detail from a drill row and lists merchants and recurring charges", () => {
		render(<Panel review={baseReview()} savedRows={baseSaved()} />);
		fireEvent.click(screen.getByRole("button", { name: /Groceries/ }));
		const table = screen.getByRole("table", {
			name: "Groceries transactions, grouped by date, newest first",
		});
		expect(within(table).getByText("grocery-1")).toBeTruthy();
		fireEvent.click(
			within(table).getByRole("button", { name: /^View grocery-1 / }),
		);
		const detail = screen.getByRole("dialog", { name: "grocery-1" });
		fireEvent.click(
			within(detail).getByRole("button", { name: "Close detail" }),
		);
		expect(screen.queryByRole("dialog")).toBeNull();

		expect(screen.getByText("Top merchants")).toBeTruthy();
		expect(screen.getByText("Corner Store")).toBeTruthy();
		expect(screen.getByText("Recurring charges")).toBeTruthy();
		expect(screen.getByText(/Streaming ·/)).toBeTruthy();
	});

	it("moves a recategorized transaction after the review refetches", () => {
		const before = baseReview();
		const savedRows = baseSaved();
		const { rerender } = render(
			<Panel review={before} savedRows={savedRows} />,
		);
		fireEvent.click(screen.getByRole("button", { name: /Uncategorized/ }));
		expect(screen.getByText("mystery-shop")).toBeTruthy();

		const after = baseReview({
			uncategorized: {
				total: 0,
				count: 0,
				average: null,
				typical: null,
				transactionIds: [],
			},
		});
		// The refetched review carries mystery-shop under Groceries.
		const food = after.groups?.find(
			(group) => group.group === "FOOD_AND_DRINK",
		);
		const groceries = food?.categories?.[0];
		if (groceries)
			groceries.transactionIds = [
				...(groceries.transactionIds ?? []),
				"mystery-shop",
			];
		const recategorized = savedRows.map((row) =>
			row.id === "mystery-shop"
				? {
						...row,
						category: "FOOD_AND_DRINK_GROCERIES",
						categorySource: "user" as const,
					}
				: row,
		);
		rerender(<Panel review={after} savedRows={recategorized} />);

		expect(screen.queryByRole("button", { name: /Uncategorized/ })).toBeNull();
		fireEvent.click(screen.getByRole("button", { name: /Groceries/ }));
		const table = screen.getByRole("table", {
			name: "Groceries transactions, grouped by date, newest first",
		});
		expect(within(table).getByText("mystery-shop")).toBeTruthy();
	});

	it("truncates merchants past five, headings the Uncategorized section, and icons merchants distinctly", () => {
		render(
			<Panel
				review={baseReview({
					merchants: Array.from({ length: 7 }, (_, index) => ({
						merchantKey: `merchant-${index + 1}`,
						name: `Merchant ${index + 1}`,
						total: 10 - index,
						count: 1,
						transactionIds: ["shop-1"],
					})),
				})}
				savedRows={baseSaved()}
			/>,
		);
		expect(screen.getByText("Merchant 5")).toBeTruthy();
		expect(screen.queryByText("Merchant 6")).toBeNull();
		expect(screen.queryByText("Merchant 7")).toBeNull();
		expect(screen.getByRole("heading", { name: "Uncategorized" })).toBeTruthy();
		const merchantIcon = screen
			.getByRole("button", { name: /Merchant 1/ })
			.querySelector("svg")?.outerHTML;
		const uncategorizedIcon = screen
			.getByRole("button", { name: /Uncategorized/ })
			.querySelector("svg")?.outerHTML;
		expect(merchantIcon).toBeTruthy();
		expect(merchantIcon).not.toBe(uncategorizedIcon);
	});

	it("opens the shared detail from a recurring row and disables rows without a saved transaction", () => {
		render(
			<Panel
				review={baseReview({
					recurring: [
						{
							scheduleId: "streaming-schedule",
							scheduleName: "Streaming",
							transactionId: "transit-1",
							date: "2026-11-10",
							name: "transit-1",
							spendingAmount: 15,
						},
						{
							scheduleId: "ghost-schedule",
							scheduleName: "Ghost schedule",
							transactionId: "ghost-charge",
							date: "2026-11-10",
							name: "Ghost charge",
							spendingAmount: 9,
						},
					],
				})}
				savedRows={baseSaved()}
			/>,
		);
		const ghost = screen.getByRole("button", {
			name: /^View Ghost charge on /,
		}) as HTMLButtonElement;
		expect(ghost.disabled).toBe(true);
		fireEvent.click(
			screen.getByRole("button", { name: /^View transit-1 on / }),
		);
		const detail = screen.getByRole("dialog", { name: "transit-1" });
		fireEvent.click(
			within(detail).getByRole("button", { name: "Close detail" }),
		);
		expect(screen.queryByRole("dialog")).toBeNull();
	});

	it("shows the empty-period message and an Unavailable Spent header for a null total", () => {
		const empty = render(
			<Panel
				review={spendingReviewFixture({ total: 0, count: 0 })}
				savedRows={[]}
			/>,
		);
		expect(
			screen.getByText("No spending recorded in this period."),
		).toBeTruthy();
		empty.unmount();

		render(
			<Panel review={baseReview({ total: null })} savedRows={baseSaved()} />,
		);
		const spentHeader = screen.getByText("Spent", {
			exact: true,
		}).parentElement;
		expect(spentHeader?.textContent).toContain("Unavailable");
	});

	it("shows the allocated portion of a receipt-split transaction in its drill row", () => {
		const review = baseReview();
		const groceries = review.groups?.find(
			(group) => group.group === "FOOD_AND_DRINK",
		)?.categories?.[0];
		if (groceries) {
			groceries.allocations = [{ transactionId: "grocery-1", amount: 9 }];
		}
		review.activity = spendingActivity({
			spending: [spendingRow("grocery-1", { amount: 60, spendingAmount: 60 })],
			total: 60,
			count: 1,
		});
		review.anchoredActivity = [
			spendingRow("grocery-2", { amount: 10, spendingAmount: 10 }),
		];
		render(<Panel review={review} savedRows={baseSaved()} />);
		fireEvent.click(screen.getByRole("button", { name: /Groceries/ }));
		const table = screen.getByRole("table", {
			name: "Groceries transactions, grouped by date, newest first",
		});
		expect(within(table).getByText("$9.00 of $60.00")).toBeTruthy();
		expect(
			within(table).getByRole("button", {
				name: /View grocery-1 .*\$9\.00 of \$60\.00 in this category/,
			}),
		).toBeTruthy();
		// Transactions allocated in full keep their plain amount.
		expect(
			within(table).getByRole("button", { name: /^View grocery-2 / })
				.textContent,
		).not.toContain("of $");
	});

	it("shows partial allocations in needs-a-category and uncategorized drill rows", () => {
		const review = baseReview();
		const food = review.groups?.find(
			(group) => group.group === "FOOD_AND_DRINK",
		);
		if (food) {
			food.needsCategoryAllocations = [{ transactionId: "needs-1", amount: 4 }];
		}
		if (review.uncategorized) {
			review.uncategorized.allocations = [
				{ transactionId: "mystery-shop", amount: 3 },
			];
		}
		render(<Panel review={review} savedRows={baseSaved()} />);

		fireEvent.click(screen.getByRole("button", { name: /Needs a category/ }));
		const needsTable = screen.getByRole("table", {
			name: "Food · Needs a category transactions, grouped by date, newest first",
		});
		expect(within(needsTable).getByText("$4.00 of $10.00")).toBeTruthy();

		fireEvent.click(screen.getByRole("button", { name: /Uncategorized/ }));
		const uncategorizedTable = screen.getByRole("table", {
			name: "Uncategorized transactions, grouped by date, newest first",
		});
		expect(
			within(uncategorizedTable).getByText("$3.00 of $10.00"),
		).toBeTruthy();
	});

	it("toggles drill-down expansion with aria-expanded", () => {
		render(<Panel review={baseReview()} savedRows={baseSaved()} />);
		const groceries = screen.getByRole("button", { name: /Groceries/ });
		expect(groceries.getAttribute("aria-expanded")).toBe("false");
		fireEvent.click(groceries);
		expect(groceries.getAttribute("aria-expanded")).toBe("true");
		expect(
			screen.getByRole("region", { name: "Groceries transactions" }),
		).toBeTruthy();
		fireEvent.click(groceries);
		expect(groceries.getAttribute("aria-expanded")).toBe("false");
		expect(
			screen.queryByRole("region", { name: "Groceries transactions" }),
		).toBeNull();
	});
});
