import { render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { OtherEvaluation } from "@/domain/result.ts";
import { OtherEvaluationCard } from "./OtherEvaluationCard.tsx";

const item: OtherEvaluation = {
	id: "cycle",
	name: "Monthly spending",
	type: "cycleFulfillment",
	enabled: true,
	status: "satisfied",
	goal: null,
	outcomeDate: null,
	outcomeText: "Within budget",
	qualifier: null,
	progress: null,
	value: { current: 0.82, unit: "ratio" },
	bands: { p10: 0.7, p50: 0.8, p90: 0.9 },
};

describe("OtherEvaluationCard", () => {
	it("keeps numeric values and bands inside the evaluation card", () => {
		const { container } = render(
			<OtherEvaluationCard item={item} projection={null} />,
		);
		const card = screen.getByRole("region", { name: "Monthly spending" });

		expect(within(card).getByText(/Rate:/)).toBeTruthy();
		expect(within(card).getByText(/Bands p10/)).toBeTruthy();
		expect(container.firstElementChild).toBe(card);
	});
});
