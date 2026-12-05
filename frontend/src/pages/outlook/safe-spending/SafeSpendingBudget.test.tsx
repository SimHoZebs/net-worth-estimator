import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { summaryFixture } from "@/mocks/safeSpendingSummary.ts";
import { account } from "@/mocks/safeSpendingTestBuilders.ts";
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

describe("safe spending paycheck budget", () => {
	it("renders the November fixture cash check and the first paycheck", () => {
		const html = render();
		expect(html).toContain("Spare cash");
		expect(html).toContain('data-testid="spare-cash">$300.92');
		expect(html).toContain("Cash $392.00 · Due before the");
		expect(html).toContain('<time dateTime="2026-11-30">Nov 30</time>');
		expect(html).toContain("paycheck $91.08");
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
		const widths = [...html.matchAll(/--segment-width:([0-9.]+)%/g)].map(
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
		expect(html).toContain(
			"Cash $392.00 · Today&#x27;s paycheck $7,449.65 · Due before the",
		);
		expect(html).toContain('<time dateTime="2026-12-30">Dec 30</time>');
		expect(html).toContain("paycheck $6,854.13");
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
		expect(html).toContain("Due before the next paycheck $91.08");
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
});
