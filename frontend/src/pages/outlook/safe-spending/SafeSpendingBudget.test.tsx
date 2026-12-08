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

/** The Spare cash reserve block, separated from the paycheck section below. */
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
	payoffDate: string,
	overrides: Partial<SafeSpendingPaycheckStatement> = {},
): SafeSpendingPaycheckStatement {
	return {
		cardAccountId,
		start,
		close,
		kind,
		payoffDate,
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
		cash: {
			dueItems: [],
			available: 392,
			paycheckToday: null,
			nextPaycheck: "2026-12-30",
			dueBeforeNextPaycheck: 91.08,
			spare: 300.92,
		},
		effectiveCardAccountIds: ["card-a", "card-b", "card-c", "card-d"],
		paychecks: [
			paycheck({
				date: "2026-12-30",
				periodEnd: "2027-01-29",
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
				periodEnd: "2027-02-27",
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
	it("renders the mockup scenario in exact per-paycheck order", () => {
		const html = renderToStaticMarkup(
			<SafeSpendingBudget
				summary={mockupSummary()}
				accounts={mockupAccounts}
			/>,
		);
		// Spare cash stays at the top.
		expect(html).toContain('data-testid="spare-cash">$300.92');
		expect(html.indexOf('data-testid="spare-cash"')).toBeLessThan(
			html.indexOf('aria-label="Dec 30 paycheck"'),
		);
		const ids = [
			...html.matchAll(/data-testid="(card-cycle-[^"]+|paycheck-left-[^"]+)"/g),
		].map((match) => match[1]);
		expect(ids).toEqual([
			"paycheck-left-2026-12-30",
			"card-cycle-card-d-2026-12-27",
			"paycheck-left-2027-01-30",
			"card-cycle-card-c-2027-01-05",
			"card-cycle-card-a-2027-01-17",
			"card-cycle-card-b-2027-01-19",
		]);
		expect(html).not.toContain("Closed Dec 5");
		expect(html).not.toContain("Closed Dec 17");
		expect(html).not.toContain("Closed Dec 19");
		expect(html).not.toContain("Paid");
		expect(html).not.toContain("Upcoming");
		expect(html).not.toContain("Open ·");
		expect(html).not.toContain("Starts Dec 28");
		expect(html).not.toContain("card-cycle-card-a-2026-12-17");
		expect(html).not.toContain("card-cycle-card-d-2027-01-27");
		// List semantics and exact PaycheckSection-style header.
		expect(html).toContain("<ul");
		expect(html).toContain("<li");
		expect(html).toContain('aria-label="Dec 30 paycheck"');
		expect(html).toContain(
			'<h3 class="m-0 text-sm font-semibold">Dec 30 paycheck</h3>',
		);
		expect(html).toContain(
			'<h3 class="m-0 text-sm font-semibold">Jan 30 paycheck</h3>',
		);
		expect(html).not.toContain("paycheck-amount-");
		expect(html).toContain("Left for card spending");
		expect(html).toContain("Savings goal");
		// Left for card spending shows room before the goal; danger only
		// when income itself is short.
		expect(html).toContain(
			'class="tabular-nums text-danger-text" data-testid="paycheck-left-2026-12-30">−$797.12',
		);
		expect(html).toContain('data-testid="paycheck-left-2027-01-30">$3,088.68');
		// Savings goal status: full goal kept in normal tone when spending
		// stays inside income; Missed in danger tone past income + goal.
		expect(html).toContain(
			'class="tabular-nums text-danger-text" data-testid="paycheck-goal-status-2026-12-30">Missed',
		);
		expect(html).toContain(
			'class="tabular-nums" data-testid="paycheck-goal-status-2027-01-30">$500.00 kept',
		);
	});

	it("renders partly-kept savings goal in warning tone while card spending stays affordable", () => {
		const html = render({
			effectiveCardAccountIds: [],
			paychecks: [
				paycheck({
					date: "2026-12-30",
					periodEnd: "2027-01-29",
					received: false,
					left: -300,
					savingsGoal: 500,
					statements: [
						statement(
							"card-a",
							"2026-11-18",
							"2026-12-17",
							"open",
							"2026-12-30",
						),
					],
					bills: [],
				}),
			],
		});
		expect(html).toContain(
			'class="tabular-nums" data-testid="paycheck-left-2026-12-30">$200.00',
		);
		expect(html).toContain(
			'class="tabular-nums text-warning-text" data-testid="paycheck-goal-status-2026-12-30">$200.00 of $500.00 kept',
		);
		expect(html).not.toContain(
			'class="tabular-nums text-danger-text" data-testid="paycheck-left-2026-12-30"',
		);
	});

	it("renders AccountEntry account icon + name captioned with cycle dates", () => {
		const html = renderToStaticMarkup(
			<SafeSpendingBudget
				summary={mockupSummary()}
				accounts={mockupAccounts}
			/>,
		);
		const start = html.indexOf('data-testid="card-cycle-card-d-2026-12-27"');
		expect(start).toBeGreaterThan(-1);
		const row = html.slice(start, html.indexOf("</li>", start));
		expect(row).toContain("Card D");
		expect(row).toContain("Nov 28 – Dec 27");
		expect(row).toContain("lucide-credit-card");
		expect(row).not.toContain("Dec 30 paycheck"); // no per-row paycheck name
		expect(row).not.toContain("$3,963.57"); // no per-cycle amounts
		expect(row).not.toContain("Open");
		expect(row).not.toContain("Closed");
		expect(row).not.toContain("Paid");
		expect(row).not.toContain("Upcoming");
	});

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

	it("reads Unavailable when left is null", () => {
		const summary = mockupSummary();
		const paychecks = (summary.paychecks ?? []).map((paycheck, index) =>
			index === 0 ? { ...paycheck, left: null } : paycheck,
		);
		const html = renderToStaticMarkup(
			<SafeSpendingBudget
				summary={{ ...summary, paychecks }}
				accounts={mockupAccounts}
			/>,
		);
		expect(html).toContain(
			'data-testid="paycheck-left-2026-12-30">Unavailable',
		);
		expect(html).toContain(
			'data-testid="paycheck-goal-status-2026-12-30">Unavailable',
		);
		expect(html).not.toContain(
			'data-testid="paycheck-left-2026-12-30">−$797.12',
		);
	});

	it("renders proven zero left as $0.00 and never as a status", () => {
		const summary = mockupSummary();
		const paychecks = (summary.paychecks ?? []).map((paycheck, index) =>
			index === 0 ? { ...paycheck, left: 0, savingsGoal: 0 } : paycheck,
		);
		const html = renderToStaticMarkup(
			<SafeSpendingBudget
				summary={{ ...summary, paychecks }}
				accounts={mockupAccounts}
			/>,
		);
		expect(html).toContain('data-testid="paycheck-left-2026-12-30">$0.00');
		expect(html).not.toContain(
			'data-testid="paycheck-left-2026-12-30">Unavailable',
		);
	});

	it("shows no paycheck sections when no tracked cards", () => {
		const html = render({
			effectiveCardAccountIds: [],
			paychecks: [
				paycheck({ date: "2026-12-30", received: true }),
				paycheck({ date: "2027-01-30", received: false, left: null }),
			],
		});
		const ids = [
			...html.matchAll(/data-testid="(card-cycle-[^"]+|paycheck-left-[^"]+)"/g),
		].map((match) => match[1]);
		expect(ids).toEqual([]);
		expect(html).not.toContain("Dec 30 paycheck");
		expect(html).not.toContain("Jan 30 paycheck");
		// Spare cash stays.
		expect(html).toContain('data-testid="spare-cash"');
	});

	it("a received paycheck with bills but no open cycles is not on the card", () => {
		const html = render({
			cashAsOf: "2026-12-22",
			effectiveCardAccountIds: ["card-a"],
			cash: {
				dueItems: [],
				available: 392,
				paycheckToday: null,
				nextPaycheck: "2026-12-30",
				dueBeforeNextPaycheck: 10,
				spare: 382,
			},
			paychecks: [
				paycheck({
					date: "2026-11-30",
					periodEnd: "2026-12-29",
					received: true,
					statements: [
						statement(
							"card-a",
							"2026-10-18",
							"2026-11-17",
							"closed",
							"2026-11-30",
							{ outstanding: 0 },
						),
					],
					bills: [bill({ id: "received-bill", name: "received bill" })],
					left: 100,
				}),
			],
		});
		expect(html).not.toContain("Nov 30 paycheck");
		expect(html).not.toContain('data-testid="paycheck-left-2026-11-30"');
		expect(html).not.toContain('data-testid="paycheck-bill-received-bill"');
		expect(html).toContain('data-testid="spare-cash"');
		// Bills on dropped paychecks still count in Due before.
		expect(html).toContain("Due before Dec 30 · $10.00");
	});

	it("the next paycheck without open cycles is not on the card", () => {
		const html = render({
			cashAsOf: "2026-12-22",
			effectiveCardAccountIds: ["card-a"],
			paychecks: [
				paycheck({ date: "2026-12-30", received: false, statements: [] }),
			],
		});
		expect(html).not.toContain("Dec 30 paycheck");
		expect(html).not.toContain('data-testid="paycheck-left-2026-12-30"');
		expect(html).toContain('data-testid="spare-cash"');
	});

	it("a paycheck between two open-paying paychecks without open cycles is not on the card", () => {
		const html = render({
			cashAsOf: "2026-12-22",
			effectiveCardAccountIds: ["card-a"],
			paychecks: [
				paycheck({
					date: "2026-12-30",
					periodEnd: "2027-01-29",
					received: false,
					statements: [
						statement(
							"card-a",
							"2026-11-18",
							"2026-12-17",
							"open",
							"2026-12-30",
						),
					],
				}),
				paycheck({
					date: "2027-01-30",
					periodEnd: "2027-02-27",
					received: false,
					statements: [],
					bills: [bill({ id: "middle-bill", name: "middle bill" })],
				}),
				paycheck({
					date: "2027-02-28",
					received: false,
					statements: [
						statement(
							"card-a",
							"2027-01-18",
							"2027-02-17",
							"open",
							"2027-02-28",
						),
					],
				}),
			],
		});
		expect(html).toContain("Dec 30 paycheck");
		expect(html).toContain("Feb 28 paycheck");
		expect(html).not.toContain("Jan 30 paycheck");
		expect(html).not.toContain('data-testid="paycheck-left-2027-01-30"');
		expect(html).not.toContain('data-testid="paycheck-bill-middle-bill"');
	});

	it("no open cycles anywhere → no paycheck sections", () => {
		const html = render({
			cashAsOf: "2026-12-22",
			effectiveCardAccountIds: ["card-a"],
			paychecks: [
				paycheck({
					date: "2026-12-30",
					received: false,
					statements: [
						statement(
							"card-a",
							"2026-11-18",
							"2026-12-17",
							"closed",
							"2026-12-30",
							{ outstanding: 0 },
						),
					],
					bills: [bill({ id: "closed-only", name: "closed only" })],
				}),
			],
		});
		const ids = [
			...html.matchAll(/data-testid="(card-cycle-[^"]+|paycheck-left-[^"]+)"/g),
		].map((match) => match[1]);
		expect(ids).toEqual([]);
		expect(html).not.toContain("Dec 30 paycheck");
		expect(html).not.toContain('data-testid="paycheck-bill-closed-only"');
		expect(html).toContain('data-testid="spare-cash"');
	});

	// Forecast-cash notes shared with the rest of the card.
	it("shows a negative spare as short with the danger note kept separate", () => {
		const html = render({
			cash: {
				dueItems: [],
				available: 392,
				paycheckToday: null,
				nextPaycheck: "2026-11-30",
				dueBeforeNextPaycheck: 491.08,
				spare: -99.08,
			},
			forecastCashRoom: -50,
		});
		expect(html).toContain('data-testid="spare-cash">Short by $99.08');
		expect(html).not.toContain("Drops to");
		expect(html).not.toContain("before a later payment");
	});

	it("shows unknown cash without a zero and names a missing baseline", () => {
		const html = render({
			cash: {
				dueItems: [],
				available: null,
				paycheckToday: null,
				nextPaycheck: "2026-11-30",
				dueBeforeNextPaycheck: null,
				spare: null,
			},
			reasons: ["cash-baseline-missing"],
		});
		expect(html).toContain('data-testid="spare-cash">Cash balance missing');
		expect(html).toContain(
			'Cash Unavailable · Due before <time dateTime="2026-11-30">Nov 30</time> Unavailable',
		);
	});

	it("shows today's paycheck in the cash line when one lands today", () => {
		const html = render({
			cash: {
				dueItems: [],
				available: 392,
				paycheckToday: 7449.65,
				nextPaycheck: "2026-12-30",
				dueBeforeNextPaycheck: 6854.13,
				spare: 987.52,
			},
		});
		expect(html).toContain("Cash $392.00 · Today&#x27;s paycheck $7,449.65");
		expect(html).toContain("Due before Dec 30 · $6,854.13");
	});

	it("reads Unknown when the next paycheck is unknown", () => {
		const html = render({
			cash: {
				dueItems: [],
				available: 392,
				paycheckToday: null,
				nextPaycheck: null,
				dueBeforeNextPaycheck: 91.08,
				spare: 300.92,
			},
			nextPaycheck: null,
		});
		expect(html).toContain("Due before next paycheck · $91.08");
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
				nextPaycheck: null,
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
				nextPaycheck: null,
				dueBeforeNextPaycheck: 0,
			},
			forecastCashRoom: -50,
		});
		expect(html).toContain("Drops to −$50.00 before a later payment");
	});
});

