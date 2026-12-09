import { render, screen, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { SafeSpendingSummary } from "@/api/generated/model/safeSpendingSummary.ts";
import type { PlannedPurchase } from "@/domain/model.ts";
import { summaryFixture } from "@/mocks/safeSpendingSummary.ts";
import { account, paycheck } from "@/mocks/safeSpendingTestBuilders.ts";
import {
	SafeSpendingBreakdown,
	dueItemLabel,
} from "./SafeSpendingBreakdown.tsx";

const savedPurchases = vi.hoisted(() => ({ value: [] as PlannedPurchase[] }));

vi.mock("@/state/savedState.ts", () => ({
	useSavedPurchases: () => savedPurchases.value,
}));

const accounts = [
	account({ id: "checking", name: "Everyday checking", kind: "cash" }),
	account({ id: "card-a", name: "Card A", kind: "credit_card" }),
];

function purchase(overrides: Partial<PlannedPurchase> = {}): PlannedPurchase {
	return {
		id: "p1",
		name: "Laptop",
		amount: 500,
		fromId: "checking",
		startDate: "2026-11-26",
		enabled: true,
		readOnly: false,
		setAsidePerPaycheck: null,
		...overrides,
	};
}

function renderBreakdown(summary: SafeSpendingSummary) {
	return render(
		<SafeSpendingBreakdown summary={summary} accounts={accounts} />,
	);
}

function segmentWidths(graph: HTMLElement): number[] {
	return [...graph.querySelectorAll<HTMLElement>("span")]
		.map((node) => node.style.getPropertyValue("--segment-width"))
		.filter((value) => value !== "")
		.map((value) => Number.parseFloat(value));
}

function spareCashSection() {
	return screen.getByRole("region", { name: "Spare cash breakdown" });
}

beforeEach(() => {
	savedPurchases.value = [purchase()];
});

describe("SafeSpendingBreakdown spare cash breakdown", () => {
	it("shows cash, today's paycheck when present, due-before subtotal, every due item in order, then spare cash", () => {
		const summary = summaryFixture({
			cash: {
				available: 392,
				paycheckToday: 7449.65,
				nextPaycheck: "2026-11-30",
				dueBeforeNextPaycheck: 91.08,
				spare: 7282.63,
				dueItems: [
					{
						kind: "bill",
						date: "2026-11-21",
						amount: 50,
						billId: "schedule:rent:2026-11-21",
						name: "Rent",
					},
					{
						kind: "bill",
						date: "2026-11-22",
						amount: null,
						billId: "schedule:mystery:2026-11-22",
						name: "Mystery bill",
					},
					{
						kind: "purchase",
						date: "2026-11-26",
						amount: 15.58,
						purchaseId: "p1",
					},
					{
						kind: "statement",
						date: "2026-11-30",
						amount: 25.5,
						cardAccountId: "card-a",
						close: "2026-11-17",
					},
				],
			},
		});
		renderBreakdown(summary);

		const section = screen.getByRole("region", {
			name: "Spare cash breakdown",
		});
		const rows = within(section)
			.getAllByRole("term")
			.map((node) => node.textContent);
		// BudgetMetric renders a `dt` per row; order is served order.
		expect(rows[0]).toBe("Cash");
		expect(rows[1]).toBe("Today's paycheck");
		expect(rows[2]).toBe("Due before Nov 30");
		expect(rows).toContain("Nov 21 Rent");
		expect(rows).toContain("Nov 22 Mystery bill");
		expect(rows).toContain("Nov 26 Laptop");
		expect(rows).toContain("Nov 30 Card A statement");
		expect(rows.at(-1)).toBe("Spare cash");
		expect(
			screen.getByText("Due before Nov 30").parentElement?.textContent,
		).toContain("$91.08");

		const dueLabels = rows.slice(3, -1);
		expect(dueLabels).toEqual([
			"Nov 21 Rent",
			"Nov 22 Mystery bill",
			"Nov 26 Laptop",
			"Nov 30 Card A statement",
		]);
	});

	it("omits today's paycheck when absent and renders no due rows when none", () => {
		renderBreakdown(
			summaryFixture({
				cash: {
					available: 392,
					paycheckToday: null,
					nextPaycheck: "2026-11-30",
					dueBeforeNextPaycheck: 0,
					spare: 392,
					dueItems: [],
				},
			}),
		);
		const section = screen.getByRole("region", {
			name: "Spare cash breakdown",
		});
		const rows = within(section)
			.getAllByRole("term")
			.map((node) => node.textContent);
		expect(rows).toEqual(["Cash", "Due before Nov 30", "Spare cash"]);
	});

	it("shows null due amounts as Unavailable and known amounts exactly", () => {
		renderBreakdown(
			summaryFixture({
				cash: {
					available: 100,
					paycheckToday: null,
					nextPaycheck: null,
					dueBeforeNextPaycheck: null,
					spare: null,
					dueItems: [
						{ kind: "bill", date: "2026-11-21", amount: null, name: "Rent" },
						{ kind: "bill", date: "2026-11-22", amount: 12.5, name: "Gym" },
					],
				},
			}),
		);
		expect(
			screen.getByText("Due before next paycheck").parentElement?.textContent,
		).toContain("Unavailable");
		expect(
			screen.getByText("Nov 21 Rent").parentElement?.textContent,
		).toContain("Unavailable");
		expect(screen.getByText("Nov 22 Gym").parentElement?.textContent).toContain(
			"$12.50",
		);
	});

	it("resolves purchase names the way PurchasePlanner resolves purchase names", () => {
		savedPurchases.value = [purchase({ id: "p1", name: "Gaming PC" })];
		renderBreakdown(
			summaryFixture({
				cash: {
					available: 1,
					paycheckToday: null,
					nextPaycheck: null,
					dueBeforeNextPaycheck: 1,
					spare: 0,
					dueItems: [
						{
							kind: "purchase",
							date: "2026-11-26",
							amount: 1,
							purchaseId: "p1",
						},
						{
							kind: "purchase",
							date: "2026-11-27",
							amount: 1,
							purchaseId: "gone",
						},
					],
				},
			}),
		);
		expect(screen.getByText("Nov 26 Gaming PC")).toBeTruthy();
		expect(screen.getByText("Nov 27 gone")).toBeTruthy();
	});

	it("draws the spare cash bar splitting cash now into due and spare cash", () => {
		renderBreakdown(
			summaryFixture({
				cash: {
					available: 392,
					paycheckToday: null,
					nextPaycheck: "2026-11-30",
					dueBeforeNextPaycheck: 91.08,
					spare: 300.92,
					dueItems: [],
				},
			}),
		);
		const section = spareCashSection();
		const graph = within(section).getByTestId("spare-cash-graph");
		// cash now is kept on the bar caption
		expect(graph.textContent).toContain("Cash $392.00");
		// segment labels + exact amounts
		expect(within(section).getByTestId("spare-cash-due").textContent).toBe(
			"Due before Nov 30 · $91.08",
		);
		expect(within(section).getByTestId("spare-cash-reserve").textContent).toBe(
			"Spare cash · $300.92",
		);
		// bills read as stripes, reserves as dots
		expect(
			graph.querySelector('[data-tone="orange"][data-pattern="stripes"]'),
		).not.toBeNull();
		expect(
			graph.querySelector('[data-tone="plum"][data-pattern="dots"]'),
		).not.toBeNull();
		// shares normalize against cash now
		const widths = segmentWidths(graph);
		expect(widths).toHaveLength(2);
		expect(widths[0]).toBeCloseTo((91.08 / 392) * 100, 6);
		expect(widths[1]).toBeCloseTo((300.92 / 392) * 100, 6);
		expect(widths.reduce((sum, width) => sum + width, 0)).toBeCloseTo(100, 6);
		// meaningful aria label
		expect(
			within(section).getByRole("img", {
				name: "Cash $392.00. Due before Nov 30 $91.08. Spare cash $300.92.",
			}),
		).toBeTruthy();
	});

	it("adds today's paycheck to the cash pool when one lands today", () => {
		renderBreakdown(
			summaryFixture({
				cash: {
					available: 392,
					paycheckToday: 7449.65,
					nextPaycheck: "2026-12-30",
					dueBeforeNextPaycheck: 6854.13,
					spare: 987.52,
					dueItems: [],
				},
			}),
		);
		const section = spareCashSection();
		const graph = within(section).getByTestId("spare-cash-graph");
		expect(graph.textContent).toContain(
			"Cash $392.00 · Today's paycheck $7,449.65",
		);
		// the bar's accessible name mirrors the visible caption
		expect(
			within(section).getByRole("img", {
				name: "Cash $392.00 · Today's paycheck $7,449.65. Due before Dec 30 $6,854.13. Spare cash $987.52.",
			}),
		).toBeTruthy();
		const widths = segmentWidths(graph);
		const pool = 392 + 7449.65;
		expect(widths).toHaveLength(2);
		expect(widths[0]).toBeCloseTo((6854.13 / pool) * 100, 6);
		expect(widths[1]).toBeCloseTo((987.52 / pool) * 100, 6);
	});

	it("draws no spare cash bar when spare cash is negative or a share is unknown", () => {
		const fallbacks: {
			available: number | null;
			dueBeforeNextPaycheck: number | null;
			spare: number | null;
		}[] = [
			// Negative spare cash.
			{ available: 392, dueBeforeNextPaycheck: 491.08, spare: -99.08 },
			// Unknown due amount.
			{ available: 392, dueBeforeNextPaycheck: null, spare: 300.92 },
			// Unknown spare cash.
			{ available: 392, dueBeforeNextPaycheck: 91.08, spare: null },
			// Unknown cash available.
			{ available: null, dueBeforeNextPaycheck: 91.08, spare: 300.92 },
			// Negative due amount.
			{ available: 392, dueBeforeNextPaycheck: -1, spare: 300.92 },
		];
		for (const fallback of fallbacks) {
			const { unmount } = renderBreakdown(
				summaryFixture({
					cash: {
						available: fallback.available,
						paycheckToday: null,
						nextPaycheck: "2026-11-30",
						dueBeforeNextPaycheck: fallback.dueBeforeNextPaycheck,
						spare: fallback.spare,
						dueItems: [],
					},
				}),
			);
			expect(
				within(spareCashSection()).queryByTestId("spare-cash-graph"),
			).toBeNull();
			unmount();
		}
	});
});

describe("SafeSpendingBreakdown per-paycheck breakdown", () => {
	it("still shows a received paycheck with bills but no open cycles", () => {
		renderBreakdown(
			summaryFixture({
				paychecks: [
					paycheck({
						date: "2026-10-30",
						periodEnd: "2026-11-29",
						received: true,
						statements: [],
						bills: [
							{
								id: "received-rent",
								name: "received rent",
								date: "2026-11-21",
								amount: 10,
								status: "paid",
								accountId: "checking",
								scheduleId: null,
								transactionId: null,
								actualDate: null,
							},
						],
					}),
					paycheck({ date: "2026-11-30", periodEnd: "2026-12-29" }),
				],
			}),
		);
		const section = screen.getByRole("region", { name: "Oct 30 paycheck" });
		expect(
			within(section).getByTestId("paycheck-bill-received-rent"),
		).toBeTruthy();
		expect(within(section).getByText("received rent")).toBeTruthy();
	});

	it("renders one PaycheckSection per shown paycheck with card order and no navigation", () => {
		const summary = summaryFixture({
			effectiveCardAccountIds: ["card-b", "card-a"],
			paychecks: [
				paycheck({
					date: "2026-11-30",
					left: 100,
					received: true,
					bills: [
						{
							id: "rent",
							name: "Rent",
							date: "2026-11-21",
							amount: 10,
							status: "unpaid",
							accountId: "checking",
							scheduleId: null,
							transactionId: null,
							actualDate: null,
						},
					],
				}),
				paycheck({ date: "2026-12-30", left: 200 }),
			],
		});
		const { container } = renderBreakdown(summary);
		expect(
			screen.getByRole("region", { name: "Per-paycheck breakdown" }),
		).toBeTruthy();
		// Every shown paycheck renders; no navigation links added.
		const renderedDates = [...container.querySelectorAll("h3")]
			.map((node) => node.textContent ?? "")
			.filter((text) => text.endsWith("paycheck"))
			.filter((text) => !text.startsWith("Per-paycheck"));
		expect(renderedDates).toContain("Nov 30 paycheck");
		expect(renderedDates).toContain("Dec 30 paycheck");
		expect(container.querySelector("a")).toBeNull();
	});
});

describe("dueItemLabel", () => {
	it("labels each kind with a Mon D date and name", () => {
		expect(
			dueItemLabel(
				{ kind: "bill", date: "2026-11-21", amount: 1, name: "Rent" },
				accounts,
				() => "x",
			),
		).toBe("Nov 21 Rent");
		expect(
			dueItemLabel(
				{
					kind: "statement",
					date: "2026-11-30",
					amount: 1,
					cardAccountId: "card-a",
				},
				accounts,
				() => "x",
			),
		).toBe("Nov 30 Card A statement");
		expect(
			dueItemLabel(
				{ kind: "purchase", date: "2026-11-26", amount: 1, purchaseId: "p1" },
				accounts,
				() => "Laptop",
			),
		).toBe("Nov 26 Laptop");
	});
});
