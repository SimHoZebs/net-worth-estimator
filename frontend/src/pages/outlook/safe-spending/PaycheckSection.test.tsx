import { render, screen, within } from "@testing-library/react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import type { SafeSpendingBill } from "@/api/generated/model/safeSpendingBill.ts";
import type { SafeSpendingPaycheck } from "@/api/generated/model/safeSpendingPaycheck.ts";
import type { SafeSpendingPaycheckStatement } from "@/api/generated/model/safeSpendingPaycheckStatement.ts";
import type { Account } from "@/domain/model.ts";
import { account } from "@/mocks/safeSpendingTestBuilders.ts";
import { summaryFixture } from "@/mocks/safeSpendingSummary.ts";
import { PaycheckSection } from "./PaycheckSection.tsx";

function bill(
	id: string,
	name: string,
	date: string,
	amount: number | null,
	status: SafeSpendingBill["status"],
): SafeSpendingBill {
	return {
		id,
		name,
		date,
		amount,
		status,
		accountId: "checking",
		scheduleId: null,
		transactionId: null,
		actualDate: null,
	};
}

function paycheck(bills: SafeSpendingBill[]): SafeSpendingPaycheck {
	return {
		date: "2026-11-30",
		amount: 7449.65,
		received: false,
		statements: [],
		billsPaid: null,
		billsScheduled: null,
		bills,
		savingsGoal: 500,
		left: null,
		cashLow: null,
		purchases: [],
		purchasesTotal: 0,
	};
}

function renderSection(bills: SafeSpendingBill[], billsVisibleBefore?: string) {
	return render(
		<PaycheckSection
			paycheck={paycheck(bills)}
			accounts={[]}
			cardOrder={[]}
			billsVisibleBefore={billsVisibleBefore}
		/>,
	);
}

