import { render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import {
	EVALUATION_OUTCOME_RENDERERS,
	type EvaluationOutcomeContext,
} from "@/api/evalOutcomes.ts";
import { evaluationFromInstance } from "@/domain/model.ts";
import {
	independenceConfig,
	independenceEnvelope,
	independenceRow,
} from "@/mocks/financialIndependence.ts";
import { EvaluationCardForItem } from "./EvaluationCardRegistry.tsx";
import { EvaluationDiagnostics } from "./EvaluationDiagnostics.tsx";

function context(
	overrides: Partial<EvaluationOutcomeContext> = {},
): EvaluationOutcomeContext {
	return {
		currentNetWorth: 60,
		accountBalances: new Map(),
		projectionStartDate: "2026-01-01",
		transactions: [],
		model: null,
		horizonEndDate: "2046-01-01",
		...overrides,
	};
}

describe("evaluation card registry", () => {
	it("shows a missing-account warning diagnostic on an account-balance card", () => {
		const balance = evaluationFromInstance("accountBalance", {
			instanceId: "b",
			name: "Cash cushion",
			enabled: true,
			config: { target: 300, accountId: "missing-cash" },
		});
		const display = EVALUATION_OUTCOME_RENDERERS.accountBalance(
			balance,
			{
				instanceId: "b",
				status: "warning",
				deterministic: {
					alreadyMet: false,
					reached: false,
					firstReachedDate: null,
				},
				probabilistic: null,
				diagnostics: [
					{
						code: "missing-account",
						severity: "warning",
						message: "Account missing-cash is unavailable and was excluded.",
						relatedAccountIds: ["missing-cash"],
					},
				],
			},
			context(),
		);
		render(<EvaluationCardForItem item={display} />);
		const card = screen.getByRole("region", { name: "Cash cushion" });
		expect(
			within(card).getByText(/Account missing-cash is unavailable/),
		).toBeTruthy();
		// The raw related ID is not appended after a message naming it.
		expect(within(card).queryByText(/excluded\. missing-cash/)).toBeNull();
	});

	it("resolves related accounts to names without duplicating named ones", () => {
		const named = render(
			<EvaluationDiagnostics
				diagnostics={[
					{
						code: "missing-account",
						severity: "warning",
						message: "Everyday checking is unavailable.",
						relatedAccountIds: ["checking"],
					},
				]}
				accountNames={{ checking: "Everyday checking" }}
			/>,
		);
		expect(
			screen.getByText(/Everyday checking is unavailable/).textContent,
		).toBe("Everyday checking is unavailable.");
		named.unmount();

		render(
			<EvaluationDiagnostics
				diagnostics={[
					{
						code: "missing-account",
						severity: "warning",
						message: "A funding source is unavailable.",
						relatedAccountIds: ["checking", "unknown-id"],
					},
				]}
				accountNames={{ checking: "Everyday checking" }}
			/>,
		);
		const item = screen.getByText(/A funding source is unavailable/);
		expect(item.textContent).toContain("Everyday checking");
		expect(item.textContent).not.toContain("unknown-id");
	});

	it("keeps the FI verdict, card and modal on the one backend milestone", async () => {
		const fi = evaluationFromInstance("financialIndependence", {
			...independenceConfig(),
			instanceId: "fi",
		});
		const envelope = {
			...independenceEnvelope({
				rows: [independenceRow("2031-06-30")],
				runOutcomes: [],
				milestones: {
					firstCoverageDate: null,
					firstSelfSustainingDate: "2031-06-30",
				},
			}),
			instanceId: "fi",
			status: "satisfied" as const,
		};
		const display = EVALUATION_OUTCOME_RENDERERS.financialIndependence(
			fi,
			envelope,
			context(),
		);
		expect(display.financialIndependence?.verdict.reachedDate).toBe(
			"2031-06-30",
		);
		render(<EvaluationCardForItem item={display} />);
		const card = screen.getByRole("region", { name: "Financial independence" });
		expect(within(card).getAllByText(/2031/).length).toBeGreaterThan(0);

		screen
			.getByRole("button", {
				name: "Inspect independence for Financial independence",
			})
			.click();
		expect(
			(await screen.findAllByText(/Self-sustaining/, {}, { timeout: 10000 }))
				.length,
		).toBeGreaterThan(0);
		expect(screen.getAllByText(/2031/).length).toBeGreaterThan(0);
	});
});
