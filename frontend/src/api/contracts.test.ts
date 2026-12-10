import { describe, expect, expectTypeOf, it } from "vitest";
import {
	NO_CEILING_SENTINEL,
	NO_FLOOR_SENTINEL,
	type AccountBalanceConfig,
	type AmountPreset,
	type BackendAccount,
	type BackendPlannedPurchase,
	type BackendSchedule,
	type BackendTransaction,
	type CycleFulfillmentConfig,
	type DeterministicProjectionRequest,
	type EvaluationKind,
	type EvaluationResultEnvelope,
	type EvaluationTables,
	type FIPrincipalPolicy,
	type FinancialIndependenceConfig,
	type FinancialModel,
	type FinancialModelResponse,
	type NetWorthThresholdConfig,
	normalizeEvaluationResultTables,
	normalizeProjectionResult,
	type ProjectionResult,
	type ProjectionRuntimeSettings,
	type SafeSpendingSettings,
	type ServerStatus,
} from "./contracts.ts";
import type {
	Account as GeneratedAccount,
	AmountPreset as GeneratedAmountPreset,
	EvaluationResultTablesFinancialIndependenceItem,
	EvaluationTables as GeneratedEvaluationTables,
	FinancialModel as GeneratedFinancialModel,
	FinancialModelResponse as GeneratedFinancialModelResponse,
	PlannedPurchase as GeneratedPlannedPurchase,
	ProjectionRequestBody,
	ProjectionResult as GeneratedProjectionResult,
	ProjectionRuntimeSettings as GeneratedProjectionRuntimeSettings,
	SafeSpendingSettings as GeneratedSafeSpendingSettings,
	Schedule as GeneratedSchedule,
	StatusOutputBody,
	Transaction as GeneratedTransaction,
} from "./generated/model/index.ts";