describe("per-paycheck bill list", () => {
	it("lists scheduled bills then paid bills with due date, name, amount and pending marker", () => {
		renderSection([
			bill("rent", "Rent", "2026-12-14", 1200, "unpaid"),
			bill("card-hold", "Card hold", "2026-12-03", 85.5, "pending"),
			bill("gym", "Gym", "2026-12-01", 30, "unpaid"),
			bill("insurance", "Insurance", "2026-12-05", 210.75, "paid"),
		]);

		const scheduledHeading = screen.getByRole("heading", {
			name: "Bills scheduled",
		});
		const paidHeading = screen.getByRole("heading", { name: "Bills paid" });
		expect(scheduledHeading).toBeTruthy();
		expect(paidHeading).toBeTruthy();
		// Bills scheduled renders before Bills paid.
		expect(
			scheduledHeading.compareDocumentPosition(paidHeading) &
				Node.DOCUMENT_POSITION_FOLLOWING,
		).toBeTruthy();

		const scheduled = screen.getByRole("list", { name: "Bills scheduled" });
		const paid = screen.getByRole("list", { name: "Bills paid" });

		// two unpaid bills in the scheduled group, in date order as served
		expect(within(scheduled).getAllByRole("listitem")).toHaveLength(2);
		const gym = within(scheduled).getByTestId("paycheck-bill-gym");
		expect(within(gym).getByText("Dec 1")).toBeTruthy();
		expect(within(gym).getByText("Gym")).toBeTruthy();
		expect(within(gym).getByText("$30.00")).toBeTruthy();
		const rent = within(scheduled).getByTestId("paycheck-bill-rent");
		expect(within(rent).getByText("Dec 14")).toBeTruthy();
		expect(within(rent).getByText("Rent")).toBeTruthy();
		expect(within(rent).getByText("$1,200.00")).toBeTruthy();

		// one paid and one pending bill in the paid group
		expect(within(paid).getAllByRole("listitem")).toHaveLength(2);
		const insurance = within(paid).getByTestId("paycheck-bill-insurance");
		expect(within(insurance).getByText("Dec 5")).toBeTruthy();
		expect(within(insurance).getByText("Insurance")).toBeTruthy();
		expect(within(insurance).getByText("$210.75")).toBeTruthy();
		expect(within(insurance).queryByText("Pending")).toBeNull();
		const hold = within(paid).getByTestId("paycheck-bill-card-hold");
		expect(within(hold).getByText("Dec 3")).toBeTruthy();
		expect(within(hold).getByText("Card hold")).toBeTruthy();
		expect(within(hold).getByText("$85.50")).toBeTruthy();
		// pending marker on the pending row only
		expect(within(hold).getByText("Pending")).toBeTruthy();
		expect(within(scheduled).queryByText("Pending")).toBeNull();
	});

	it("omits an empty group", () => {
		renderSection([bill("rent", "Rent", "2026-12-14", 1200, "unpaid")]);
		expect(screen.getByRole("list", { name: "Bills scheduled" })).toBeTruthy();
		expect(screen.queryByRole("list", { name: "Bills paid" })).toBeNull();
		expect(screen.queryByRole("heading", { name: "Bills paid" })).toBeNull();
	});

	it("renders no list when the paycheck has no bills", () => {
		renderSection([]);
		expect(screen.queryByRole("list", { name: "Bills scheduled" })).toBeNull();
		expect(screen.queryByRole("list", { name: "Bills paid" })).toBeNull();
		expect(
			screen.queryByRole("heading", { name: "Bills scheduled" }),
		).toBeNull();
		expect(screen.queryByRole("heading", { name: "Bills paid" })).toBeNull();
	});

	it("hides bill rows on or after billsVisibleBefore when set", () => {
		renderSection(
			[
				bill("nov-30", "November bill", "2026-11-30", 30, "unpaid"),
				bill("dec-1", "December bill", "2026-12-01", 1200, "unpaid"),
				bill("dec-15", "Mid December", "2026-12-15", 85.5, "paid"),
			],
			"2026-12-01",
		);
		expect(screen.getByTestId("paycheck-bill-nov-30")).toBeTruthy();
		expect(screen.queryByTestId("paycheck-bill-dec-1")).toBeNull();
		expect(screen.queryByTestId("paycheck-bill-dec-15")).toBeNull();
		// November's row keeps Bills scheduled; nothing else was served
		expect(screen.getByRole("list", { name: "Bills scheduled" })).toBeTruthy();
		expect(screen.queryByRole("list", { name: "Bills paid" })).toBeNull();
	});

	it("hides bills dated exactly on billsVisibleBefore but shows the day before", () => {
		renderSection(
			[
				bill("before", "Before", "2026-11-30", 30, "unpaid"),
				bill("on", "On", "2026-12-01", 30, "unpaid"),
			],
			"2026-12-01",
		);
		expect(screen.getByTestId("paycheck-bill-before")).toBeTruthy();
		expect(screen.queryByTestId("paycheck-bill-on")).toBeNull();
	});

	it("renders no lists when billsVisibleBefore filters out every bill", () => {
		renderSection(
			[bill("gym", "Gym", "2026-12-01", 30, "unpaid")],
			"2026-12-01",
		);
		expect(screen.queryByRole("list", { name: "Bills scheduled" })).toBeNull();
		expect(screen.queryByRole("list", { name: "Bills paid" })).toBeNull();
		expect(
			screen.queryByRole("heading", { name: "Bills scheduled" }),
		).toBeNull();
		expect(screen.queryByRole("heading", { name: "Bills paid" })).toBeNull();
	});

	it("shows all bills when billsVisibleBefore is not set", () => {
		renderSection([
			bill("nov-30", "November bill", "2026-11-30", 30, "unpaid"),
			bill("dec-1", "December bill", "2026-12-01", 1200, "unpaid"),
			bill("far-future", "Far future", "2030-01-01", 85.5, "paid"),
		]);
		expect(screen.getByTestId("paycheck-bill-nov-30")).toBeTruthy();
		expect(screen.getByTestId("paycheck-bill-dec-1")).toBeTruthy();
		expect(screen.getByTestId("paycheck-bill-far-future")).toBeTruthy();
	});

	it("reads a null amount as Unavailable", () => {
		renderSection([
			bill("mystery", "Mystery bill", "2026-12-14", null, "unknown"),
		]);
		const row = screen.getByTestId("paycheck-bill-mystery");
		expect(within(row).getByText("Unavailable")).toBeTruthy();
		// unknown status counts as scheduled
		expect(screen.getByRole("list", { name: "Bills scheduled" })).toBeTruthy();
	});
});

