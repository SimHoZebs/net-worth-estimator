import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { summaryFixture } from "@/mocks/safeSpendingSummary.ts";
import { SafeSpendingBudget } from "./SafeSpendingBudget.tsx";

const render = (overrides = {}) =>
	renderToStaticMarkup(
		<SafeSpendingBudget
			summary={summaryFixture({
				cashAsOf: "2026-11-17",
				status: "available",
				checkingAvailable: 300.92,
				safeToSpend: 200.92,
				...overrides,
			})}
		/>,
	);

describe("safe spending cash evidence card", () => {
	it("reports the server status through an accessible status line", () => {
		const html = render();
		expect(html).toContain('role="status"');
		expect(html).toContain("Cash evidence available");
		expect(render({ status: "uncertain" })).toContain(
			"Cash evidence incomplete",
		);
		expect(render({ status: null })).toContain(
			"Cash evidence status unavailable",
		);
	});

	it("shows cash on hand at the evidence cut without deriving an allowance", () => {
		const html = render();
		expect(html).toContain('data-testid="safe-to-spend">$200.92');
		expect(html).toContain('data-testid="cash-on-hand">$300.92');
		expect(html).toContain('<time dateTime="2026-11-17">Nov 17</time>');
		for (const text of [
			"Cycle budget",
			"Next cycle spending",
			"paycheck",
			"Payment progress",
			"Resets in",
		])
			expect(html).not.toContain(text);
	});

	it("keeps a missing cash balance unknown and lists evidence limitations", () => {
		const html = render({
			checkingAvailable: null,
			safeToSpend: null,
			reasons: ["cash-baseline-missing", "made-up-code"],
		});
		expect(html).toContain('data-testid="safe-to-spend">Unavailable');
		expect(html).toContain('data-testid="cash-on-hand">Cash balance missing');
		expect(html).toContain("A selected account has no cash observation.");
		expect(html).toContain("Some cash evidence is incomplete.");
		expect(html).not.toContain("made-up-code");
		expect(html).not.toContain("—");
	});

	it("renders a proven zero as money, never a status", () => {
		const html = render({ checkingAvailable: 0, safeToSpend: 0 });
		expect(html).toContain('data-testid="safe-to-spend">$0.00');
		expect(html).toContain('data-testid="cash-on-hand">$0.00');
	});
});
