import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import type { SafeSpendingPaycheckStatement } from "@/api/generated/model/safeSpendingPaycheckStatement.ts";
import type { SafeSpendingPaycheckStatementKind } from "@/api/generated/model/safeSpendingPaycheckStatementKind.ts";
import type { SafeSpendingSummary } from "@/api/generated/model/safeSpendingSummary.ts";
import { summaryFixture } from "@/mocks/safeSpendingSummary.ts";
import { account, bill, paycheck } from "@/mocks/safeSpendingTestBuilders.ts";
import { SafeSpendingBudget } from "./SafeSpendingBudget.tsx";

const accounts = [
	account({ id: "checking", name: "Everyday checking", kind: "cash" }),
	account({ id: "card-a", name: "Card A", kind: "credit_card" }),
	account({ id: "card-b", name: "Card B", kind: "credit_card" }),
];

const render = (overrides: Partial<SafeSpendingSummary> = {}) =>
	renderToStaticMarkup(
		<SafeSpendingBudget
			summary={summaryFixture(overrides)}
			accounts={accounts}
		/>,
	);

/** The Spare cash block, separated from the paycheck section below. */
const topSection = (html: string): string => {
	const start = html.indexOf('aria-label="Spare cash"');
	expect(start).toBeGreaterThan(-1);
	const end = html.indexOf("</section>", start);
	return html.slice(start, end);
};

function statement(
	cardAccountId: string,
	start: string,
	close: string,
	kind: SafeSpendingPaycheckStatementKind,
	_payoffDate: string,
	overrides: Partial<SafeSpendingPaycheckStatement> = {},
): SafeSpendingPaycheckStatement {
	return {
		cardAccountId,
		start,
		close,
		kind,
		amount: 100,
		outstanding: kind === "closed" ? 100 : kind === "open" ? 50 : 0,
		...overrides,
	};
}

/** The user's mockup: four cards A–D, cash cut ~Dec 22, Dec 30 + Jan 30. */
function mockupSummary(
	overrides: Partial<SafeSpendingSummary> = {},
): SafeSpendingSummary {
	return summaryFixture({
		cashAsOf: "2026-12-22",
		nextPaycheck: "2026-12-30",
		cash: {
			dueItems: [],
			available: 392,
			paycheckToday: null,
			dueBeforeNextPaycheck: 91.08,
			spare: 300.92,
		},
		effectiveCardAccountIds: ["card-a", "card-b", "card-c", "card-d"],
		paychecks: [
			paycheck({
				date: "2026-12-30",
				received: false,
				left: -1297.12,
				savingsGoal: 500,
				bills: [
					bill({
						id: "housing",
						name: "housing",
						date: "2026-12-31",
						amount: 3963.57,
						status: "unpaid",
					}),
				],
				statements: [
					statement(
						"card-b",
						"2026-11-20",
						"2026-12-19",
						"closed",
						"2026-12-30",
					),
					statement("card-d", "2026-11-28", "2026-12-27", "open", "2026-12-30"),
					statement(
						"card-a",
						"2026-11-18",
						"2026-12-17",
						"closed",
						"2026-12-30",
					),
					statement(
						"card-c",
						"2026-11-06",
						"2026-12-05",
						"closed",
						"2026-12-30",
					),
				],
			}),
			paycheck({
				date: "2027-01-30",
				received: false,
				left: 2588.68,
				savingsGoal: 500,
				statements: [
					statement("card-b", "2026-12-20", "2027-01-19", "open", "2027-01-30"),
					statement(
						"card-d",
						"2026-12-28",
						"2027-01-27",
						"scheduled",
						"2027-01-30",
					),
					statement("card-a", "2026-12-18", "2027-01-17", "open", "2027-01-30"),
					statement("card-c", "2026-12-06", "2027-01-05", "open", "2027-01-30"),
				],
			}),
		],
		...overrides,
	});
}

const mockupAccounts = [
	account({ id: "card-a", name: "Card A", kind: "credit_card" }),
	account({ id: "card-b", name: "Card B", kind: "credit_card" }),
	account({ id: "card-c", name: "Card C", kind: "credit_card" }),
	account({ id: "card-d", name: "Card D", kind: "credit_card" }),
];

