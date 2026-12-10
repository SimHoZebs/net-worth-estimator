import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { amountText } from "./amountText.ts";
import {
	BudgetAmount,
	BudgetColumns,
	type BudgetColumn,
	BudgetMetric,
} from "./budgetDisplay.tsx";

describe("safe spending amount text", () => {
	it("uses Unavailable for a missing amount and never a dash", () => {
		expect(amountText(null)).toBe("Unavailable");
		expect(amountText(undefined)).toBe("Unavailable");
		expect(amountText(null, "Cash unverified")).toBe("Cash unverified");
		expect(amountText(null)).not.toContain("—");
	});

	it("renders a proven zero as $0.00", () => {
		expect(amountText(0)).toBe("$0.00");
		expect(amountText(-0)).toBe("$0.00");
	});
});

describe("safe spending budget amount", () => {
	const render = (props: Parameters<typeof BudgetAmount>[0]): string =>
		renderToStaticMarkup(<BudgetAmount {...props} />);

	it("shows the row status when the amount is unknown", () => {
		expect(render({ value: null, missingText: "Paycheck unknown" })).toContain(
			"Paycheck unknown",
		);
	});

	it("renders zero without a sign or a status", () => {
		const html = render({
			value: 0,
			describeShortfall: (a) => `Short by ${a}`,
		});
		expect(html).not.toContain("Short by");
	});

	it("labels a negative estimate with a positive magnitude", () => {
		const html = render({
			value: -42.5,
			describeShortfall: (a) => `Over by ${a}`,
		});
		expect(html).toContain("Over by $42.50");
		expect(html).not.toContain("−$");
	});

	it("keeps the negative label separate from the surplus sign", () => {
		const negative = render({
			value: -42.5,
			showPlus: true,
			describeShortfall: (a) => `Over by ${a}`,
		});
		const positive = render({
			value: 42.5,
			showPlus: true,
			describeShortfall: (a) => `Over by ${a}`,
		});
		const plain = render({ value: 42.5 });
		expect(negative).toContain("Over by $42.50");
		expect(positive).toContain("+$42.50");
		expect(plain).toContain("$42.50");
		expect(plain).not.toContain("+$42.50");
	});

	it("forwards the missing status through BudgetMetric", () => {
		const html = renderToStaticMarkup(
			<BudgetMetric
				label="Expected pay"
				value={null}
				missingText="Paycheck unknown"
			/>,
		);
		expect(html).toContain("Paycheck unknown");
	});

	describe("BudgetColumns", () => {
		const renderColumns = (columns: BudgetColumn[], caption = "Caption") =>
			renderToStaticMarkup(
				<BudgetColumns caption={caption} columns={columns} />,
			);

		it("renders one caption over side-by-side columns with paired headers and values", () => {
			const html = renderColumns(
				[
					{ label: "From income", value: 200, testId: "income" },
					{ label: "After savings goal", value: -300, testId: "left" },
				],
				"Left for card spending",
			);
			expect(html).toContain("Left for card spending");
			expect(html).toContain("From income");
			expect(html).toContain("After savings goal");
			expect(html).toContain('data-testid="income">$200.00');
			expect(html).toContain('data-testid="left">−$300.00');
			const labelledby = html.match(/aria-labelledby="([^"]+)"/);
			expect(labelledby).not.toBeNull();
			const id = labelledby![1]!;
			expect(html).toContain(`id="${id}"`);
		});
	});
});
