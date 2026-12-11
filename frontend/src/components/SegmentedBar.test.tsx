import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { SegmentedBar, type BarSegment } from "./SegmentedBar.tsx";

function renderBar(segments: BarSegment[]): string {
	return renderToStaticMarkup(
		<SegmentedBar
			caption="Pool breakdown"
			ariaLabel="Pool breakdown"
			segments={segments}
		/>,
	);
}

describe("SegmentedBar legend", () => {
	it("legends the full amount with the uncovered note when a segment is clipped", () => {
		const html = renderBar([
			{ label: "Covered", amount: 60, tone: "sage", pattern: "solid" },
			{
				label: "Crossing",
				amount: 30,
				legendAmount: 100,
				legendDetail: "$70.00 not covered",
				tone: "orange",
				pattern: "stripes",
			},
		]);
		expect(html).toContain("Covered · $60.00");
		expect(html).toContain("Crossing · $100.00 ($70.00 not covered)");
		// drawn widths still split the drawn pool, not the legend amounts
		const widths = [...html.matchAll(/--segment-width:([0-9.]+)%/g)].map(
			(match) => Number(match[1]),
		);
		expect(widths).toHaveLength(2);
		expect(widths[0]).toBeCloseTo((60 / 90) * 100, 10);
		expect(widths[1]).toBeCloseTo((30 / 90) * 100, 10);
	});

	it("still legends a zero-drawn segment at its full amount without drawing it", () => {
		const html = renderBar([
			{ label: "Covered", amount: 50, tone: "sage", pattern: "solid" },
			{
				label: "Uncovered",
				amount: 0,
				legendAmount: 25,
				legendDetail: "$25.00 not covered",
				tone: "blue",
				pattern: "dots",
			},
		]);
		expect(html).toContain("Uncovered · $25.00 ($25.00 not covered)");
		// only the covered segment draws a share of the bar
		const widths = [...html.matchAll(/--segment-width:/g)];
		expect(widths).toHaveLength(1);
		expect(html).not.toContain("data-boundary-marker");
	});

	it("legends plain segments exactly as before", () => {
		const html = renderBar([
			{ label: "One", amount: 10, tone: "sage", pattern: "solid" },
			{ label: "Two", amount: 20, tone: "plum", pattern: "dots" },
		]);
		expect(html).toContain("One · $10.00");
		expect(html).toContain("Two · $20.00");
		expect(html).not.toContain("not covered");
	});
});