describe("safe spending per-paycheck card cycles", () => {
	it("uses each card's own color; missing accounts use a credit-card glyph, not an external arrow", () => {
		const coloredAccounts = mockupAccounts.map((account, index) => ({
			...account,
			color: `#${(index + 1).toString(16).repeat(6)}`.slice(0, 7),
			recognizedBusinessKey: undefined,
		}));
		const html = renderToStaticMarkup(
			<SafeSpendingBudget
				summary={mockupSummary()}
				accounts={coloredAccounts}
			/>,
		);
		const start = html.indexOf('data-testid="card-cycle-card-d-2026-12-27"');
		const row = html.slice(start, html.indexOf("</li>", start));
		expect(row).toContain("--account-color:#444444");
		expect(row).toContain("lucide-credit-card");

		const missingHtml = renderToStaticMarkup(
			<SafeSpendingBudget summary={mockupSummary()} accounts={[]} />,
		);
		const missingStart = missingHtml.indexOf(
			'data-testid="card-cycle-card-d-2026-12-27"',
		);
		const missingRow = missingHtml.slice(
			missingStart,
			missingHtml.indexOf("</li>", missingStart),
		);
		expect(missingRow).toContain("card-d"); // raw id as name
		expect(missingRow).toContain("lucide-credit-card");
		expect(missingRow).not.toContain("lucide-arrow-up-right");
		expect(missingRow).not.toContain("lucide-arrow-down-left");
	});

	// Forecast-cash notes shared with the rest of the card.
	it("shows a negative spare as short with the danger note kept separate", () => {
		const html = render({
			cash: {
				dueItems: [],
				available: 392,
				paycheckToday: null,
				dueBeforeNextPaycheck: 491.08,
				spare: -99.08,
			},
			forecastCashRoom: -50,
		});
		expect(html).toContain('data-testid="spare-cash">Short by $99.08');
		expect(html).not.toContain("Drops to");
		expect(html).not.toContain("before a later payment");
	});

	it("shows unknown cash without a zero, keeps the slot Unavailable, and explains the missing baseline in a note", () => {
		const html = render({
			cash: {
				dueItems: [],
				available: null,
				paycheckToday: null,
				dueBeforeNextPaycheck: null,
				spare: null,
			},
			reasons: ["cash-baseline-missing"],
		});
		expect(html).toContain('data-testid="spare-cash">Unavailable');
		expect(html).toContain(
			"Cash is unknown because a selected cash account has no balance check, so add a balance check for that account.",
		);
		expect(html).toContain(
			'Cash Unavailable · Due before <time dateTime="2026-11-30">Nov 30</time> Unavailable',
		);
	});

	it("shows today's paycheck in the cash line when one lands today", () => {
		const html = render({
			nextPaycheck: "2026-12-30",
			cash: {
				dueItems: [],
				available: 392,
				paycheckToday: 7449.65,
				dueBeforeNextPaycheck: 6854.13,
				spare: 987.52,
			},
		});
		expect(html).toContain(
			'Cash $392.00 · Today&#x27;s paycheck $7,449.65 · Due before <time dateTime="2026-12-30">Dec 30</time> $6,854.13',
		);
	});

	it("reads Unknown when the next paycheck is unknown", () => {
		const html = render({
			cash: {
				dueItems: [],
				available: 392,
				paycheckToday: null,
				dueBeforeNextPaycheck: 91.08,
				spare: 300.92,
			},
			nextPaycheck: null,
		});
		expect(html).toContain("Due before next paycheck $91.08");
	});

	it("shows Drops to when spare is known and the timeline low is a lower negative", () => {
		const html = render({ forecastCashRoom: -20 });
		expect(html).toContain("Drops to −$20.00 before a later payment");
		expect(html).not.toContain("Short by $20.00 before a scheduled payment");
	});

	it("shows Short by when spare is unknown and the timeline low is negative", () => {
		const html = render({
			cash: {
				...summaryFixture().cash!,
				available: null,
				spare: null,
			},
			forecastCashRoom: -80,
		});
		expect(html).toContain('data-testid="spare-cash">Unavailable');
		expect(html).toContain("Short by $80.00 before a scheduled payment");
		expect(html).not.toContain("Drops to");
	});

	it("hides the timeline note for a positive low below spare cash", () => {
		const html = render({ forecastCashRoom: 100 });
		expect(html).not.toContain("Drops to");
		expect(html).not.toContain("before a later payment");
		expect(html).not.toContain("before a scheduled payment");
	});

	it("hides the timeline note when the low equals spare cash; shows only the headline", () => {
		const equal = render({
			cash: {
				dueItems: [],
				spare: -100,
				available: 100,
				paycheckToday: null,
				dueBeforeNextPaycheck: 200,
			},
			forecastCashRoom: -100,
		});
		expect(equal).toContain('data-testid="spare-cash">Short by $100.00');
		expect(equal).not.toContain("Drops to");
		expect(equal).not.toContain("before a later payment");
		expect((equal.match(/Short by \$100\.00/g) ?? []).length).toBe(1);
	});

	it("shows Drops to when the timeline low is below spare cash", () => {
		const html = render({
			cash: {
				dueItems: [],
				spare: 300,
				available: 300,
				paycheckToday: null,
				dueBeforeNextPaycheck: 0,
			},
			forecastCashRoom: -50,
		});
		expect(html).toContain("Drops to −$50.00 before a later payment");
	});
});

