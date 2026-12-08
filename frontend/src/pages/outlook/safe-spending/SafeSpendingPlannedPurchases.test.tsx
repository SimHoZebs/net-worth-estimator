import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";
import type { SafeSpendingSummary } from "@/api/generated/model/safeSpendingSummary.ts";
import { summaryFixture } from "@/mocks/safeSpendingSummary.ts";
import { account, paycheck } from "@/mocks/safeSpendingTestBuilders.ts";
import { SafeSpendingBudget } from "./SafeSpendingBudget.tsx";

vi.mock("@tanstack/react-router", () => ({
	Link: ({ children }: { children: ReactNode }) => (
		<a href="/purchases">{children}</a>
	),
}));

const accounts = [
	account({ id: "checking", name: "Everyday checking", kind: "cash" }),
	account({ id: "card-a", name: "Card A", kind: "credit_card" }),
];

const setup = (summary: SafeSpendingSummary = summaryFixture()) =>
	render(<SafeSpendingBudget summary={summary} accounts={accounts} />);

const plannedPurchasesLink = () =>
	screen.queryByRole("link", { name: /Planned purchases/ });

describe("safe spending planned purchases link", () => {
	it("hides the link when no shown paycheck has purchase draws", () => {
		setup();
		expect(plannedPurchasesLink()).toBeNull();
	});

	it("shows the link when any shown paycheck has purchase draws", () => {
		const all = summaryFixture().paychecks!;
		const november = all.find((paycheck) => paycheck.date === "2026-11-30")!;
		const december = all.find((paycheck) => paycheck.date === "2026-12-30")!;
		setup(
			summaryFixture({
				paychecks: [
					november,
					{
						...december,
						purchases: [
							{ purchaseId: "plane-ticket", amount: 700, kind: "buy" },
						],
						purchasesTotal: 700,
					},
				],
			}),
		);
		expect(plannedPurchasesLink()).not.toBeNull();
	});

	it("ignores purchase draws on paychecks outside the shown range", () => {
		// scheduled-only paychecks after the last open-paying paycheck are
		// not shown; their draws do not light the link.
		const base = summaryFixture();
		const paychecks = [...(base.paychecks ?? [])];
		const november = paychecks.find(
			(paycheck) => paycheck.date === "2026-11-30",
		)!;
		const rest = paychecks.filter((paycheck) => paycheck.date !== "2026-11-30");
		setup(
			summaryFixture({
				paychecks: [
					november,
					...rest.slice(0, 1).map((paycheck) => paycheck),
					...rest.slice(1),
				].map((paycheck) =>
					paycheck.date === "2027-02-28"
						? {
								...paycheck,
								purchases: [
									{ purchaseId: "plane-ticket", amount: 700, kind: "buy" },
								],
								purchasesTotal: 700,
							}
						: paycheck,
				),
			}),
		);
		expect(plannedPurchasesLink()).toBeNull();
	});

	it("renders a plain link to planned purchases", () => {
		const summary = summaryFixture({
			paychecks: [
				paycheck({
					date: "2026-11-30",
					received: false,
					statements: [
						{
							cardAccountId: "card-a",
							start: "2026-10-18",
							close: "2026-11-17",
							payoffDate: "2026-11-30",
							amount: 0,
							kind: "open",
							outstanding: 0,
						},
					],
					purchases: [{ purchaseId: "x", amount: 10, kind: "buy" }],
					purchasesTotal: 10,
				}),
			],
		});
		setup(summary);
		expect(plannedPurchasesLink()).not.toBeNull();
	});
});
