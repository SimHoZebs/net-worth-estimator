import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { summaryFixture } from "@/mocks/safeSpendingSummary.ts";
import { SafeSpendingPayday } from "./SafeSpendingPayday.tsx";

const render = (overrides = {}) =>
	renderToStaticMarkup(
		<SafeSpendingPayday
			summary={summaryFixture({
				periodStart: "2026-10-30",
				nextPaycheck: "2026-11-30",
				paidThisPeriod: 100,
				stillToPayThisPeriod: 50,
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
	it("windows paid and still to pay on the first ledger period", () => {
		const html = render();
		expect(html).toContain('role="img"');
		expect(html).toContain(
			'aria-label="Payment progress: Paid $100.00. Still to pay $50.00."',
		);
		expect(html).toContain('data-testid="paid-this-period"');
		expect(html).toContain("Paid · $100.00");
		expect(html).toContain("Still to pay · $50.00");
		expect(html).toContain('data-tone="sage" data-pattern="solid"');
		expect(html).toContain('data-tone="tan" data-pattern="dots"');
		expect(html).toContain("Bills before the");
		expect(html).toContain("</time> paycheck");
		expect(html).toContain('<time dateTime="2026-11-30">Nov 30</time>');
		expect(html).toContain('<time dateTime="2026-10-30">Oct 30</time>');
		expect(html).toContain('<time dateTime="2026-11-29">Nov 29</time>');
	});

	it("keeps the numeric rows when the split is unknown", () => {
		const html = render({ stillToPayThisPeriod: null });
		expect(html).toContain('data-testid="paid-this-period">$100.00');
		expect(html).toContain(
			'data-testid="still-to-pay-this-period">Unavailable',
		);
		expect(html).not.toContain("Payment progress:");
	});

	it("lists only unpaid bills in the first period", () => {
		const html = render();
		expect(html).toContain("Unverified bill");
		expect(html).not.toContain("Paid rent");
	});

	it("drops bills past the period end but keeps a linked pre-period row", () => {
		const html = render({
			bills: [
				{
					id: "linked",
					actualDate: "2026-10-31",
					transactionId: "txn-linked",
					scheduleId: null,
					accountId: "checking",
					name: "Linked earlier bill",
					date: "2026-10-29",
					amount: 10,
					status: "unpaid",
				},
				{
					id: "on-payday",
					actualDate: null,
					transactionId: null,
					scheduleId: null,
					accountId: "checking",
					name: "Payday bill",
					date: "2026-11-30",
					amount: 10,
					status: "unpaid",
				},
			],
		});
		expect(html).toContain("Linked earlier bill");
		expect(html).not.toContain("No bill details");
		expect(html).not.toContain("Payday bill");
	});

	it("labels each bill row by its evidence state with its amount", () => {
		const html = renderToStaticMarkup(
			<SafeSpendingPayday
				summary={summaryFixture({
					periodStart: "2026-10-30",
					nextPaycheck: "2026-11-30",
					paidThisPeriod: 175,
					stillToPayThisPeriod: 275,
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
		expect(html).toContain("Bills Oct 30 – Nov 29");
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