describe("safe spending per-paycheck bills", () => {
	describe("itemized bill date cutoff", () => {
		it("rolls December cashAsOf to January 1: hides 2027-01-01, shows 2026-12-31", () => {
			const html = render({
				cashAsOf: "2026-12-17",
				paychecks: [
					paycheck({
						date: "2026-12-30",
						statements: [
							statement(
								"card-a",
								"2026-11-18",
								"2026-12-17",
								"open",
								"2026-12-30",
							),
						],
						bills: [
							bill({
								id: "dec-31-bill",
								name: "December bill",
								date: "2026-12-31",
							}),
							bill({
								id: "jan-1-bill",
								name: "January bill",
								date: "2027-01-01",
							}),
						],
					}),
				],
			});
			expect(html).toContain('data-testid="paycheck-bill-dec-31-bill"');
			expect(html).not.toContain('data-testid="paycheck-bill-jan-1-bill"');
		});

		it("does not filter when cashAsOf is missing or unparseable", () => {
			const paychecks = [
				paycheck({
					date: "2026-11-30",
					statements: [
						statement(
							"card-a",
							"2026-10-18",
							"2026-11-17",
							"open",
							"2026-11-30",
						),
					],
					bills: [bill({ id: "far-future", date: "2030-01-01" })],
				}),
			];
			for (const cashAsOf of [undefined, "", "not-a-date", "2026-02-30"]) {
				const summary = summaryFixture({ paychecks });
				(summary as { cashAsOf?: string }).cashAsOf = cashAsOf;
				const html = renderToStaticMarkup(
					<SafeSpendingBudget summary={summary} accounts={accounts} />,
				);
				expect(html).toContain('data-testid="paycheck-bill-far-future"');
			}
		});
	});
});

describe("safe spending paycheck budget spare-cash block", () => {
	it("renders the November fixture cash check", () => {
		const html = render();
		expect(html).toContain("Spare cash");
		expect(html).toContain('data-testid="spare-cash">$300.92');
		expect(html).toContain(
			'Cash $392.00 · Due before <time dateTime="2026-11-30">Nov 30</time> $91.08',
		);
		expect(html).toContain("Nov 30 paycheck");
		expect(html).not.toContain("—");
	});

	it("labels the Spare cash source with the latest received paycheck", () => {
		const html = render({
			paychecks: [
				paycheck({
					date: "2026-09-30",
					received: true,
				}),
				paycheck({
					date: "2026-10-30",
					received: true,
				}),
				paycheck({ date: "2026-11-30", received: false }),
			],
		});
		const top = topSection(html);
		// latest published paycheck with received: true, not the last entry
		expect(top).toContain("From the");
		expect(top).toContain('<time dateTime="2026-10-30">Oct 30</time>');
		expect(top).not.toContain("Sep 30 paycheck");
		// Spare cash source label + formatted date
		expect(top).toContain("From the <time");
		expect(top).toMatch(/From the <time[^>]*>Oct 30<\/time> paycheck/);
	});

	it("omits the Spare cash source label and bills in the top block when no paycheck has been received", () => {
		const html = render({
			paychecks: [
				paycheck({
					date: "2026-11-30",
					received: false,
					bills: [bill({ name: "rent", amount: 100 })],
					billsScheduled: 100,
				}),
				paycheck({ date: "2026-12-30", received: false }),
			],
			cash: {
				dueItems: [],
				available: 500,
				paycheckToday: null,
				dueBeforeNextPaycheck: 100,
				spare: 400,
			},
		});
		const top = topSection(html);
		expect(top).not.toContain("From the");
		expect(top).not.toContain("paycheck-bill-");
		expect(top).not.toContain("Bills paid");
		expect(top).not.toContain("Bills scheduled");
		expect(top).not.toContain("rent");
	});

	it("lists the received paycheck's bills once when it is shown", () => {
		const html = render({
			paychecks: [
				paycheck({
					date: "2026-10-30",
					received: true,
					statements: [
						statement(
							"card-a",
							"2026-09-18",
							"2026-10-17",
							"open",
							"2026-10-30",
						),
					],
					billsPaid: 50,
					bills: [
						bill({
							id: "paid-rent",
							name: "rent",
							amount: 50,
							status: "paid",
						}),
					],
				}),
			],
		});
		const top = topSection(html);
		expect(top).toContain("From the");
		expect(top).not.toContain("paycheck-bill-");
		expect(html.match(/data-testid="paycheck-bill-paid-rent"/g)).toHaveLength(
			1,
		);
		const leftAt = html.indexOf("Left for card spending");
		expect(leftAt).toBeGreaterThan(-1);
		expect(
			html.indexOf('data-testid="paycheck-bill-paid-rent"'),
		).toBeGreaterThan(leftAt);
	});

	it("never shows the received paycheck's card statements in the top block", () => {
		const html = render({
			paychecks: [
				paycheck({
					date: "2026-10-30",
					received: true,
					statements: [
						{
							cardAccountId: "card-a",
							start: "2026-09-18",
							close: "2026-10-17",
							amount: 999,
							kind: "closed",
							outstanding: 0,
						},
						{
							cardAccountId: "card-a",
							start: "2026-09-18",
							close: "2026-10-17",
							amount: 0,
							kind: "open",
							outstanding: 0,
						},
					],
				}),
				paycheck({ date: "2026-11-30", received: false }),
			],
		});
		const top = topSection(html);
		expect(top).not.toContain("paycheck-statement-");
		expect(top).not.toContain("Card A");
		expect(top).not.toContain("$999.00");
		// shown paychecks render their own statements separately
		expect(html).toContain("Left for card spending");
	});
});