describe("backend API contracts", () => {
	it("exposes finite account-bound sentinels for wire compatibility", () => {
		expect(NO_FLOOR_SENTINEL).toBe(-10_000_000_000_000);
		expect(NO_CEILING_SENTINEL).toBe(10_000_000_000_000);
	});

	it("normalizes evaluation envelopes from unknown server payloads", () => {
		const tables = normalizeEvaluationResultTables({
			financialIndependence: null,
			netWorthThreshold: [
				{
					instanceId: "target",
					status: "satisfied",
					deterministic: { reached: true, firstReachedDate: "2026-02-01" },
					probabilistic: null,
					diagnostics: [
						{
							code: "source",
							severity: "warning",
							message: "Missing source",
							relatedAccountIds: null,
							relatedTransactionIds: ["tx"],
						},
					],
				},
			],
			accountBalance: [],
			transactionFulfillment: [],
			cycleFulfillment: null,
		});
		expect(tables).toEqual({
			financialIndependence: [],
			netWorthThreshold: [
				{
					instanceId: "target",
					status: "satisfied",
					deterministic: { reached: true, firstReachedDate: "2026-02-01" },
					probabilistic: null,
					diagnostics: [
						{
							code: "source",
							severity: "warning",
							message: "Missing source",
							relatedAccountIds: undefined,
							relatedTransactionIds: ["tx"],
						},
					],
				},
			],
			accountBalance: [],
			transactionFulfillment: [],
			cycleFulfillment: [],
		});
		expect(() =>
			normalizeEvaluationResultTables({
				financialIndependence: [],
				netWorthThreshold: [
					{ instanceId: "missing-payload", name: "Missing", status: "warning" },
				],
				accountBalance: [],
				transactionFulfillment: [],
			}),
		).toThrow("invalid evaluation result envelope");
	});

	it("rejects malformed nested envelope payloads at normalization", () => {
		const tables = (overrides: Record<string, unknown>) => ({
			financialIndependence: [],
			netWorthThreshold: [],
			accountBalance: [],
			transactionFulfillment: [],
			cycleFulfillment: [],
			...overrides,
		});
		const fiRow = {
			annualDirectIncome: 1,
			annualExpenseTarget: 2,
			annualWithdrawalCapacity: 3,
			assetContributions: null,
			coverageRatio: 0.5,
			date: "2026-02-01",
			isCovered: false,
			isEligible: false,
			minimumNetWorth: 4,
			minimumNetWorthMet: true,
			netWorth: 5,
			selectedAssetBalance: 6,
			totalAnnualCapacity: 7,
		};
		expect(() =>
			normalizeEvaluationResultTables(
				tables({
					financialIndependence: [
						{
							instanceId: "fi",
							status: "warning",
							deterministic: {
								milestones: {
									firstCoverageDate: null,
									firstSelfSustainingDate: null,
								},
								rows: [{ ...fiRow, date: 20260201 }],
								runOutcomes: [],
							},
							probabilistic: null,
							diagnostics: [],
						},
					],
				}),
			),
		).toThrow("invalid evaluation result envelope");
		expect(() =>
			normalizeEvaluationResultTables(
				tables({
					transactionFulfillment: [
						{
							instanceId: "p",
							status: "warning",
							deterministic: {
								completionRate: "0.5",
								destinationLimitedAmount: 0,
								firstUnderfulfilledDate: null,
								realizedAmount: 1,
								requestedAmount: 2,
								unfulfilledAmount: 1,
							},
							probabilistic: null,
							diagnostics: [],
						},
					],
				}),
			),
		).toThrow("invalid evaluation result envelope");
		// A missing schema-required field is rejected, not defaulted by the
		// old optional checks.
		expect(() =>
			normalizeEvaluationResultTables(
				tables({
					cycleFulfillment: [
						{
							instanceId: "c",
							status: "warning",
							deterministic: {
								accountIds: ["cash"],
								budget: 10,
								cycleEnd: "2026-02-28",
								cycleStart: "2026-02-01",
								daysLeft: 0,
								daysTotal: 28,
								recordedSpend: 1,
								remaining: 9,
								scheduledSpend: 1,
								shortfall: 0,
								spent: 1,
								statementDay: 1,
								windowStart: "2026-02-01",
							},
							probabilistic: null,
							diagnostics: [],
						},
					],
				}),
			),
		).toThrow("invalid evaluation result envelope");
	});

	it("drops unknown result kinds instead of folding them into the typed tables", () => {
		const tables = normalizeEvaluationResultTables({
			financialIndependence: [],
			netWorthThreshold: [],
			accountBalance: [],
			transactionFulfillment: [],
			cycleFulfillment: [],
			futureKind: [
				{
					instanceId: "future",
					status: "satisfied",
					deterministic: null,
					probabilistic: null,
					diagnostics: [],
				},
			],
		});
		expect(tables).not.toHaveProperty("futureKind");
		expect(Object.keys(tables).sort()).toEqual([
			"accountBalance",
			"cycleFulfillment",
			"financialIndependence",
			"netWorthThreshold",
			"transactionFulfillment",
		]);
	});

	it("builds the projection result from unknown and rejects malformed totals", () => {
		const golden = {
			timeline: {
				rows: [
					{
						date: "2026-02-01",
						isHistorical: false,
						netWorth: 100,
						accountSnapshots: [{ accountId: "cash", balance: 100 }],
						externalInflowAmount: 1,
						externalOutflowAmount: 2,
						internalTransferAmount: 3,
					},
				],
			},
			accountSummaries: [
				{
					accountId: "cash",
					color: null,
					enabled: true,
					endingBalance: 100,
					name: "Cash",
					startingBalance: 90,
				},
			],
			totals: {
				externalInflowAmount: 1,
				externalOutflowAmount: 2,
				internalTransferAmount: 3,
			},
			milestones: {
				latestHistoricalDate: null,
				projectionStartDate: "2026-02-01",
			},
			summary: { currentNetWorth: 100, finalNetWorth: 200 },
			evaluations: {
				financialIndependence: [
					{
						instanceId: "fi",
						status: "satisfied",
						deterministic: {
							milestones: {
								firstCoverageDate: null,
								firstSelfSustainingDate: "2030-01-01",
							},
							rows: [
								{
									annualDirectIncome: 1,
									annualExpenseTarget: 2,
									annualWithdrawalCapacity: 3,
									assetContributions: [
										{
											accountId: "cash",
											annualWithdrawalCapacity: 1,
											balance: 2,
											withdrawalRate: 0.04,
										},
									],
									coverageRatio: 0.5,
									date: "2026-02-01",
									isCovered: false,
									isEligible: false,
									minimumNetWorth: 4,
									minimumNetWorthMet: true,
									netWorth: 5,
									selectedAssetBalance: 6,
									totalAnnualCapacity: 7,
								},
							],
							runOutcomes: [
								{
									candidateDate: "2030-01-01",
									cycleEstablished: false,
									initialCoverageMet: true,
									minimumNetWorthMet: true,
									status: "evaluated",
								},
							],
						},
						probabilistic: {
							fiCycleSuccessProbability: 0.9,
							selfSustainingDate: "2030-01-01",
							selfSustainingProbability: 0.8,
						},
						diagnostics: [],
					},
				],
				netWorthThreshold: [
					{
						instanceId: "t",
						status: "satisfied",
						deterministic: {
							reached: true,
							firstReachedDate: "2026-02-01",
						},
						probabilistic: null,
						diagnostics: null,
					},
				],
				accountBalance: [],
				transactionFulfillment: [
					{
						instanceId: "p",
						status: "warning",
						deterministic: {
							completionRate: 0.5,
							destinationLimitedAmount: 0,
							firstUnderfulfilledDate: null,
							realizedAmount: 1,
							requestedAmount: 2,
							unfulfilledAmount: 1,
						},
						probabilistic: {
							fulfilledRunCount: 3,
							fullFulfillmentProbability: 0.5,
							runCount: 4,
							unfulfilledAmountPercentiles: {
								p10: 0,
								p25: 1,
								p50: 2,
								p75: 3,
								p90: 4,
							},
						},
						diagnostics: [],
					},
				],
				cycleFulfillment: [
					{
						instanceId: "c",
						status: "not-satisfied",
						deterministic: {
							accountIds: ["cash"],
							budget: 10,
							cycleEnd: "2026-02-28",
							cycleStart: "2026-02-01",
							daysLeft: 0,
							daysTotal: 28,
							recordedSpend: 12,
							remaining: -2,
							scheduledSpend: 12,
							shortfall: 2,
							spent: 12,
							statementDay: 1,
							windowStart: "2026-02-01",
							withinBudget: false,
						},
						probabilistic: {
							runCount: 4,
							spentPercentiles: { p10: 0, p25: 1, p50: 2, p75: 3, p90: 4 },
							withinBudgetProbability: 0.5,
							withinBudgetRunCount: 2,
						},
						diagnostics: [],
					},
				],
			},
			transactionEvents: [
				{
					date: "2026-02-01",
					sequence: 1,
					origin: { transactionId: "salary" },
					requestedAmount: 10,
					realizedAmount: 10,
					accountDeltas: [{ accountId: "cash", delta: 10 }],
					bindingConstraints: [{ code: "x" }],
					availableAmount: 100,
					fulfillment: { unfulfilledAmount: 0 },
					fundingGap: {
						availableAmount: 5,
						entries: [
							{
								amount: 1,
								date: "2026-02-01",
								flow: "income",
								id: "e1",
								name: "Pay",
								transactionId: "salary",
							},
						],
						fundingAccountId: "cash",
						fundingAccountName: "Cash",
						openingBalance: 0,
						requiredAmount: 10,
						unfulfilledAmount: 5,
						windowStartDate: "2026-02-01",
					},
				},
			],
		};
		expect(normalizeProjectionResult(golden)).toEqual({
			...golden,
			evaluations: {
				...golden.evaluations,
				netWorthThreshold: [
					{
						...golden.evaluations.netWorthThreshold[0],
						diagnostics: [],
					},
				],
			},
		});
		expect(() =>
			normalizeProjectionResult({
				...golden,
				totals: { ...golden.totals, externalInflowAmount: "1" },
			}),
		).toThrow("invalid projection result");
	});
});

