import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { summaryFixture } from "@/mocks/safeSpendingSummary.ts";
import { SafeSpendingPayday } from "./SafeSpendingPayday.tsx";

const render = (overrides = {}) =>
	renderToStaticMarkup(
		<SafeSpendingPayday
			summary={summaryFixture({
				payoffDate: "2026-12-30",
				paymentPeriodStart: "2026-10-31",
				paidByPayday: 100,
				unpaidByPayday: 50,
				bills: [
					{
						id: "bill",
						actualDate: null,
						transactionId: null,
						scheduleId: null,
						accountId: "checking",
						name: "Unverified bill",
						date: "2026-11-25",
						amount: 25,
						status: "unknown",
					},
					{
						id: "paid-bill",
						actualDate: "2026-11-02",
						transactionId: null,
						scheduleId: null,
						accountId: "checking",
						name: "Paid rent",
						date: "2026-11-01",
						amount: 175,
						status: "paid",
					},
				],
				...overrides,
			})}
		/>,
	);

describe("safe spending payday section", () => {
	it("renders exact-value legend and text alternative for the payment bar", () => {
		const html = render();
		expect(html).toContain('role="img"');
		expect(html).toContain(
			'aria-label="Payment progress: Paid $100.00. Still to pay $50.00."',
		);
		expect(html).toContain('data-testid="paid-by-payday"');
		expect(html).toContain("Paid · $100.00");
		expect(html).toContain("Still to pay · $50.00");
		expect(html).toContain('data-tone="sage" data-pattern="solid"');
		expect(html).toContain('data-tone="tan" data-pattern="dots"');
	});

	it("keeps the numeric rows when the split is unknown", () => {
		const html = render({ unpaidByPayday: null });
		expect(html).toContain('data-testid="paid-by-payday">$100.00');
		expect(html).toContain('data-testid="unpaid-by-payday">Unavailable');
		expect(html).not.toContain("Payment progress:");
	});

	it("lists only unpaid bills in the payment details", () => {
		const html = render();
		expect(html).toContain("Unverified bill");
		expect(html).not.toContain("Paid rent");
	});

	it("labels each bill row by its evidence state with its amount", () => {
		const html = renderToStaticMarkup(
			<SafeSpendingPayday
				summary={summaryFixture({
					payoffDate: "2026-11-30",
					paymentPeriodStart: "2026-10-31",
					paidByPayday: 175,
					unpaidByPayday: 275,
					bills: [
						{
							id: "unpaid",
							actualDate: null,
							transactionId: null,
							scheduleId: "rent",
							accountId: "checking",
							name: "Unpaid rent",
							date: "2026-11-01",
							amount: 175,
							status: "unpaid",
						},
						{
							id: "pending",
							actualDate: null,
							transactionId: "hold",
							scheduleId: "gym",
							accountId: "checking",
							name: "Pending gym",
							date: "2026-11-25",
							amount: 25,
							status: "pending",
						},
						{
							id: "unknown",
							actualDate: null,
							transactionId: null,
							scheduleId: "mystery",
							accountId: "checking",
							name: "Unknown bill",
							date: "2026-11-21",
							amount: null,
							status: "unknown",
						},
					],
				})}
			/>,
		);
		expect(html).toContain("Bills through card payoff day");
		expect(html).toContain("Unpaid rent");
		expect(html).toContain("Still to pay · Estimated");
		expect(html).toContain("Pending gym");
		expect(html).toContain("Pending · Estimated");
		expect(html).toContain("Unknown bill");
		expect(html).toContain("Payment unverified");
	});

	it("shows an empty state when no bills remain in scope", () => {
		const html = render({ bills: [] });
		expect(html).toContain("Payment details");
		expect(html).toContain("No bill details");
	});
});