describe("ported safe-spending regressions", () => {
	const accounts = [
		account({ id: "card-a", name: "Card A", kind: "credit_card" }),
		account({ id: "card-b", name: "Card B", kind: "credit_card" }),
	];
	const statement = (
		cardAccountId: string,
		start: string,
		close: string,
		kind: SafeSpendingPaycheckStatement["kind"],
		_payoffDate: string,
		overrides: Partial<SafeSpendingPaycheckStatement> = {},
	): SafeSpendingPaycheckStatement => ({
		cardAccountId,
		start,
		close,
		kind,
		amount: 100,
		outstanding: kind === "closed" ? 100 : kind === "open" ? 50 : 0,
		...overrides,
	});
	const renderPaycheck = (
		overrides: Partial<SafeSpendingPaycheck>,
		billsVisibleBefore?: string,
	) =>
		render(
			<PaycheckSection
				paycheck={{ ...paycheck([]), ...overrides }}
				accounts={accounts}
				cardOrder={["card-a", "card-b"]}
				billsVisibleBefore={billsVisibleBefore}
			/>,
		);

	it("hides the November fixture's 2026-12-01 housing row but keeps Bills scheduled · $3,963.57", () => {
		renderPaycheck(
			{
				date: "2026-11-30",
				amount: 3963.57,
				billsPaid: 0,
				billsScheduled: 3963.57,
				savingsGoal: 0,
				left: 0,
				bills: [
					bill(
						"schedule:housing:2026-12-01",
						"housing",
						"2026-12-01",
						3963.57,
						"unpaid",
					),
				],
			},
			// November 17 cash cut: itemized rows before Dec 1 are shown;
			// this Dec 1 row hides.
			"2026-12-01",
		);
		expect(
			screen.queryByTestId("paycheck-bill-schedule:housing:2026-12-01"),
		).toBeNull();
		expect(screen.queryByText("housing")).toBeNull();
		// Hidden rows stay counted in the served Bills scheduled total.
		expect(screen.getByText("Bills scheduled · $3,963.57")).toBeTruthy();
	});

	it("keeps hidden rows counted in fallback total rows when the bar cannot draw", () => {
		renderPaycheck(
			{
				date: "2026-11-30",
				amount: 4013.57,
				billsPaid: 50,
				billsScheduled: 3963.57,
				savingsGoal: 0,
				left: null,
				bills: [
					bill(
						"hidden-scheduled",
						"hidden scheduled",
						"2026-12-01",
						3963.57,
						"unpaid",
					),
					bill("hidden-paid", "hidden paid", "2026-12-01", 50, "paid"),
				],
			},
			"2026-12-01",
		);
		expect(screen.queryByTestId("paycheck-bill-hidden-scheduled")).toBeNull();
		expect(screen.queryByTestId("paycheck-bill-hidden-paid")).toBeNull();
		expect(screen.queryByTestId("paycheck-graph-2026-11-30")).toBeNull();
		expect(
			screen.getByTestId("paycheck-bills-scheduled-2026-11-30").textContent,
		).toBe("$3,963.57");
		expect(
			screen.getByTestId("paycheck-bills-paid-2026-11-30").textContent,
		).toBe("$50.00");
	});

	it("suffixes a fully paid closed statement with 'paid', keeping amount as billed", () => {
		renderPaycheck({
			date: "2026-11-30",
			amount: 2890.56,
			billsPaid: 0,
			billsScheduled: 0,
			savingsGoal: 0,
			left: 0,
			bills: [],
			statements: [
				statement(
					"card-a",
					"2026-10-18",
					"2026-11-17",
					"closed",
					"2026-11-30",
					{ amount: 275.55, outstanding: 0 },
				),
				statement("card-b", "2026-10-20", "2026-11-19", "open", "2026-11-30", {
					amount: 2615.01,
				}),
			],
		});
		// amount unchanged; statement labels name the card and its cycle
		expect(document.body.textContent).toContain(
			"Card A · Oct 18 – Nov 17 paid",
		);
		expect(document.body.textContent).toContain(
			"Card B · Oct 20 – Nov 19 · $2,615.01",
		);
		expect(screen.queryByText("Card B · Oct 20 – Nov 19 paid")).toBeNull();
	});
});
describe("paycheck breakdown bar rendering", () => {
	const cardAccounts = [
		account({ id: "checking", name: "Everyday checking", kind: "cash" }),
		account({ id: "card-a", name: "Card A", kind: "credit_card" }),
		account({ id: "card-b", name: "Card B", kind: "credit_card" }),
	];
	const renderPaycheckMarkup = (
		overrides: Partial<SafeSpendingPaycheck>,
		renderAccounts: readonly Account[] = cardAccounts,
		cardOrder: readonly string[] = ["card-a", "card-b"],
	): string =>
		renderToStaticMarkup(
			<PaycheckSection
				paycheck={{ ...paycheck([]), ...overrides }}
				accounts={[...renderAccounts]}
				cardOrder={[...cardOrder]}
			/>,
		);
	const novemberPaycheck = (
		overrides: Partial<SafeSpendingPaycheck> = {},
	): SafeSpendingPaycheck => ({
		...summaryFixture().paychecks!.find((item) => item.date === "2026-11-30")!,
		...overrides,
	});

	it("describes the paycheck bar with exact values and draws every share", () => {
		const html = renderPaycheckMarkup(novemberPaycheck());
		expect(html).toContain(
			'aria-label="Nov 30 paycheck $7,449.65. Card A · Oct 18 – Nov 17 $275.55. Card B · Oct 20 – Nov 19 $2,615.01. Bills scheduled $3,963.57. Savings goal share $500.00. Left $95.52."',
		);
		// Scope to the paycheck bar; other bars on the page draw their own shares.
		const graphStart = html.indexOf('data-testid="paycheck-graph-2026-11-30"');
		expect(graphStart).toBeGreaterThan(-1);
		const graph = html.slice(graphStart);
		const widths = [...graph.matchAll(/--segment-width:([0-9.]+)%/g)].map(
			(match) => Number(match[1]),
		);
		expect(widths).toHaveLength(5);
		expect(widths[0]).toBeCloseTo((275.55 / 7449.65) * 100, 6);
		expect(widths[4]).toBeCloseTo((95.52 / 7449.65) * 100, 6);
		expect(widths.reduce((sum, width) => sum + width, 0)).toBeCloseTo(100, 6);
		expect(html).toContain('data-tone="sage" data-pattern="solid"');
		expect(html).toContain('data-tone="emerald" data-pattern="hatch"');
	});

	it("orders statement segments by the effective card order", () => {
		const first = novemberPaycheck();
		const html = renderPaycheckMarkup(
			{ ...first, statements: [...(first.statements ?? [])].reverse() },
			cardAccounts,
			["card-b", "card-a"],
		);
		expect(html).toContain(
			'aria-label="Nov 30 paycheck $7,449.65. Card B · Oct 20 – Nov 19 $2,615.01. Card A · Oct 18 – Nov 17 $275.55. Bills scheduled $3,963.57. Savings goal share $500.00. Left $95.52."',
		);
	});

	it("falls back to the account id when the account is gone", () => {
		const html = renderPaycheckMarkup(novemberPaycheck(), []);
		expect(html).toContain("card-a · Oct 18 – Nov 17 · $275.55");
		expect(html).toContain("card-b · Oct 20 – Nov 19 · $2,615.01");
	});

	it("draws the obligations bar with a paycheck boundary for an overdrawn left", () => {
		const html = renderPaycheckMarkup(
			novemberPaycheck({ left: -110, amount: 7244.13 }),
		);
		expect(html).toContain(
			'data-testid="paycheck-from-income-2026-11-30">$390.00',
		);
		// Left is negative but From income ($390.00) is still nonnegative:
		// the warning tone, exactly as on the card.
		expect(html).toContain(
			'class="tabular-nums text-warning-text" data-testid="paycheck-left-2026-11-30">−$110.00',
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
			'aria-label="Nov 30 paycheck $7,354.13. Card A · Oct 18 – Nov 17 $275.55. Card B · Oct 20 – Nov 19 $2,615.01. Bills scheduled $3,963.57. Savings goal share $500.00. Paycheck $7,244.13."',
		);
		expect(html).not.toContain('data-testid="paycheck-statement-card-a"');
	});
});

