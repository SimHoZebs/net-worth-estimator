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
	normalizeAccountBalances,
	normalizeCheckpointList,
	normalizeEvaluationResultTables,
	normalizeEvaluationSummary,
	normalizePaymentTermsList,
	normalizePlannedPurchases,
	normalizeProjectionResult,
	normalizeSafeSpendingSummary,
	normalizeScheduleList,
	normalizeSpendingReview,
	normalizeTransactionCatalog,
	normalizeTransactionList,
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
					deterministic: {
						alreadyMet: false,
						reached: true,
						firstReachedDate: "2026-02-01",
					},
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
					deterministic: {
						alreadyMet: false,
						reached: true,
						firstReachedDate: "2026-02-01",
					},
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
							alreadyMet: false,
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
						probabilistic: null,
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
						probabilistic: null,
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
								iconKind: "income",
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

	it("rejects malformed saved-model row lists at normalization", () => {
		const amount = {
			resolver: "expression",
			config: { expression: "1" },
			inputs: {},
		};
		const recurrence = { unit: "month", interval: 1, monthlyMode: "byDate" };
		const balances = {
			accounts: [
				{
					id: "checking",
					name: "Checking",
					kind: "cash",
					displayBasis: "available",
					enabled: true,
					archived: false,
					hasCheckpoint: true,
					syncOwned: false,
					readOnly: false,
					balance: 10,
					observedOn: "2026-01-01",
					minBalance: null,
					maxBalance: null,
					kindSource: null,
					statementClosingDay: null,
					statementClosingDaySource: null,
				},
			],
			asOf: "2026-01-01",
			revision: "r1",
		};
		expect(normalizeAccountBalances(balances).accounts[0]?.kind).toBe("cash");
		expect(() =>
			normalizeAccountBalances({
				...balances,
				accounts: [{ ...balances.accounts[0], kind: "mystery" }],
			}),
		).toThrow("invalid account kind");
		expect(() =>
			normalizeAccountBalances({ ...balances, accounts: null }),
		).toThrow("invalid saved model");

		const transactions = {
			transactions: [
				{
					id: "tx",
					name: "Paycheck",
					sourceAccountId: null,
					destinations: ["checking"],
					amount,
					startDate: "2026-01-01",
					endDate: null,
					enabled: true,
					syncOwned: false,
					annualIncreasePercent: 0,
				},
			],
			revision: "r1",
		};
		expect(normalizeTransactionList(transactions).transactions).toHaveLength(1);
		expect(() =>
			normalizeTransactionList({
				...transactions,
				transactions: [
					{ ...transactions.transactions[0], destinations: "checking" },
				],
			}),
		).toThrow("invalid saved model");
		expect(() =>
			normalizeTransactionList({
				...transactions,
				transactions: [
					{ ...transactions.transactions[0], category: "MYSTERY" },
				],
			}),
		).toThrow("invalid transaction category");
		// Transaction-row categorySource has no wire enum and stays plain.
		expect(
			normalizeTransactionList({
				...transactions,
				transactions: [
					{
						...transactions.transactions[0],
						category: "INCOME",
						categorySource: "anything",
					},
				],
			}).transactions[0]?.categorySource,
		).toBe("anything");

		const schedules = {
			schedules: [
				{
					id: "salary",
					name: "Salary",
					sourceAccountId: null,
					destinations: ["checking"],
					amount,
					recurrence,
					startDate: "2026-01-01",
					endDate: null,
					annualCap: null,
					priority: 1,
					enabled: true,
					annualIncreasePercent: 0,
				},
			],
			revision: "r1",
		};
		expect(normalizeScheduleList(schedules).schedules).toHaveLength(1);
		expect(() =>
			normalizeScheduleList({
				...schedules,
				schedules: [
					{
						...schedules.schedules[0],
						recurrence: { ...recurrence, unit: "fortnight" },
					},
				],
			}),
		).toThrow("invalid recurrence unit");

		const purchases = {
			plannedPurchases: [
				{
					id: "bike",
					name: "Bike",
					cost: 100,
					earliestDate: "2026-02-01",
					enabled: true,
					priority: 0,
					setAsidePerPaycheck: null,
				},
			],
			revision: "r1",
		};
		expect(normalizePlannedPurchases(purchases).plannedPurchases).toHaveLength(
			1,
		);
		expect(() =>
			normalizePlannedPurchases({
				...purchases,
				plannedPurchases: [{ ...purchases.plannedPurchases[0], cost: "100" }],
			}),
		).toThrow("invalid saved model");

		const catalog = {
			items: [{ id: "tx", kind: "transaction", name: "Paycheck" }],
			revision: "r1",
		};
		expect(normalizeTransactionCatalog(catalog).items).toHaveLength(1);
		expect(() =>
			normalizeTransactionCatalog({ items: [{ id: "tx" }], revision: "r1" }),
		).toThrow("invalid saved model");

		const terms = {
			paymentTerms: [{ accountId: "card", dueDay: 15, minimumFixed: 25 }],
			revision: "r1",
		};
		expect(normalizePaymentTermsList(terms).paymentTerms).toHaveLength(1);
		expect(() =>
			normalizePaymentTermsList({
				paymentTerms: [{ accountId: "card", dueDay: "15" }],
			}),
		).toThrow("invalid saved model");

		const checkpoints = {
			checkpoints: [
				{ AccountId: "checking", Balance: 10, observedAt: 1_700_000_000 },
			],
			revision: "r1",
		};
		expect(normalizeCheckpointList(checkpoints).checkpoints).toHaveLength(1);
		expect(() =>
			normalizeCheckpointList({
				...checkpoints,
				checkpoints: [{ AccountId: "checking", Balance: 10 }],
			}),
		).toThrow("invalid saved model");

		const summary = {
			evaluations: {
				financialIndependence: [
					{
						instanceId: "fi",
						name: "FI",
						enabled: true,
						config: { target: 1 },
					},
				],
				netWorthThreshold: [],
				accountBalance: [],
				transactionFulfillment: [],
				cycleFulfillment: [],
			},
			revision: "r1",
		};
		expect(
			normalizeEvaluationSummary(summary).evaluations.financialIndependence,
		).toHaveLength(1);
		expect(() =>
			normalizeEvaluationSummary({
				...summary,
				evaluations: {
					...summary.evaluations,
					financialIndependence: [{ instanceId: "fi", enabled: true }],
				},
			}),
		).toThrow("invalid saved model");
	});

	it("rejects malformed Safe Spending summary and activity at normalization", () => {
		const activityRow = {
			transactionId: "tx",
			date: "2026-01-02",
			sortDate: "2026-01-02",
			name: "Groceries",
			direction: "out",
			flow: "expense",
			amount: 10,
			spendingAmount: -10,
			spendingAmountUnknown: false,
			amountKnown: true,
			pending: false,
			sourceAccountId: "checking",
			destinations: [] as string[],
		};
		const summary = {
			candidateBillScheduleIds: [],
			candidateCardAccountIds: [],
			candidateCashAccountIds: [],
			candidateIncomeScheduleIds: [],
			cash: {
				available: 100,
				dueBeforeNextPaycheck: null,
				dueItems: [],
				paycheckToday: null,
				spare: 90,
			},
			cashAsOf: "2026-01-02",
			effectiveBillScheduleIds: [],
			effectiveCardAccountIds: [],
			effectiveCashAccountIds: ["checking"],
			effectiveIncomeScheduleIds: [],
			forecastCashRoom: 90,
			nextPaycheck: null,
			paychecks: [],
			periodStart: "2026-01-01",
			plannedPurchases: [],
			reasons: [],
			shownPaychecks: [],
		};
		expect(normalizeSafeSpendingSummary(summary).cashAsOf).toBe("2026-01-02");
		expect(() =>
			normalizeSafeSpendingSummary({
				...summary,
				effectiveCashAccountIds: "checking",
			}),
		).toThrow("invalid Safe Spending summary");
		expect(() =>
			normalizeSafeSpendingSummary({ ...summary, paychecks: [{ date: 1 }] }),
		).toThrow("invalid Safe Spending summary");

		const activity = {
			byCard: [],
			cashPayments: [],
			cashPaymentsTotal: null,
			count: 1,
			spending: [activityRow],
			total: 10,
		};
		const review = {
			activity,
			anchor: "2026-01-02",
			anchoredActivity: [activityRow],
			cashAsOf: "2026-01-02",
			count: 1,
			groups: [],
			merchants: [],
			periodEnd: "2026-01-31",
			periodKind: "calendarMonth",
			periodStart: "2026-01-01",
			recurring: [],
			revision: "r1",
			through: "2026-01-02",
			total: 10,
			uncategorized: {
				average: null,
				count: 0,
				total: null,
				transactionIds: [],
				typical: null,
			},
		};
		expect(normalizeSpendingReview(review).activity.spending).toHaveLength(1);
		expect(() =>
			normalizeSpendingReview({
				...review,
				activity: {
					...activity,
					spending: [{ ...activityRow, direction: "sideways" }],
				},
			}),
		).toThrow("invalid activity direction");
		expect(() =>
			normalizeSpendingReview({
				...review,
				anchoredActivity: [{ ...activityRow, amount: "10" }],
			}),
		).toThrow("invalid spending review");

		const paycheck = {
			amount: null,
			bills: [
				{
					amount: null,
					date: "2026-01-01",
					id: "bill",
					name: "Rent",
					scheduleId: null,
					status: "paid",
					transactionId: null,
				},
			],
			billsPaid: null,
			billsScheduled: null,
			cashLow: null,
			date: "2026-01-01",
			left: null,
			purchases: [{ amount: 10, kind: "buy", purchaseId: "bike" }],
			purchasesTotal: null,
			received: true,
			savingsGoal: 0,
			statements: [
				{
					amount: null,
					cardAccountId: "card",
					close: "2026-01-31",
					kind: "closed",
					outstanding: null,
					start: "2026-01-01",
				},
			],
		};
		expect(
			normalizeSafeSpendingSummary({ ...summary, paychecks: [paycheck] })
				.paychecks,
		).toHaveLength(1);
		expect(() =>
			normalizeSafeSpendingSummary({
				...summary,
				cash: {
					...summary.cash,
					dueItems: [{ amount: null, date: "2026-01-01", kind: "mystery" }],
				},
			}),
		).toThrow("invalid due item kind");
		expect(() =>
			normalizeSafeSpendingSummary({
				...summary,
				paychecks: [
					{
						...paycheck,
						bills: [{ ...paycheck.bills[0], status: "mystery" }],
					},
				],
			}),
		).toThrow("invalid paycheck bill status");
		expect(() =>
			normalizeSafeSpendingSummary({
				...summary,
				paychecks: [
					{
						...paycheck,
						purchases: [{ ...paycheck.purchases[0], kind: "mystery" }],
					},
				],
			}),
		).toThrow("invalid planned purchase draw kind");
		expect(() =>
			normalizeSafeSpendingSummary({
				...summary,
				paychecks: [
					{
						...paycheck,
						statements: [{ ...paycheck.statements[0], kind: "mystery" }],
					},
				],
			}),
		).toThrow("invalid paycheck statement kind");

		expect(() =>
			normalizeSpendingReview({
				...review,
				activity: {
					...activity,
					spending: [{ ...activityRow, category: "MYSTERY" }],
				},
			}),
		).toThrow("invalid activity category");
		expect(() =>
			normalizeSpendingReview({
				...review,
				activity: {
					...activity,
					spending: [{ ...activityRow, categorySource: "mystery" }],
				},
			}),
		).toThrow("invalid activity category source");
		expect(() =>
			normalizeSpendingReview({
				...review,
				groups: [
					{
						average: null,
						categories: [
							{
								average: null,
								category: "MYSTERY",
								count: 1,
								total: null,
								transactionIds: [],
								typical: null,
							},
						],
						count: 1,
						group: "INCOME",
						needsCategoryCount: 0,
						needsCategoryTotal: null,
						needsCategoryTransactionIds: [],
						total: null,
						transactionIds: [],
						typical: null,
					},
				],
			}),
		).toThrow("invalid spending category");
		const recurringCharge = {
			date: "2026-01-01",
			name: "Rent",
			scheduleId: "rent",
			scheduleName: "Rent",
			spendingAmount: -1200,
			transactionId: "tx",
		};
		expect(() =>
			normalizeSpendingReview({
				...review,
				recurring: [{ ...recurringCharge, category: "MYSTERY" }],
			}),
		).toThrow("invalid recurring charge category");
		expect(() =>
			normalizeSpendingReview({
				...review,
				recurring: [{ ...recurringCharge, categorySource: "mystery" }],
			}),
		).toThrow("invalid recurring charge category source");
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
