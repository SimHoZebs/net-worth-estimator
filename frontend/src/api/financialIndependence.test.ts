import { describe, expect, it } from "vitest";
import type {
	FinancialIndependenceEvaluation,
	ProjectionResult,
} from "./contracts.ts";
import { modelFixture } from "../mocks/waypointServer.ts";
import {
	DEFAULT_STOCHASTIC_RUN_COUNT,
	projectionResultToLocal,
} from "../state/useRemoteProjection.ts";
import {
	detailedIndependenceOutcome,
	independenceConfig,
	independenceEnvelope,
	independenceItem,
	independenceRow,
} from "../mocks/financialIndependence.ts";
import {
	financialIndependenceDisplay,
	financialIndependenceRange,
} from "./financialIndependence.ts";
import { evaluationFromInstance } from "../domain/model.ts";

describe("financial independence evidence mapping", () => {
	it("uses the requested horizon even when the returned timeline slice is empty", () => {
		const model = modelFixture();
		model.evaluations.financialIndependence = [independenceConfig()];
		const result: ProjectionResult = {
			timeline: { rows: [] },
			accountSummaries: [],
			totals: {
				externalInflowAmount: 0,
				externalOutflowAmount: 0,
				internalTransferAmount: 0,
			},
			milestones: {
				projectionStartDate: "2026-02-01",
				latestHistoricalDate: null,
			},
			summary: { currentNetWorth: 0, finalNetWorth: 0 },
			evaluations: {
				financialIndependence: [independenceEnvelope()],
				netWorthThreshold: [],
				accountBalance: [],
				transactionFulfillment: [],
				cycleFulfillment: [],
			},
		};
		const local = projectionResultToLocal(result, model, 20);
		expect(local.evaluations[0]!.financialIndependence?.endDate).toBe(
			"2046-02-01",
		);
	});
	it("retains the whole coverage path and initially selects the latest candidate, not the first row", () => {
		const analysis = independenceItem().financialIndependence!;
		expect(analysis.candidates).toHaveLength(2);
		expect(analysis.defaultDate).toBe("2036-02-01");
		expect(analysis.candidates[1]).toMatchObject({
			annualIncome: 20000,
			annualWithdrawals: 40000,
			annualCapacity: 60000,
			annualSpending: 80000,
		});
		expect(analysis.candidates[1]!.outcome?.attempted).toBe(false);
	});

	it("selects the engine's detailed candidate and keeps nominal and real principal distinct", () => {
		const envelope = independenceEnvelope({
			rows: [independenceRow(), independenceRow("2037-02-01")],
			runOutcomes: [detailedIndependenceOutcome()],
			milestones: { firstCoverageDate: null, firstSelfSustainingDate: null },
		});
		const analysis = independenceItem(envelope).financialIndependence!;
		expect(analysis.defaultDate).toBe("2036-02-01");
		expect(analysis.candidates[0]!.outcome).toMatchObject({
			startingBalance: 1000000,
			endingBalance: 1100000,
			endingRealBalance: 850000,
			principalReplenished: false,
		});
		expect(analysis.candidates[0]!.outcome?.firstShortfall).toMatchObject({
			date: "2040-03-01",
			shortfall: 2000,
			accountIds: ["cash"],
		});
	});

	it("does not treat skipped branches or later untested start dates as failures", () => {
		const envelope = independenceEnvelope({
			rows: [independenceRow(), independenceRow("2037-02-01")],
			runOutcomes: [
				{
					candidateDate: "2036-02-01",
					status: "ineligible",
					minimumNetWorthMet: true,
					initialCoverageMet: false,
					expensesFullyCovered: false,
					principalReplenished: false,
					cycleEstablished: false,
				},
			],
			milestones: { firstCoverageDate: null, firstSelfSustainingDate: null },
		});
		const analysis = independenceItem(envelope).financialIndependence!;
		for (const candidate of analysis.candidates) {
			expect(candidate.outcome?.attempted ?? false).toBe(false);
			expect(candidate.outcome?.trajectory ?? []).toEqual([]);
		}
	});

	it.each([
		[
			{ simulationAttempted: false, firstShortfallDate: null },
			{
				attempted: false,
				expensesFullyCovered: null,
				principalReplenished: null,
				hadWithdrawalShortfall: null,
			},
		],
		[
			{ simulationAttempted: true, firstShortfallDate: "2040-03-01" },
			{
				attempted: true,
				expensesFullyCovered: null,
				principalReplenished: null,
			},
		],
		[
			{ simulationAttempted: true, firstShortfallDate: null },
			{
				attempted: true,
				expensesFullyCovered: null,
				principalReplenished: null,
			},
		],
	] as const)(
		"passes summary outcome booleans through without inventing verdicts: %j",
		(summary, expected) => {
			const envelope = independenceEnvelope({
				rows: [independenceRow()],
				runOutcomes: [
					{
						candidateDate: "2036-02-01",
						status: "summary",
						minimumNetWorthMet: true,
						initialCoverageMet: true,
						cycleEstablished: false,
						...summary,
					},
				],
				milestones: { firstCoverageDate: null, firstSelfSustainingDate: null },
			});
			const analysis = independenceItem(envelope).financialIndependence!;
			expect(analysis.candidates[0]!.outcome).toMatchObject(expected);
			expect(analysis.candidates[0]!.outcome?.endingBalance).toBeNull();
			expect(analysis.candidates[0]!.outcome?.endingRealBalance).toBeNull();
		},
	);

	it("leaves outcomes null for candidates the backend did not run", () => {
		const envelope = independenceEnvelope({
			rows: [
				independenceRow("2026-02-01"),
				independenceRow("2030-02-01"),
				independenceRow(),
			],
			runOutcomes: [],
			milestones: { firstCoverageDate: null, firstSelfSustainingDate: null },
		});
		const analysis = independenceItem(envelope).financialIndependence!;
		expect(analysis.candidates[1]).toMatchObject({
			netWorth: 1500000,
			annualIncome: 20000,
			annualSpending: 80000,
			outcome: null,
		});
	});

	it("keeps diagnostics even when evaluation fails before it produces rows", () => {
		const envelope = independenceEnvelope(null);
		envelope.status = "indeterminate";
		envelope.diagnostics = [
			{
				code: "invalid-config",
				severity: "error",
				message: "Configuration needs repair.",
			},
		];
		const item = independenceItem(envelope);
		expect(item.financialIndependence).toMatchObject({
			available: false,
			candidates: [],
			diagnostics: envelope.diagnostics,
		});
		expect(
			financialIndependenceDisplay(
				evaluationFromInstance("financialIndependence", independenceConfig()),
				undefined,
				null,
				"2026-02-01",
				"2046-02-01",
			).financialIndependence,
		).toBeNull();
	});

	it("reads available years from the passed horizon for whole and partial spans", () => {
		const envelope = independenceEnvelope({
			rows: [],
			runOutcomes: [],
			milestones: { firstCoverageDate: null, firstSelfSustainingDate: null },
		});
		const display = (
			startDate: string,
			endDate: string,
			horizonYears: number,
		) =>
			financialIndependenceDisplay(
				evaluationFromInstance("financialIndependence", independenceConfig()),
				envelope,
				null,
				startDate,
				endDate,
				horizonYears,
			).financialIndependence;
		// Whole-year span: identical to the old year subtraction.
		expect(display("2026-02-01", "2036-02-01", 10)?.verdict).toMatchObject({
			availableYears: 10,
			requiredYears: 10,
			tooShort: true,
		});
		// Non-whole-year span: year subtraction would misstate 6; the request
		// horizon of 7 years is the available span.
		expect(display("2026-02-01", "2032-08-01", 7)?.verdict).toMatchObject({
			availableYears: 7,
			requiredYears: 10,
			tooShort: true,
		});
	});

	it("does not substitute a first-coverage date for a self-sustaining milestone", () => {
		const analysis = independenceItem(
			independenceEnvelope({
				rows: [independenceRow()],
				runOutcomes: [],
				milestones: {
					firstCoverageDate: "2036-02-01",
					firstSelfSustainingDate: null,
				},
			}),
		).financialIndependence!;
		expect(analysis.firstCoverageDate).toBe("2036-02-01");
		expect(analysis.firstSelfSustainingDate).toBeNull();
	});

	it("maps confidence independently and preserves not calculated versus zero percent", () => {
		expect(
			financialIndependenceRange(
				independenceEnvelope(),
				DEFAULT_STOCHASTIC_RUN_COUNT,
			).probability,
		).toBeNull();
		const envelope = independenceEnvelope();
		envelope.probabilistic = {
			fiCycleSuccessProbability: 0,
			selfSustainingDate: null,
			selfSustainingProbability: null,
		};
		expect(
			financialIndependenceRange(envelope, DEFAULT_STOCHASTIC_RUN_COUNT),
		).toEqual({
			probability: 0,
			date: null,
			dateProbability: null,
			count: DEFAULT_STOCHASTIC_RUN_COUNT,
		});
		envelope.probabilistic = {
			fiCycleSuccessProbability: 0.95,
			selfSustainingDate: "2035-06-01",
			selfSustainingProbability: 0.91,
		};
		expect(
			financialIndependenceRange(envelope, DEFAULT_STOCHASTIC_RUN_COUNT),
		).toMatchObject({
			probability: 0.95,
			dateProbability: 0.91,
			date: "2035-06-01",
		});
	});

	it("maps a stored cashflow source missing transactionId to an empty income name", () => {
		// Stored sources reach this map without a runtime check, so a
		// cashflow source can arrive with no transactionId at all.
		const display = financialIndependenceDisplay(
			evaluationFromInstance(
				"financialIndependence",
				independenceConfig({
					sources: [
						{ type: "cashflow", included: true },
					] as unknown as FinancialIndependenceEvaluation["config"]["sources"],
				}),
			),
			independenceEnvelope(),
			modelFixture(),
			"2026-02-01",
			"2046-02-01",
			20,
		);
		expect(display.financialIndependence?.incomeNames).toEqual([""]);
	});
});