describe("Left for card spending rows", () => {
	const renderPaycheckMarkup = (
		overrides: Partial<SafeSpendingPaycheck>,
	): string =>
		renderToStaticMarkup(
			<PaycheckSection
				paycheck={{ ...paycheck([]), ...overrides }}
				accounts={[
					account({ id: "card-a", name: "Card A", kind: "credit_card" }),
					account({ id: "card-b", name: "Card B", kind: "credit_card" }),
				]}
				cardOrder={["card-a", "card-b"]}
			/>,
		);
	const novemberPaycheck = (
		overrides: Partial<SafeSpendingPaycheck> = {},
	): SafeSpendingPaycheck => ({
		...summaryFixture().paychecks!.find((item) => item.date === "2026-11-30")!,
		...overrides,
	});

	it("reads the three-number row with signed values for a short paycheck", () => {
		const html = renderPaycheckMarkup(
			novemberPaycheck({ left: -774.32, savingsGoal: 725, cashLow: 211.3 }),
		);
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
		const html = renderPaycheckMarkup(novemberPaycheck());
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
		const html = renderPaycheckMarkup(
			novemberPaycheck({ left: -774.32, savingsGoal: 725, cashLow: 211.3 }),
		);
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
		const html = renderPaycheckMarkup(
			novemberPaycheck({ left: -774.32, savingsGoal: 725, cashLow: 211.3 }),
		);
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

	it("warns on After savings goal when only the goal is eaten into", () => {
		// Left −$300 with a $500 goal: From income is $200, still nonnegative.
		const html = renderPaycheckMarkup(
			novemberPaycheck({ left: -300, savingsGoal: 500 }),
		);
		expect(html).toContain(
			'data-testid="paycheck-from-income-2026-11-30">$200.00',
		);
		expect(html).toContain(
			'class="tabular-nums text-warning-text" data-testid="paycheck-left-2026-11-30">−$300.00',
		);
	});

	it("keeps the danger tone when From income is also negative", () => {
		// Left −$774.32 with a $725 goal: From income −$49.32 is negative too.
		const html = renderPaycheckMarkup(
			novemberPaycheck({ left: -774.32, savingsGoal: 725 }),
		);
		expect(html).toContain(
			'class="tabular-nums text-danger-text" data-testid="paycheck-left-2026-11-30">−$774.32',
		);
		expect(html).not.toContain("text-warning-text");
	});

	it("reads Unavailable for an unknown cash low", () => {
		const html = renderPaycheckMarkup(novemberPaycheck({ cashLow: null }));
		expect(html).toContain(
			'data-testid="paycheck-cash-low-2026-11-30">Unavailable',
		);
		expect(html).not.toContain("−$");
	});
});
