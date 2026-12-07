import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { summaryFixture } from "@/mocks/safeSpendingSummary.ts";
import { account, bill, paycheck } from "@/mocks/safeSpendingTestBuilders.ts";
import type { SafeSpendingSummary } from "@/api/generated/model/safeSpendingSummary.ts";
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

describe("safe spending paycheck budget", () => {
	it("renders the November fixture cash check and the first paycheck", () => {
		const html = render();
		expect(html).toContain("Spare cash");
		expect(html).toContain('data-testid="spare-cash">$300.92');
		expect(html).toContain("Cash $392.00");
		expect(html).toContain("Due before the Nov 30 paycheck · $91.08");
		expect(html).toContain("Nov 30 paycheck");
		expect(html).toContain(
			'data-testid="paycheck-amount-2026-11-30">$7,449.65',
		);
		expect(html).toContain("Left for card spending");
		expect(html).toContain('data-testid="paycheck-left-2026-11-30">$95.52');
		expect(html).toContain('data-testid="paycheck-graph-2026-11-30"');
		expect(html).toContain("Card A · $275.55");
		expect(html).toContain("Card B · $2,615.01");
		expect(html).toContain("Bills scheduled · $3,963.57");
		expect(html).toContain("Savings goal · $500.00");
		expect(html).toContain("Left · $95.52");
		// the card shows one paycheck at a time; later paychecks wait for
		// the next button
		expect(html).not.toContain("Dec 30 paycheck");
		expect(html).not.toContain("Jan 30 paycheck");
		expect(html).not.toContain("—");
	});

	it("describes the paycheck bar with exact values and draws every share", () => {
		const html = render();
		expect(html).toContain(
			'aria-label="Nov 30 paycheck $7,449.65. Card A $275.55. Card B $2,615.01. Bills scheduled $3,963.57. Savings goal $500.00. Left $95.52."',
		);
		// Scope to the paycheck bar; the spare-cash bar draws its own two shares.
		const graphStart = html.indexOf('data-testid="paycheck-graph-2026-11-30"');
		expect(graphStart).toBeGreaterThan(-1);
		const graph = html.slice(graphStart);
		const widths = [...graph.matchAll(/--segment-width:([0-9.]+)%/g)].map(
			(match) => Number(match[1]),
		);
		// Five November shares; later paychecks wait for the next button.
		expect(widths).toHaveLength(5);
		const november = widths.slice(0, 5);
		expect(november[0]).toBeCloseTo((275.55 / 7449.65) * 100, 6);
		expect(november[4]).toBeCloseTo((95.52 / 7449.65) * 100, 6);
		expect(november.reduce((sum, width) => sum + width, 0)).toBeCloseTo(100, 6);
		expect(html).toContain('data-tone="sage" data-pattern="solid"');
		expect(html).toContain('data-tone="emerald" data-pattern="hatch"');
	});

	it("suffixes a fully paid closed statement with 'paid', keeping amount as billed", () => {
		const first = summaryFixture().paychecks!.find(
			(paycheck) => paycheck.date === "2026-11-30",
		)!;
		const html = renderToStaticMarkup(
			<SafeSpendingBudget
				summary={summaryFixture({
					paychecks: [
						{
							...first,
							statements: first.statements!.map((s) => ({
								...s,
								outstanding: 0,
							})),
						},
					],
				})}
				accounts={accounts}
			/>,
		);
		// amount unchanged; the open statement keeps its bare name
		expect(html).toContain("Card A paid");
		expect(html).toContain("Card B · $2,615.01");
		expect(html).not.toContain("Card B paid");
	});

	it("orders statement segments by the effective card order", () => {
		const first = summaryFixture().paychecks!.find(
			(paycheck) => paycheck.date === "2026-11-30",
		)!;
		const html = renderToStaticMarkup(
			<SafeSpendingBudget
				summary={summaryFixture({
					effectiveCardAccountIds: ["card-b", "card-a"],
					paychecks: [
						{ ...first, statements: [...first.statements!].reverse() },
					],
				})}
				accounts={accounts}
			/>,
		);
		expect(html).toContain(
			'aria-label="Nov 30 paycheck $7,449.65. Card B $2,615.01. Card A $275.55. Bills scheduled $3,963.57. Savings goal $500.00. Left $95.52."',
		);
	});

	it("falls back to the account id when the account is gone", () => {
		const html = renderToStaticMarkup(
			<SafeSpendingBudget summary={summaryFixture()} accounts={[]} />,
		);
		expect(html).toContain("card-a · $275.55");
		expect(html).toContain("card-b · $2,615.01");
	});

	it("shows a negative spare as short with the danger note kept separate", () => {
		const html = render({
			cash: {
				available: 392,
				paycheckToday: null,
				nextPaycheck: "2026-11-30",
				dueBeforeNextPaycheck: 491.08,
				spare: -99.08,
			},
			forecastCashRoom: -50,
		});
		expect(html).toContain('data-testid="spare-cash">Short by $99.08');
		// timeline low (-50) is above spare (-99.08): no duplicate note
		expect(html).not.toContain("Drops to");
		expect(html).not.toContain("before a later payment");
	});

	it("shows unknown cash without a zero and names a missing baseline", () => {
		const html = render({
			cash: {
				available: null,
				paycheckToday: null,
				nextPaycheck: "2026-11-30",
				dueBeforeNextPaycheck: null,
				spare: null,
			},
			reasons: ["cash-baseline-missing"],
		});
		expect(html).toContain('data-testid="spare-cash">Cash balance missing');
		expect(html).toContain("Cash Unavailable · Due before the");
		expect(html).toContain("paycheck Unavailable");
	});

	it("shows today's paycheck in the cash line when one lands today", () => {
		const html = render({
			cash: {
				available: 392,
				paycheckToday: 7449.65,
				nextPaycheck: "2026-12-30",
				dueBeforeNextPaycheck: 6854.13,
				spare: 987.52,
			},
		});
		expect(html).toContain("Cash $392.00 · Today&#x27;s paycheck $7,449.65");
		expect(html).toContain("Due before the Dec 30 paycheck · $6,854.13");
	});

	it("reads Unknown when the next paycheck is unknown", () => {
		const html = render({
			cash: {
				available: 392,
				paycheckToday: null,
				nextPaycheck: null,
				dueBeforeNextPaycheck: 91.08,
				spare: 300.92,
			},
			nextPaycheck: null,
		});
		expect(html).toContain("Due before the next paycheck · $91.08");
	});

	it("draws the obligations bar with a paycheck boundary for an overdrawn left", () => {
		const html = render({
			paychecks: [
				{
					...summaryFixture().paychecks!.find(
						(paycheck) => paycheck.date === "2026-11-30",
					)!,
					left: -110,
					amount: 7244.13,
				},
			],
		});
		expect(html).toContain(
			'data-testid="paycheck-from-income-2026-11-30">$390.00',
		);
		expect(html).toContain(
			'class="tabular-nums text-danger-text" data-testid="paycheck-left-2026-11-30">−$110.00',
		);
		expect(html).toContain(
			'data-testid="paycheck-cash-low-2026-11-30">$896.44',
		);
		// the bar spans the $7,354.13 obligations with no Left segment, and
		// the legend marks the $7,244.13 paycheck amount
		expect(html).toContain('data-testid="paycheck-graph-2026-11-30"');
		expect(html).toContain("data-boundary-marker");
		expect(html).toContain("Paycheck · $7,244.13");
		expect(html).toContain(
			'aria-label="Nov 30 paycheck $7,354.13. Card A $275.55. Card B $2,615.01. Bills scheduled $3,963.57. Savings goal $500.00. Paycheck $7,244.13."',
		);
		expect(html).not.toContain('data-testid="paycheck-statement-card-a"');
	});

	it("reads the three-number row with signed values for a short paycheck", () => {
		const html = render({
			paychecks: [
				{
					...summaryFixture().paychecks!.find(
						(paycheck) => paycheck.date === "2026-11-30",
					)!,
					left: -774.32,
					savingsGoal: 725,
					cashLow: 211.3,
				},
			],
		});
		expect(html).toContain("From income");
		expect(html).toContain("After savings goal");
		expect(html).toContain("With cash");
		expect(html).toContain(
			'class="tabular-nums text-danger-text" data-testid="paycheck-from-income-2026-11-30">−$49.32',
		);
		expect(html).toContain(
			'class="tabular-nums text-danger-text" data-testid="paycheck-left-2026-11-30">−$774.32',
		);
		expect(html).toContain(
			'data-testid="paycheck-cash-low-2026-11-30">$211.30',
		);
	});

	it("reads the three-number row without a danger tone when all are positive", () => {
		const html = render();
		expect(html).toContain(
			'data-testid="paycheck-from-income-2026-11-30">$595.52',
		);
		expect(html).toContain('data-testid="paycheck-left-2026-11-30">$95.52');
		expect(html).toContain(
			'data-testid="paycheck-cash-low-2026-11-30">$896.44',
		);
		expect(html).not.toContain("text-danger-text");
	});

	it("names the three-number row from its caption", () => {
		const html = render({
			paychecks: [
				{
					...summaryFixture().paychecks!.find(
						(paycheck) => paycheck.date === "2026-11-30",
					)!,
					left: -774.32,
					savingsGoal: 725,
					cashLow: 211.3,
				},
			],
		});
		const labelledby = html.match(/aria-labelledby="([^"]+)"/);
		expect(labelledby).not.toBeNull();
		const id = labelledby![1]!;
		expect(html).toContain(`id="${id}"`);
		// the labelled element is the "Left for card spending" caption
		const captionAt = html.indexOf(`id="${id}"`);
		expect(html.slice(captionAt, captionAt + 200)).toContain(
			"Left for card spending",
		);
	});

	it("pairs each header with its value in one subgrid wrapper", () => {
		const html = render({
			paychecks: [
				{
					...summaryFixture().paychecks!.find(
						(paycheck) => paycheck.date === "2026-11-30",
					)!,
					left: -774.32,
					savingsGoal: 725,
					cashLow: 211.3,
				},
			],
		});
		const pairs: [string, string][] = [
			["From income", "paycheck-from-income-2026-11-30"],
			["After savings goal", "paycheck-left-2026-11-30"],
			["With cash", "paycheck-cash-low-2026-11-30"],
		];
		for (const [header, testId] of pairs) {
			const start = html.indexOf(header);
			const end = html.indexOf(testId);
			expect(start).toBeGreaterThan(-1);
			expect(end).toBeGreaterThan(start);
			// The dt is followed by its own dd with no wrapper boundary
			// or sibling header between them.
			const between = html.slice(start, end);
			expect(between).toContain("<dd");
			expect(between).not.toContain("</div>");
			expect(between).not.toContain("<dt");
		}
	});

	it("reads Unavailable for an unknown cash low", () => {
		const html = render({
			paychecks: [
				{
					...summaryFixture().paychecks!.find(
						(paycheck) => paycheck.date === "2026-11-30",
					)!,
					cashLow: null,
				},
			],
		});
		expect(html).toContain(
			'data-testid="paycheck-cash-low-2026-11-30">Unavailable',
		);
		expect(html).not.toContain("−$");
	});

	it("shows unknown statement and bill amounts without inventing zeros", () => {
		const first = summaryFixture().paychecks!.find(
			(paycheck) => paycheck.date === "2026-11-30",
		)!;
		const html = render({
			paychecks: [
				{
					...first,
					statements: [
						{ ...first.statements![0]!, amount: null },
						{ ...first.statements![1]!, amount: null },
					],
					billsTotal: null,
					billsPaid: null,
					billsScheduled: null,
					left: null,
				},
			],
		});
		expect(html).not.toContain('data-testid="paycheck-graph-2026-11-30"');
		expect(html).toContain(
			'data-testid="paycheck-left-2026-11-30">Unavailable',
		);
		expect(html).toContain(
			'data-testid="paycheck-from-income-2026-11-30">Unavailable',
		);
		expect(html).toContain("Card A</dt>");
		expect(html).toContain(
			'data-testid="paycheck-statement-card-a">Unavailable',
		);
		expect(html).toContain(
			'data-testid="paycheck-bills-paid-2026-11-30">Unavailable',
		);
		expect(html).toContain(
			'data-testid="paycheck-bills-scheduled-2026-11-30">Unavailable',
		);
	});

	it("renders a proven zero left as $0.00 and never as a status", () => {
		const first = summaryFixture().paychecks!.find(
			(paycheck) => paycheck.date === "2026-11-30",
		)!;
		const html = render({
			paychecks: [
				{
					...first,
					statements: [],
					billsTotal: 6949.65,
					savingsGoal: 500,
					amount: 7449.65,
					left: 0,
				},
			],
		});
		expect(html).toContain('data-testid="paycheck-left-2026-11-30">$0.00');
		expect(html).not.toContain(
			'data-testid="paycheck-left-2026-11-30">Unavailable',
		);
	});

	it("shows Drops to when spare is known and the timeline low is a lower negative", () => {
		// spare 300.92, low -20: one "Drops to" note, not a repeated Short by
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
		// spare 300.92, low 100: not a shortfall, so no danger note
		const html = render({ forecastCashRoom: 100 });
		expect(html).not.toContain("Drops to");
		expect(html).not.toContain("before a later payment");
		expect(html).not.toContain("before a scheduled payment");
	});

	it("hides the timeline note when the low equals spare cash; shows only the headline", () => {
		const equal = render({
			cash: {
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

	describe("spare-cash reserve block", () => {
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

		it("omits the reserve-source label and bills when no paycheck has been received", () => {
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

		it("lists the received paycheck's bills once when the paycheck section shows the same paycheck", () => {
			const html = render({
				paychecks: [
					paycheck({
						date: "2026-10-30",
						periodEnd: "2026-11-29",
						received: true,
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
						],
					}),
					paycheck({ date: "2026-11-30", received: false }),
				],
			});
			const top = topSection(html);
			expect(top).not.toContain("paycheck-statement-");
			expect(top).not.toContain("Card A");
			expect(top).not.toContain("$999.00");
			// bottom paycheck still renders its own statements separately
			expect(html).toContain("Left for card spending");
		});

		it("draws a segmented bar splitting cash now into due and spare cash", () => {
			const html = render({
				cash: {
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
			expect(top).toContain("Due before the Nov 30 paycheck · $91.08");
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
				'aria-label="Cash $392.00. Due before the Nov 30 paycheck $91.08. Spare cash $300.92."',
			);
			// spare cash is never summed with left for card spending
			expect(top).not.toContain("Left for card spending");
		});

		it("adds today's paycheck to cash now when one lands today", () => {
			const html = render({
				cash: {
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
				'aria-label="Cash $392.00 · Today&#x27;s paycheck $7,449.65. Due before the Dec 30 paycheck',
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
					available: 392,
					paycheckToday: null,
					nextPaycheck: "2026-11-30",
					dueBeforeNextPaycheck: 491.08,
					spare: -99.08,
				},
			});
			const top = topSection(html);
			expect(top).not.toContain("spare-cash-graph");
			expect(top).toContain("Cash $392.00 · Due before the");
			expect(top).toContain("paycheck $491.08");
			// keep the shortfall reading on the primary metric
			expect(top).toContain('data-testid="spare-cash">Short by $99.08');
		});

		it("keeps the text caption when spare cash is unknown", () => {
			const html = render({
				cash: {
					available: 392,
					paycheckToday: null,
					nextPaycheck: "2026-11-30",
					dueBeforeNextPaycheck: 91.08,
					spare: null,
				},
			});
			const top = topSection(html);
			expect(top).not.toContain("spare-cash-graph");
			expect(top).toContain("Cash $392.00 · Due before the");
			expect(top).toContain("paycheck $91.08");
		});

		it("keeps the text caption when cash now is unknown", () => {
			const html = render({
				cash: {
					available: null,
					paycheckToday: null,
					nextPaycheck: "2026-11-30",
					dueBeforeNextPaycheck: 91.08,
					spare: 300.92,
				},
			});
			const top = topSection(html);
			expect(top).not.toContain("spare-cash-graph");
			expect(top).toContain("Cash Unavailable · Due before the");
		});

		it("keeps the text caption when money due before the next paycheck is unknown", () => {
			const html = render({
				cash: {
					available: 392,
					paycheckToday: null,
					nextPaycheck: "2026-11-30",
					dueBeforeNextPaycheck: null,
					spare: 300.92,
				},
			});
			const top = topSection(html);
			expect(top).not.toContain("spare-cash-graph");
			expect(top).toContain("Cash $392.00 · Due before the");
			expect(top).toContain("paycheck Unavailable");
		});
	});

	describe("itemized bill date cutoff", () => {
		it("renders no bill rows before 'Left for card spending'", () => {
			const html = render();
			const leftAt = html.indexOf("Left for card spending");
			const firstBillAt = html.indexOf("paycheck-bill-");
			expect(leftAt).toBeGreaterThan(-1);
			expect(firstBillAt).toBeGreaterThan(leftAt);
		});

		it("hides the November fixture's 2026-12-01 housing row but keeps Bills scheduled · $3,963.57", () => {
			const html = render();
			// the November fixture (cashAsOf 2026-11-17); the Nov 30
			// paycheck's only row, housing dated 2026-12-01, hides
			expect(html).not.toContain("paycheck-bill-schedule:housing:2026-12-01");
			expect(html).not.toContain("housing");
			// hidden rows stay counted in the breakdown totals
			expect(html).toContain("Bills scheduled · $3,963.57");
		});

		it("shows a bill on 2026-11-30 and hides a bill on 2026-12-01", () => {
			const html = render({
				cashAsOf: "2026-11-17",
				paychecks: [
					paycheck({
						date: "2026-11-30",
						periodEnd: "2026-12-29",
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

		it("keeps hidden rows counted in fallback total rows when the bar cannot draw", () => {
			const html = render({
				cashAsOf: "2026-11-17",
				paychecks: [
					paycheck({
						date: "2026-11-30",
						periodEnd: "2026-12-29",
						bills: [
							bill({
								id: "hidden-scheduled",
								date: "2026-12-01",
								amount: 3963.57,
								status: "unpaid",
							}),
							bill({
								id: "hidden-paid",
								date: "2026-12-01",
								amount: 50,
								status: "paid",
							}),
						],
						billsScheduled: 3963.57,
						billsPaid: 50,
						billsTotal: 4013.57,
						left: null,
					}),
				],
			});
			expect(html).not.toContain("paycheck-bill-hidden-scheduled");
			expect(html).not.toContain("paycheck-bill-hidden-paid");
			expect(html).not.toContain('data-testid="paycheck-graph-2026-11-30"');
			expect(html).toContain(
				'data-testid="paycheck-bills-scheduled-2026-11-30">$3,963.57',
			);
			expect(html).toContain(
				'data-testid="paycheck-bills-paid-2026-11-30">$50.00',
			);
		});

		it("applies the same cutoff to the received paycheck's bills rendered after the paycheck section", () => {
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
			expect(
				html.match(/data-testid="paycheck-bill-received-nov-bill"/g),
			).toHaveLength(1);
		});

		it("does not filter when cashAsOf is missing or unparseable", () => {
			const paychecks = [
				paycheck({
					date: "2026-11-30",
					periodEnd: "2026-12-29",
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

		it("renders no groups when every row falls on or after the cutoff", () => {
			const html = render({
				cashAsOf: "2026-11-17",
				paychecks: [
					paycheck({
						date: "2026-11-30",
						periodEnd: "2026-12-29",
						bills: [
							bill({ id: "jan-bill", date: "2026-12-01" }),
							bill({ id: "feb-bill", date: "2027-02-01" }),
						],
					}),
				],
			});
			expect(html).not.toContain("paycheck-bill-");
			expect(html).not.toContain("Bills scheduled");
			expect(html).not.toContain("Bills paid");
		});
	});
});
