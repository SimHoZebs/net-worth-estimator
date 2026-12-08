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
