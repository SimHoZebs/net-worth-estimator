import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";
import { summaryFixture } from "@/mocks/safeSpendingSummary.ts";
import { account } from "@/mocks/safeSpendingTestBuilders.ts";
import type { SafeSpendingSummary } from "@/api/generated/model/safeSpendingSummary.ts";
import { SafeSpendingBudget } from "./SafeSpendingBudget.tsx";

vi.mock("@tanstack/react-router", () => ({
	Link: ({ children }: { children: ReactNode }) => (
		<a href="/purchases">{children}</a>
	),
}));

const accounts = [
	account({ id: "checking", name: "Everyday checking", kind: "cash" }),
	account({ id: "card-a", name: "Card A", kind: "credit_card" }),
	account({ id: "card-b", name: "Card B", kind: "credit_card" }),
];

const setup = (summary: SafeSpendingSummary = summaryFixture()) =>
	render(<SafeSpendingBudget summary={summary} accounts={accounts} />);

const previousButton = () =>
	screen.getByRole("button", { name: "Previous paycheck" });
const nextButton = () => screen.getByRole("button", { name: "Next paycheck" });

describe("safe spending paycheck navigation", () => {
	it("defaults to the first paycheck that has not been received", () => {
		setup();
		expect(
			screen.getByRole("heading", { name: "Nov 30 paycheck" }),
		).toBeDefined();
		expect(
			screen.queryByRole("heading", { name: "Dec 30 paycheck" }),
		).toBeNull();
		// Browsable received history exists (Oct 30), so Previous steps back.
		expect((previousButton() as HTMLButtonElement).disabled).toBe(false);
		expect((nextButton() as HTMLButtonElement).disabled).toBe(false);
	});

	it("falls back to the last published paycheck when all are received", () => {
		const received = summaryFixture().paychecks!.map((paycheck) => ({
			...paycheck,
			received: true,
		}));
		setup(summaryFixture({ paychecks: received }));
		expect(
			screen.getByRole("heading", { name: "Oct 30 paycheck" }),
		).toBeDefined();
		expect((nextButton() as HTMLButtonElement).disabled).toBe(true);
		expect((previousButton() as HTMLButtonElement).disabled).toBe(false);
	});

	it("steps forward and back through every published paycheck", () => {
		setup();
		fireEvent.click(nextButton());
		expect(
			screen.getByRole("heading", { name: "Dec 30 paycheck" }),
		).toBeDefined();
		expect(
			screen.queryByRole("heading", { name: "Nov 30 paycheck" }),
		).toBeNull();
		fireEvent.click(nextButton());
		expect(
			screen.getByRole("heading", { name: "Jan 30 paycheck" }),
		).toBeDefined();
		fireEvent.click(previousButton());
		expect(
			screen.getByRole("heading", { name: "Dec 30 paycheck" }),
		).toBeDefined();
		fireEvent.click(previousButton());
		expect(
			screen.getByRole("heading", { name: "Nov 30 paycheck" }),
		).toBeDefined();
	});

	it("disables next at the end of the range", () => {
		const received = summaryFixture().paychecks!.map((paycheck) => ({
			...paycheck,
			received: true,
		}));
		setup(summaryFixture({ paychecks: received }));
		// last published paycheck: next disabled, previous enabled
		expect((nextButton() as HTMLButtonElement).disabled).toBe(true);
		expect((previousButton() as HTMLButtonElement).disabled).toBe(false);
	});

	it("keeps focus on the stepper across steps", () => {
		setup();
		const next = nextButton();
		next.focus();
		fireEvent.click(next);
		expect(
			screen.getByRole("heading", { name: "Dec 30 paycheck" }),
		).toBeDefined();
		expect(document.activeElement).toBe(next);
		const previous = previousButton();
		previous.focus();
		fireEvent.click(previous);
		expect(
			screen.getByRole("heading", { name: "Nov 30 paycheck" }),
		).toBeDefined();
		expect(document.activeElement).toBe(previous);
	});

	it("shows the Planned purchases link only for the shown paycheck's draws", () => {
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
		expect(
			screen.queryByRole("link", { name: /Planned purchases/ }),
		).toBeNull();
		fireEvent.click(nextButton());
		expect(
			screen.getByRole("link", { name: /Planned purchases/ }),
		).toBeDefined();
	});

	it("keeps the selected paycheck across a refetch and falls back when it leaves", () => {
		const { rerender } = setup();
		fireEvent.click(nextButton());
		expect(
			screen.getByRole("heading", { name: "Dec 30 paycheck" }),
		).toBeDefined();
		// same dates, new amounts: the selection survives the refetch
		rerender(
			<SafeSpendingBudget
				summary={summaryFixture({
					paychecks: summaryFixture().paychecks!.map((paycheck) =>
						paycheck.date === "2026-12-30"
							? { ...paycheck, amount: 8000 }
							: paycheck,
					),
				})}
				accounts={accounts}
			/>,
		);
		expect(
			screen.getByRole("heading", { name: "Dec 30 paycheck" }),
		).toBeDefined();
		// the selected date leaves the ledger: fall back to the default
		// (first upcoming, November when history is present).
		const november = summaryFixture().paychecks!.find(
			(paycheck) => paycheck.date === "2026-11-30",
		)!;
		rerender(
			<SafeSpendingBudget
				summary={summaryFixture({ paychecks: [november] })}
				accounts={accounts}
			/>,
		);
		expect(
			screen.getByRole("heading", { name: "Nov 30 paycheck" }),
		).toBeDefined();
	});
});
