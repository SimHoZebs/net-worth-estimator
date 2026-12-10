// @vitest-environment jsdom
import { waitFor } from "@testing-library/react";
import { describe, expect, it, beforeEach, afterEach, vi } from "vitest";
import type { ProjectionResult } from "../api/index.ts";
import { modelFixture, stubTestServer } from "../mocks/waypointServer.ts";
import {
	renderHook,
	setupRemoteHarness,
	teardownRemoteHarness,
} from "../mocks/remoteHooksHarness.tsx";
import {
	modelWithEvaluations,
	projectionResultFixture,
	resultWithEvaluations,
	stochasticResultFixture,
} from "../mocks/remoteProjection.ts";
import {
	independenceConfig,
	independenceEnvelope,
	independenceRow,
} from "../mocks/financialIndependence.ts";
import {
	projectionRequest,
	projectionResultToLocal,
	stochasticResultToLocal,
	useRemoteProjection,
} from "../state/useRemoteProjection.ts";
import { normalizedEvaluations } from "../state/projectionSource.ts";
import { useFlowGraph } from "../state/useFlowGraph.ts";
beforeEach(() => {
	setupRemoteHarness();
});

afterEach(teardownRemoteHarness);

describe("remote projection mapping and SSE", () => {
	it("uses explicit projection starts while defaulting the production fallback to today", () => {
		vi.useFakeTimers({ toFake: ["Date"] });
		vi.setSystemTime(new Date("2026-11-25T12:00:00Z"));
		const rows = {
			evaluations: normalizedEvaluations(undefined),
			checkpoints: [
				{
					AccountId: "cash",
					Balance: 100,
					observedAt: 1793492400,
				},
			],
			schedules: [],
			transactions: [],
		};
		expect(
			projectionRequest({ ...rows, startDate: "2026-02-01" }, 2).settings
				.fallbackProjectionStartDate,
		).toBe("2026-02-01");
		expect(
			projectionRequest(rows, 2).settings.fallbackProjectionStartDate,
		).toBe("2026-11-25");
		vi.useRealTimers();
	});

	it("defaults row-backed projection and flow starts to today with older saved entries", async () => {
		vi.useFakeTimers({ toFake: ["Date"] });
		vi.setSystemTime(new Date("2026-11-25T12:00:00Z"));
		const server = stubTestServer();
		renderHook(() => {
			useRemoteProjection({ years: 2, ranges: false });
			useFlowGraph({
				startDate: "2026-11-25",
				endDate: "2026-12-25",
			});
		});
		const fallbackStart = (suffix: string) => {
			const body = server.calls.find((call) => call.url.endsWith(suffix))
				?.body as
				| { settings?: { fallbackProjectionStartDate?: string } }
				| undefined;
			return body?.settings?.fallbackProjectionStartDate;
		};
		expect(server.model.checkpoints[0]!.observedAt).toBeLessThan(
			Date.parse("2026-11-25T00:00:00Z") / 1000,
		);
		await waitFor(() => {
			expect(fallbackStart("/v1/projections/deterministic")).toBe("2026-11-25");
			expect(fallbackStart("/v1/flows")).toBe("2026-11-25");
		});
	});

	it("maps server rows, transaction events, and threshold dates to the local projection", () => {
		const model = modelFixture();
		const result = projectionResultFixture();
		result.timeline.rows[0]!.netWorth = 90;
		const local = projectionResultToLocal(result, model);
		expect(local.points.map((point) => point.date)).toEqual([
			"2026-01-31",
			"2026-02-01",
		]);
		expect(local.currentNetWorth).toBe(60);
		expect(local.points[0]?.total).toBe(90);
		expect(local.points[1]?.balances).toEqual({ cash: 200, loan: -40 });
		expect(local.transactions[0]).toMatchObject({
			name: "Salary",
			fromId: null,
			toId: "cash",
			requested: 100,
			realized: 100,
			available: null,
		});
		expect(local.firstFailure).toBeNull();
		expect(local.evaluations[0]?.firstDate).toBe("2026-02-01");
		// First reached on the first non-historical row (2026-02-01), after
		// the historical projection start (2026-01-31): already met.
		expect(local.evaluations[0]?.alreadyMet).toBe(true);
		const modelWithoutResult = {
			...model,
			evaluations: {
				...model.evaluations,
				netWorthThreshold: [
					...model.evaluations.netWorthThreshold,
					{
						instanceId: "missing",
						name: "Missing result",
						enabled: true,
						config: { target: 900 },
					},
				],
			},
		};
		const withoutResult = {
			...projectionResultFixture(),
			evaluations: {
				...projectionResultFixture().evaluations,
				netWorthThreshold: [],
			},
		};
		const indeterminate = projectionResultToLocal(
			withoutResult,
			modelWithoutResult,
		).evaluations.find(
			(evaluation) => evaluation.evaluation.instanceId === "missing",
		);
		expect(indeterminate?.firstDate).toBeNull();
		expect(indeterminate?.evaluation.instanceId).toBe("missing");
	});

	it("keeps start-date events when the start has no checkpoint", () => {
		const model = { ...modelFixture(), checkpoints: [] };
		const result = projectionResultFixture();
		result.milestones.projectionStartDate = "2026-01-31";
		result.transactionEvents = [
			{ ...result.transactionEvents![0]!, date: "2026-01-31" },
		];
		expect(projectionResultToLocal(result, model).transactions).toHaveLength(1);
	});

	it("accepts transaction events without account deltas", () => {
		const model = modelFixture();
		const result = projectionResultFixture();
		result.transactionEvents![0]!.accountDeltas = null;
		const local = projectionResultToLocal(result, model);
		expect(local.transactions[0]).toMatchObject({
			transactionId: "salary",
			requested: 100,
			realized: 100,
		});
	});

	it("maps binding evidence and excludes transactions on or before the model start", () => {
		const model = modelFixture();
		const result = projectionResultFixture();
		const baseEvent = result.transactionEvents![0]!;
		const historicalEvent = { ...baseEvent, date: "2026-01-31" };
		const sourceFloorEvent = {
			...baseEvent,
			date: "2026-02-02",
			sequence: 1,
			requestedAmount: 200,
			realizedAmount: 100,
			accountDeltas: [{ accountId: "cash", delta: -100 }],
		};
		Object.assign(sourceFloorEvent, {
			bindingConstraints: [{ type: "source-floor", accountId: "cash" }],
			availableAmount: 75,
		});
		const destinationEvent = {
			...baseEvent,
			date: "2026-02-03",
			sequence: 2,
			requestedAmount: 200,
			realizedAmount: 100,
		};
		Object.assign(destinationEvent, {
			bindingConstraints: [
				{ type: "destination-ceiling", accountIds: ["cash"] },
			],
		});
		const annualEvent = {
			...baseEvent,
			date: "2026-02-04",
			sequence: 3,
			requestedAmount: 200,
			realizedAmount: 100,
		};
		Object.assign(annualEvent, {
			bindingConstraints: [{ type: "action-limit" }],
		});
		result.transactionEvents = [
			historicalEvent,
			sourceFloorEvent,
			destinationEvent,
			annualEvent,
		] as ProjectionResult["transactionEvents"];

		const local = projectionResultToLocal(result, model);
		expect(local.transactions).toHaveLength(3);
		expect(local.transactions[0]).toMatchObject({
			available: 75,
			constraintTypes: ["source-floor"],
		});
		expect(typeof local.transactions[0]?.constraint).toBe("string");
		expect(local.transactions[1]).toMatchObject({
			available: null,
			constraintTypes: ["destination-ceiling"],
		});
		expect(typeof local.transactions[1]?.constraint).toBe("string");
		expect(local.transactions[2]).toMatchObject({
			available: null,
			constraintTypes: ["action-limit"],
		});
		expect(typeof local.transactions[2]?.constraint).toBe("string");
		expect(local.firstFailure).toBe(local.transactions[0]);
	});

	it("maps FI coverage to visual facts instead of prose", () => {
		const model = modelWithEvaluations("financialIndependence", [
			independenceConfig({ minimumNetWorth: 1500000, sources: [] }),
		]);
		const result = resultWithEvaluations("financialIndependence", [
			independenceEnvelope({
				rows: [
					independenceRow("2026-01-31", {
						netWorth: 60000,
						minimumNetWorth: 1500000,
						minimumNetWorthMet: false,
						annualDirectIncome: 0,
						selectedAssetBalance: 100000,
						annualWithdrawalCapacity: 4000,
						totalAnnualCapacity: 4000,
						annualExpenseTarget: 80000,
						coverageRatio: 0.05,
						isCovered: false,
						isEligible: false,
					}),
					independenceRow("2027-01-31", {
						netWorth: 200000,
						minimumNetWorth: 1500000,
						minimumNetWorthMet: false,
						annualDirectIncome: 0,
						selectedAssetBalance: 300000,
						annualWithdrawalCapacity: 12000,
						totalAnnualCapacity: 12000,
						annualExpenseTarget: 82000,
						coverageRatio: 0.146,
						isCovered: false,
						isEligible: false,
					}),
				],
				runOutcomes: [],
				milestones: {
					firstCoverageDate: null,
					firstSelfSustainingDate: null,
				},
			}),
		]);
		const local = projectionResultToLocal(result, model);
		const item = local.evaluations.find(
			(entry) => entry.evaluation.instanceId === "financial-independence",
		);
		expect(item?.outcomeDate).toBeNull();
		expect(item?.qualifier).toBeNull();
		expect(item?.progress?.fraction).toBe(0.05);
	});

	it("prefers the self-sustaining date over first coverage for FI", () => {
		const model = modelWithEvaluations("financialIndependence", [
			independenceConfig({ evaluationYears: 10, withdrawalRate: 0.04 }),
		]);
		const result = resultWithEvaluations("financialIndependence", [
			independenceEnvelope({
				rows: [],
				runOutcomes: [],
				milestones: {
					firstCoverageDate: "2030-01-31",
					firstSelfSustainingDate: "2031-06-30",
				},
			}),
		]);
		const local = projectionResultToLocal(result, model);
		expect(
			local.evaluations.find(
				(entry) => entry.evaluation.instanceId === "financial-independence",
			),
		).toMatchObject({
			outcomeDate: "2031-06-30",
			qualifier: null,
			progress: null,
		});
	});

	it("explains coverage without a sustained cycle for FI", () => {
		const model = {
			...modelFixture(),
			evaluations: {
				...modelFixture().evaluations,
				financialIndependence: [independenceConfig({ evaluationYears: 10 })],
			},
		};
		const result = resultWithEvaluations("financialIndependence", [
			independenceEnvelope({
				rows: [],
				runOutcomes: [
					{
						candidateDate: "2030-01-31",
						status: "summary",
						minimumNetWorthMet: true,
						initialCoverageMet: true,
						cycleEstablished: false,
						firstShortfallDate: "2034-02-01",
					},
				],
				milestones: {
					firstCoverageDate: "2030-01-31",
					firstSelfSustainingDate: null,
				},
			}),
		]);
		const local = projectionResultToLocal(result, model);
		expect(
			local.evaluations.find(
				(entry) => entry.evaluation.instanceId === "financial-independence",
			),
		).toMatchObject({
			outcomeDate: "2030-01-31",
			progress: null,
		});
		expect(
			local.evaluations.find(
				(entry) => entry.evaluation.instanceId === "financial-independence",
			)?.qualifier,
		).not.toBeNull();
	});

	it("maps a transaction shortfall to a date and fulfillment bar", () => {
		const model = modelWithEvaluations("transactionFulfillment", [
			{
				instanceId: "fulfillment",
				name: "Planned transactions",
				enabled: true,
				config: { transactionIds: null },
			},
		]);
		const result = resultWithEvaluations("transactionFulfillment", [
			{
				instanceId: "fulfillment",
				status: "not-satisfied",
				deterministic: {
					completionRate: 0.87,
					destinationLimitedAmount: 0,
					firstUnderfulfilledDate: "2026-05-01",
					realizedAmount: 870,
					requestedAmount: 1000,
					unfulfilledAmount: 130,
				},
				probabilistic: null,
				diagnostics: [],
			},
		]);
		const local = projectionResultToLocal(result, model);
		expect(
			local.evaluations.find(
				(entry) => entry.evaluation.instanceId === "fulfillment",
			),
		).toMatchObject({
			evaluation: { name: model.evaluations.transactionFulfillment[0]!.name },
			outcomeDate: "2026-05-01",
			qualifier: null,
			progress: { fraction: 0.87 },
		});
	});

	it("maps full transaction fulfillment to words without a bar", () => {
		const model = modelWithEvaluations("transactionFulfillment", [
			{
				instanceId: "fulfillment",
				name: "Transaction fulfillment",
				enabled: true,
				config: { transactionIds: null },
			},
		]);
		const result = resultWithEvaluations("transactionFulfillment", [
			{
				instanceId: "fulfillment",
				status: "satisfied",
				deterministic: {
					completionRate: 1,
					destinationLimitedAmount: 0,
					firstUnderfulfilledDate: null,
					realizedAmount: 1000,
					requestedAmount: 1000,
					unfulfilledAmount: 0,
				},
				probabilistic: null,
				diagnostics: [],
			},
		]);
		const local = projectionResultToLocal(result, model);
		expect(
			local.evaluations.find(
				(entry) => entry.evaluation.instanceId === "fulfillment",
			),
		).toMatchObject({
			status: "satisfied",
			transactionIds: null,
			outcomeDate: null,
			progress: null,
		});
	});

	it("maps cycle spend to a spent-versus-budget bar", () => {
		const model = modelWithEvaluations("cycleFulfillment", [
			{
				instanceId: "cycle",
				name: "Monthly spend",
				enabled: true,
				config: { accountIds: ["cash"], statementDay: 1, budget: 5000 },
			},
		]);
		const over = {
			...projectionResultFixture(),
			evaluations: {
				...projectionResultFixture().evaluations,
				cycleFulfillment: [
					{
						instanceId: "cycle",
						status: "not-satisfied" as const,
						deterministic: {
							accountIds: ["cash"],
							budget: 5000,
							cycleEnd: "2026-02-01",
							cycleStart: "2026-01-01",
							daysLeft: 0,
							daysTotal: 31,
							recordedSpend: 5600,
							remaining: -600,
							scheduledSpend: 5600,
							shortfall: 600,
							spent: 5600,
							statementDay: 1,
							windowStart: "2026-01-01",
							withinBudget: false,
						},
						probabilistic: null,
						diagnostics: [],
					},
				],
			},
		};
		const within = {
			...projectionResultFixture(),
			evaluations: {
				...projectionResultFixture().evaluations,
				cycleFulfillment: [
					{
						instanceId: "cycle",
						status: "satisfied" as const,
						deterministic: {
							accountIds: ["cash"],
							budget: 5000,
							cycleEnd: "2026-02-01",
							cycleStart: "2026-01-01",
							daysLeft: 10,
							daysTotal: 31,
							recordedSpend: 4200,
							remaining: 800,
							scheduledSpend: 4200,
							shortfall: 0,
							spent: 4200,
							statementDay: 1,
							windowStart: "2026-01-01",
							withinBudget: true,
						},
						probabilistic: null,
						diagnostics: [],
					},
				],
			},
		};
		expect(
			projectionResultToLocal(over, model).evaluations.find(
				(entry) => entry.evaluation.instanceId === "cycle",
			),
		).toMatchObject({
			progress: { fraction: 1.12 },
		});
		expect(
			projectionResultToLocal(within, model).evaluations.find(
				(entry) => entry.evaluation.instanceId === "cycle",
			),
		).toMatchObject({
			progress: { fraction: 0.84 },
		});
	});

	it("maps stochastic financial independence envelopes to ranges", () => {
		const envelope = independenceEnvelope();
		envelope.probabilistic = {
			fiCycleSuccessProbability: 0.5,
			selfSustainingDate: "2035-06-01",
			selfSustainingProbability: 0.25,
		};
		const range = stochasticResultToLocal({
			...stochasticResultFixture(),
			evaluations: { financialIndependence: [envelope] },
		});
		expect(range.financialIndependence["financial-independence"]).toEqual({
			probability: 0.5,
			date: "2035-06-01",
			dateProbability: 0.25,
			count: 4,
		});
	});
});