describe("safe spending per-paycheck bills", () => {
	it("renders bills for shown paychecks under their paycheck, no per-row paycheck tag", () => {
		const html = renderToStaticMarkup(
			<SafeSpendingBudget
				summary={mockupSummary()}
				accounts={mockupAccounts}
			/>,
		);
		const paycheckStart = html.indexOf('aria-label="Dec 30 paycheck"');
		expect(paycheckStart).toBeGreaterThan(-1);
		const section = html.slice(
			paycheckStart,
			html.indexOf("</section>", paycheckStart),
		);
		expect(section).toContain("Bills scheduled");
		expect(section).toContain("housing");
		expect(section).toContain("$3,963.57");
		const billAt = section.indexOf('data-testid="paycheck-bill-housing"');
		const billRow = section.slice(billAt, section.indexOf("</li>", billAt));
		expect(billRow).not.toContain("Dec 30 paycheck"); // heading already names it
	});

	it("keeps Bills scheduled / Bills paid grouping per paycheck", () => {
		const html = render({
			paychecks: [
				paycheck({
					date: "2026-11-30",
					received: false,
					statements: [
						statement(
							"card-a",
							"2026-10-18",
							"2026-11-17",
							"open",
							"2026-11-30",
						),
					],
					bills: [
						bill({ id: "gym", name: "Gym", amount: 30, status: "unpaid" }),
						bill({
							id: "insurance",
							name: "Insurance",
							amount: 210.75,
							status: "paid",
						}),
					],
				}),
			],
		});
		const paycheckStart = html.indexOf('aria-label="Nov 30 paycheck"');
		const section = html.slice(
			paycheckStart,
			html.indexOf("</section>", paycheckStart),
		);
		expect(section).toContain("Bills scheduled");
		expect(section).toContain("Bills paid");
		expect(section).toContain('data-testid="paycheck-bill-gym"');
		expect(section).toContain('data-testid="paycheck-bill-insurance"');
	});

	it("renders no bill rows before 'Left for card spending'", () => {
		const html = render({
			paychecks: [
				paycheck({
					date: "2026-11-30",
					periodEnd: "2026-12-29",
					statements: [
						statement(
							"card-a",
							"2026-10-18",
							"2026-11-17",
							"open",
							"2026-11-30",
						),
					],
					bills: [
						bill({ id: "order-bill", name: "Order bill", date: "2026-11-21" }),
					],
				}),
			],
		});
		const leftAt = html.indexOf("Left for card spending");
		const firstBillAt = html.indexOf("paycheck-bill-");
		expect(leftAt).toBeGreaterThan(-1);
		expect(firstBillAt).toBeGreaterThan(leftAt);
	});

	it("a latest received paycheck with bills but no open cycles is not on the card", () => {
		const html = render({
			cashAsOf: "2026-11-17",
			paychecks: [
				paycheck({
					date: "2026-10-30",
					periodEnd: "2026-11-29",
					received: true,
					bills: [
						bill({
							id: "received-nov-bill",
							name: "received November bill",
							date: "2026-11-30",
						}),
					],
				}),
				paycheck({ date: "2026-11-30", periodEnd: "2026-12-29" }),
			],
		});
		expect(html.match(/data-testid="paycheck-bill-received-nov-bill"/g)).toBe(
			null,
		);
		expect(html).not.toContain('aria-label="Oct 30 paycheck"');
	});

	describe("itemized bill date cutoff", () => {
		it("shows a bill on 2026-11-30 and hides a bill on 2026-12-01", () => {
			const html = render({
				cashAsOf: "2026-11-17",
				paychecks: [
					paycheck({
						date: "2026-11-30",
						periodEnd: "2026-12-29",
						statements: [
							statement(
								"card-a",
								"2026-10-18",
								"2026-11-17",
								"open",
								"2026-11-30",
							),
						],
						bills: [
							bill({
								id: "nov-30-bill",
								name: "November bill",
								date: "2026-11-30",
							}),
							bill({
								id: "dec-1-bill",
								name: "December bill",
								date: "2026-12-01",
							}),
						],
					}),
				],
			});
			expect(html).toContain('data-testid="paycheck-bill-nov-30-bill"');
			expect(html).not.toContain('data-testid="paycheck-bill-dec-1-bill"');
		});

		it("rolls December cashAsOf to January 1: hides 2027-01-01, shows 2026-12-31", () => {
			const html = render({
				cashAsOf: "2026-12-17",
				paychecks: [
					paycheck({
						date: "2026-12-30",
						periodEnd: "2027-01-29",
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

		it("applies the cutoff to received paycheck bills", () => {
			const html = render({
				cashAsOf: "2026-11-17",
				paychecks: [
					paycheck({
						date: "2026-10-30",
						periodEnd: "2026-11-29",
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
						bills: [
							bill({
								id: "received-nov-bill",
								name: "received November bill",
								date: "2026-11-30",
							}),
							bill({
								id: "received-dec-bill",
								name: "received December bill",
								date: "2026-12-01",
							}),
						],
					}),
					paycheck({ date: "2026-11-30", periodEnd: "2026-12-29" }),
				],
			});
			expect(html).toContain('data-testid="paycheck-bill-received-nov-bill"');
			expect(html).not.toContain(
				'data-testid="paycheck-bill-received-dec-bill"',
			);
		});

		it("does not filter when cashAsOf is missing or unparseable", () => {
			const paychecks = [
				paycheck({
					date: "2026-11-30",
					periodEnd: "2026-12-29",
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

		it("renders no bill rows when every row falls on or after the cutoff", () => {
			const html = render({
				cashAsOf: "2026-11-17",
				paychecks: [
					paycheck({
						date: "2026-11-30",
						periodEnd: "2026-12-29",
						statements: [
							statement(
								"card-a",
								"2026-10-18",
								"2026-11-17",
								"open",
								"2026-11-30",
							),
						],
						bills: [
							bill({ id: "jan-bill", date: "2026-12-01" }),
							bill({ id: "feb-bill", date: "2027-02-01" }),
						],
					}),
				],
			});
			// paycheck header stays; no bill rows render
			expect(html).toContain("Nov 30 paycheck");
			expect(html).not.toContain("paycheck-bill-");
			expect(html).not.toContain("Bills scheduled");
			expect(html).not.toContain("Bills paid");
		});
	});
});

describe("safe spending paycheck budget spare-cash reserve block", () => {
	it("renders the November fixture cash check", () => {
		const html = render();
		expect(html).toContain("Spare cash");
		expect(html).toContain('data-testid="spare-cash">$300.92');
		expect(html).toContain("Cash $392.00");
		expect(html).toContain("Due before Nov 30 · $91.08");
		expect(html).toContain("Nov 30 paycheck");
		expect(html).not.toContain("—");
	});

	it("labels the reserve source with the latest received paycheck", () => {
		const html = render({
			paychecks: [
				paycheck({
					date: "2026-09-30",
					periodEnd: "2026-10-29",
					received: true,
				}),
				paycheck({
					date: "2026-10-30",
					periodEnd: "2026-11-29",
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
		// reserve label + formatted date
		expect(top).toContain("From the <time");
		expect(top).toMatch(/From the <time[^>]*>Oct 30<\/time> paycheck/);
	});

	it("omits the reserve-source label and bills in the top block when no paycheck has been received", () => {
		const html = render({
			paychecks: [
				paycheck({
					date: "2026-11-30",
					received: false,
					bills: [bill({ name: "rent", amount: 100 })],
					billsScheduled: 100,
					billsTotal: 100,
				}),
				paycheck({ date: "2026-12-30", received: false }),
			],
			cash: {
				dueItems: [],
				available: 500,
				paycheckToday: null,
				nextPaycheck: "2026-11-30",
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

	it("shows the received paycheck's bills paid and bills scheduled", () => {
		const html = render({
			paychecks: [
				paycheck({
					date: "2026-10-30",
					periodEnd: "2026-11-29",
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
					billsScheduled: 100,
					billsTotal: 150,
					bills: [
						bill({
							id: "paid-rent",
							name: "rent",
							amount: 50,
							status: "paid",
						}),
						bill({
							id: "scheduled-water",
							name: "water",
							amount: 100,
							status: "unpaid",
							date: "2026-11-21",
						}),
					],
				}),
				paycheck({ date: "2026-11-30", received: false }),
			],
		});
		const top = topSection(html);
		// no bill rows in the spare-cash block; no bills render before
		// "Left for card spending"
		expect(top).not.toContain("paycheck-bill-");
		expect(html).toContain("Bills paid");
		expect(html).toContain("Bills scheduled");
		expect(html).toContain('data-testid="paycheck-bill-paid-rent"');
		expect(html).toContain('data-testid="paycheck-bill-scheduled-water"');
		expect(html).toContain("rent");
		expect(html).toContain("water");
		// the received paycheck's bills render after "Left for card
		// spending", exactly once
		const leftAt = html.indexOf("Left for card spending");
		expect(leftAt).toBeGreaterThan(-1);
		expect(
			html.indexOf('data-testid="paycheck-bill-paid-rent"'),
		).toBeGreaterThan(leftAt);
		expect(html.match(/data-testid="paycheck-bill-paid-rent"/g)).toHaveLength(
			1,
		);
		expect(
			html.match(/data-testid="paycheck-bill-scheduled-water"/g),
		).toHaveLength(1);
	});

	it("lists the received paycheck's bills once when it is shown", () => {
		const html = render({
			paychecks: [
				paycheck({
					date: "2026-10-30",
					periodEnd: "2026-11-29",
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
					billsTotal: 50,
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
					periodEnd: "2026-11-29",
					received: true,
					statements: [
						{
							cardAccountId: "card-a",
							start: "2026-09-18",
							close: "2026-10-17",
							payoffDate: "2026-10-30",
							amount: 999,
							kind: "closed",
							outstanding: 0,
						},
						{
							cardAccountId: "card-a",
							start: "2026-09-18",
							close: "2026-10-17",
							payoffDate: "2026-10-30",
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

	it("draws a segmented bar splitting cash now into due and spare cash", () => {
		const html = render({
			cash: {
				dueItems: [],
				available: 392,
				paycheckToday: null,
				nextPaycheck: "2026-11-30",
				dueBeforeNextPaycheck: 91.08,
				spare: 300.92,
			},
		});
		const top = topSection(html);
		expect(top).toContain('data-testid="spare-cash-graph"');
		// cash now is kept on the bar caption
		expect(top).toContain("Cash $392.00");
		// segment labels + exact amounts
		expect(top).toContain('data-testid="spare-cash-due">');
		expect(top).toContain("Due before Nov 30 · $91.08");
		expect(top).toContain('data-testid="spare-cash-reserve">');
		expect(top).toContain("Spare cash · $300.92");
		// bills read as stripes, reserves as dots; tones match paycheckBudgetGraph
		expect(top).toContain('data-tone="orange" data-pattern="stripes"');
		expect(top).toContain('data-tone="plum" data-pattern="dots"');
		// shares normalize against cash now
		const graph = top.slice(top.indexOf("spare-cash-graph"));
		const widths = [...graph.matchAll(/--segment-width:([0-9.]+)%/g)].map(
			(match) => Number(match[1]),
		);
		expect(widths).toHaveLength(2);
		expect(widths[0]).toBeCloseTo((91.08 / 392) * 100, 6);
		expect(widths[1]).toBeCloseTo((300.92 / 392) * 100, 6);
		expect(widths.reduce((sum, width) => sum + width, 0)).toBeCloseTo(100, 6);
		// meaningful aria label
		expect(top).toContain(
			'aria-label="Cash $392.00. Due before Nov 30 $91.08. Spare cash $300.92."',
		);
		// spare cash is never summed with left for card spending
		expect(top).not.toContain("Left for card spending");
	});

	it("adds today's paycheck to cash now when one lands today", () => {
		const html = render({
			cash: {
				dueItems: [],
				available: 392,
				paycheckToday: 7449.65,
				nextPaycheck: "2026-12-30",
				dueBeforeNextPaycheck: 6854.13,
				spare: 987.52,
			},
		});
		const top = topSection(html);
		expect(top).toContain("Cash $392.00 · Today&#x27;s paycheck $7,449.65");
		// the bar's accessible name mirrors the visible caption
		expect(top).toContain(
			'aria-label="Cash $392.00 · Today&#x27;s paycheck $7,449.65. Due before Dec 30',
		);
		const graph = top.slice(top.indexOf("spare-cash-graph"));
		const widths = [...graph.matchAll(/--segment-width:([0-9.]+)%/g)].map(
			(match) => Number(match[1]),
		);
		const pool = 392 + 7449.65;
		expect(widths[0]).toBeCloseTo((6854.13 / pool) * 100, 6);
		expect(widths[1]).toBeCloseTo((987.52 / pool) * 100, 6);
	});

	it("keeps the text caption when spare cash is negative", () => {
		const html = render({
			cash: {
				dueItems: [],
				available: 392,
				paycheckToday: null,
				nextPaycheck: "2026-11-30",
				dueBeforeNextPaycheck: 491.08,
				spare: -99.08,
			},
		});
		const top = topSection(html);
		expect(top).not.toContain("spare-cash-graph");
		expect(top).toContain(
			'Cash $392.00 · Due before <time dateTime="2026-11-30">Nov 30</time> $491.08',
		);
		// keep the shortfall reading on the primary metric
		expect(top).toContain('data-testid="spare-cash">Short by $99.08');
	});

	it("keeps the text caption when spare cash is unknown", () => {
		const html = render({
			cash: {
				dueItems: [],
				available: 392,
				paycheckToday: null,
				nextPaycheck: "2026-11-30",
				dueBeforeNextPaycheck: 91.08,
				spare: null,
			},
		});
		const top = topSection(html);
		expect(top).not.toContain("spare-cash-graph");
		expect(top).toContain(
			'Cash $392.00 · Due before <time dateTime="2026-11-30">Nov 30</time> $91.08',
		);
	});

	it("keeps the text caption when cash now is unknown", () => {
		const html = render({
			cash: {
				dueItems: [],
				available: null,
				paycheckToday: null,
				nextPaycheck: "2026-11-30",
				dueBeforeNextPaycheck: 91.08,
				spare: 300.92,
			},
		});
		const top = topSection(html);
		expect(top).not.toContain("spare-cash-graph");
		expect(top).toContain(
			'Cash Unavailable · Due before <time dateTime="2026-11-30">Nov 30</time> $91.08',
		);
	});

	it("keeps the text caption when money due before the next paycheck is unknown", () => {
		const html = render({
			cash: {
				dueItems: [],
				available: 392,
				paycheckToday: null,
				nextPaycheck: "2026-11-30",
				dueBeforeNextPaycheck: null,
				spare: 300.92,
			},
		});
		const top = topSection(html);
		expect(top).not.toContain("spare-cash-graph");
		expect(top).toContain(
			'Cash $392.00 · Due before <time dateTime="2026-11-30">Nov 30</time> Unavailable',
		);
	});
});
