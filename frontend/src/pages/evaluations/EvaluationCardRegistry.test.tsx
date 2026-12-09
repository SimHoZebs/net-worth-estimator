import { render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import {
	EVALUATION_OUTCOME_RENDERERS,
	type EvaluationOutcomeContext,
} from "@/api/evalOutcomes.ts";
import { evaluationFromInstance } from "@/domain/model.ts";
import type { TransactionResult } from "@/domain/result.ts";
import {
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
		firstProjectedDate: "2026-01-01",
		transactions: [],
		model: null,
		horizonEndDate: "2046-01-01",
		...overrides,
	};
}

const threshold = evaluationFromInstance("netWorthThreshold", {
	instanceId: "t",
	name: "Target",
	enabled: true,
	config: { target: 500 },
});

function reachedDisplay(status: "satisfied" | "warning" | "indeterminate") {
	return EVALUATION_OUTCOME_RENDERERS.netWorthThreshold(
		threshold,
		status === "indeterminate"
			? undefined
			: {
					instanceId: "t",
					status,
					deterministic: { reached: true, firstReachedDate: "2027-06-01" },
					probabilistic: null,
					diagnostics:
						status === "warning"
							? [
									{
										code: "missing-account",
										severity: "warning" as const,
										message: "The account for this evaluation is unavailable.",
									},
								]
							: [],
				},
		context(),
	);
}

describe("evaluation card registry", () => {
	it("shows a threshold reached only in the future as satisfied, not already reached", () => {
		render(<EvaluationCardForItem item={reachedDisplay("satisfied")} />);
		const card = screen.getByRole("region", { name: "Target" });
		expect(within(card).getByText(/2027/)).toBeTruthy();
		expect(within(card).queryByText("Already reached")).toBeNull();
		expect(
			within(card).getByText("First reached in the projection"),
		).toBeTruthy();
	});

	it("renders warning differently from indeterminate", () => {
		const warning = render(
			<EvaluationCardForItem item={reachedDisplay("warning")} />,
		);
		const warningCard = screen.getByRole("region", { name: "Target" });
		expect(within(warningCard).getByText("Warning")).toBeTruthy();
		warning.unmount();

		render(<EvaluationCardForItem item={reachedDisplay("indeterminate")} />);
		const indeterminateCard = screen.getByRole("region", { name: "Target" });
		expect(within(indeterminateCard).getByText("Indeterminate")).toBeTruthy();
		expect(within(indeterminateCard).queryByText("Warning")).toBeNull();
	});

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
				deterministic: { reached: false, firstReachedDate: null },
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

	it("lists exactly the backend funding-gap evidence on the Funding gaps card", () => {
		const funding = evaluationFromInstance("transactionFulfillment", {
			instanceId: "p",
			name: "Funding gaps",
			enabled: true,
			config: { transactionIds: null },
		});
		const event: TransactionResult = {
			date: "2026-02-07",
			transactionId: "bigbill",
			name: "Big bill",
			requested: 1500,
			realized: 1200,
			fromId: "checking",
			toId: null,
			available: 1200,
			constraint: "Protected account balance",
			accountDeltas: [{ accountId: "checking", delta: -1200 }],
			fulfillment: { unfulfilledAmount: 300 },
			fundingGap: {
				fundingAccountId: "checking",
				fundingAccountName: "Everyday checking",
				openingBalance: 1000,
				requiredAmount: 1500,
				availableAmount: 1200,
				unfulfilledAmount: 300,
				windowStartDate: "2026-02-01",
				entries: [
					{
						id: "salary-1",
						transactionId: "salary",
						date: "2026-02-05",
						name: "Salary",
						amount: 500,
						flow: "income",
					},
				],
			},
		};
		const display = EVALUATION_OUTCOME_RENDERERS.transactionFulfillment(
			funding,
			{
				instanceId: "p",
				status: "not-satisfied",
				deterministic: {
					completionRate: 0.8,
					destinationLimitedAmount: 0,
					firstUnderfulfilledDate: "2026-02-07",
					realizedAmount: 1200,
					requestedAmount: 1500,
					unfulfilledAmount: 300,
				},
				probabilistic: null,
				diagnostics: [],
			},
			context({ transactions: [event] }),
		);
		render(<EvaluationCardForItem item={display} />);
		const card = screen.getByRole("region", { name: "Funding gaps" });
		expect(within(card).getByText(/Big bill/)).toBeTruthy();
		expect(within(card).getByText(/\$300\.00 short/)).toBeTruthy();
		expect(within(card).getByText("1 projected")).toBeTruthy();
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
			instanceId: "fi",
			name: "Financial independence",
			enabled: true,
			config: { annualExpenseTarget: 80000, evaluationYears: 10 },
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