/** The client view may narrow values, but it must never drop or rename a
 * generated key: a snapshot change then fails this test at compile time. */
describe("generated payload key parity", () => {
	it("keeps the same keys as the generated model", () => {
		expectTypeOf<keyof FinancialModel>().toEqualTypeOf<
			keyof GeneratedFinancialModel
		>();
		expectTypeOf<keyof BackendAccount>().toEqualTypeOf<
			keyof GeneratedAccount
		>();
		expectTypeOf<keyof BackendTransaction>().toEqualTypeOf<
			keyof GeneratedTransaction
		>();
		expectTypeOf<keyof BackendSchedule>().toEqualTypeOf<
			keyof GeneratedSchedule
		>();
		expectTypeOf<keyof BackendPlannedPurchase>().toEqualTypeOf<
			keyof GeneratedPlannedPurchase
		>();
		expectTypeOf<keyof EvaluationTables>().toEqualTypeOf<
			keyof GeneratedEvaluationTables
		>();
		expectTypeOf<EvaluationKind>().toEqualTypeOf<
			keyof GeneratedEvaluationTables
		>();
		// Parser-required config fields are required on the client aliases.
		expectTypeOf<NetWorthThresholdConfig["target"]>().toEqualTypeOf<number>();
		expectTypeOf<AccountBalanceConfig["accountId"]>().toEqualTypeOf<string>();
		expectTypeOf<AccountBalanceConfig["target"]>().toEqualTypeOf<number>();
		expectTypeOf<CycleFulfillmentConfig["budget"]>().toEqualTypeOf<number>();
		expectTypeOf<
			FinancialIndependenceConfig["principalPolicy"]
		>().toEqualTypeOf<FIPrincipalPolicy>();
		expectTypeOf<
			FinancialIndependenceConfig["sources"][number]["included"]
		>().toEqualTypeOf<boolean>();
		expectTypeOf<
			FinancialIndependenceConfig["continuingTransactionIds"]
		>().toEqualTypeOf<string[]>();
		expectTypeOf<keyof EvaluationResultEnvelope>().toEqualTypeOf<
			keyof EvaluationResultTablesFinancialIndependenceItem
		>();
		expectTypeOf<keyof ProjectionResult>().toEqualTypeOf<
			keyof GeneratedProjectionResult
		>();
		expectTypeOf<keyof ProjectionRuntimeSettings>().toEqualTypeOf<
			keyof GeneratedProjectionRuntimeSettings
		>();
		expectTypeOf<keyof AmountPreset>().toEqualTypeOf<
			keyof GeneratedAmountPreset
		>();
		expectTypeOf<keyof SafeSpendingSettings>().toEqualTypeOf<
			keyof GeneratedSafeSpendingSettings
		>();
		expectTypeOf<keyof ServerStatus>().toEqualTypeOf<keyof StatusOutputBody>();
		expectTypeOf<keyof FinancialModelResponse>().toEqualTypeOf<
			keyof GeneratedFinancialModelResponse
		>();
		expectTypeOf<keyof DeterministicProjectionRequest>().toEqualTypeOf<
			Exclude<keyof ProjectionRequestBody, "model" | "overrides">
		>();
	});
});
