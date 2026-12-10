import { describe, expect, it } from "vitest";
import {
	EVALUATION_OUTCOME_RENDERERS,
	type EvaluationOutcomeContext,
} from "./evalOutcomes.ts";
import { evaluationFromInstance } from "../domain/model.ts";
import type {
	AccountBalanceEnvelope,
	CycleFulfillmentEnvelope,
	NetWorthThresholdEnvelope,
	TransactionFulfillmentEnvelope,
} from "./contracts.ts";
import type { TransactionResult } from "../domain/result.ts";

function context(
	overrides: Partial<EvaluationOutcomeContext> = {},
): EvaluationOutcomeContext {
	return {
		currentNetWorth: 60,
		accountBalances: new Map([
			[
				"cash",
				{
					accountId: "cash",
					name: "Cash",
					color: null,
					enabled: true,
					startingBalance: 100,
					endingBalance: 200,
				},
			],
		]),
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

function reachedEnvelope(
	overrides: Partial<NetWorthThresholdEnvelope> = {},
): NetWorthThresholdEnvelope {
	return {
		instanceId: "t",
		status: "satisfied",
		deterministic: { reached: true, firstReachedDate: "2027-06-01" },
		probabilistic: {
			probability: 0.8,
			p10ReachedDate: "2027-01-01",
			medianReachedDate: "2027-06-01",
			p90ReachedDate: "2028-01-01",
		},
		diagnostics: [],
		...overrides,
	};
}

describe("reached-date outcome rendering", () => {
	it("shows a threshold reached only in the future as satisfied", () => {
		const display = EVALUATION_OUTCOME_RENDERERS.netWorthThreshold(
			threshold,
			reachedEnvelope(),
			context(),
		);
		expect(display.status).toBe("satisfied");
		expect(display.reached).toBe(true);
		expect(display.alreadyMet).toBe(false);
		expect(display.firstDate).toBe("2027-06-01");
		expect(display.current).toBe(60);
	});

	it("marks already met when the first projected row is historical-start-relative", () => {
		// Historical start shape: the start row is historical, so the first
		// projected row (and first possible reached date) is later.
		const display = EVALUATION_OUTCOME_RENDERERS.netWorthThreshold(
			threshold,
			reachedEnvelope({
				deterministic: { reached: true, firstReachedDate: "2026-02-01" },
			}),
			context({
				projectionStartDate: "2026-01-31",
				firstProjectedDate: "2026-02-01",
			}),
		);
		expect(display.alreadyMet).toBe(true);
	});

	it("marks already met only when first reached at the first projected date", () => {
		const display = EVALUATION_OUTCOME_RENDERERS.netWorthThreshold(
			threshold,
			reachedEnvelope({
				deterministic: { reached: true, firstReachedDate: "2026-01-01" },
			}),
			context(),
		);
		expect(display.alreadyMet).toBe(true);
	});

	it("keeps warning and indeterminate distinct and never rewrites the name", () => {
		const warning = EVALUATION_OUTCOME_RENDERERS.netWorthThreshold(
			threshold,
			reachedEnvelope({ status: "warning" }),
			context(),
		);
		const indeterminate = EVALUATION_OUTCOME_RENDERERS.netWorthThreshold(
			threshold,
			undefined,
			context(),
		);
		expect(warning.status).toBe("warning");
		expect(indeterminate.status).toBe("indeterminate");
		expect(warning.evaluation.name).toBe("Target");
		expect(indeterminate.evaluation.name).toBe("Target");
		expect(warning.outcomeText).not.toBe(indeterminate.outcomeText);
	});

	it("reads the account balance starting balance and target from its config", () => {
		const balance = evaluationFromInstance("accountBalance", {
			instanceId: "b",
			name: "Cash cushion",
			enabled: true,
			config: { target: 300, accountId: "cash" },
		});
		const envelope: AccountBalanceEnvelope = {
			...reachedEnvelope(),
			instanceId: "b",
		};
		const display = EVALUATION_OUTCOME_RENDERERS.accountBalance(
			balance,
			envelope,
			context({
				projectionStartDate: "2026-01-31",
				firstProjectedDate: "2027-06-01",
			}),
		);
		expect(display.current).toBe(100);
		// The fixture envelope first reaches target on the first projected
		// date for this context, so the balance check is already met.
		expect(display.alreadyMet).toBe(true);
		expect(display.evaluation.kind).toBe("accountBalance");
	});
});

describe("funding and cycle outcome rendering", () => {
	const funding = evaluationFromInstance("transactionFulfillment", {
		instanceId: "p",
		name: "Funding gaps",
		enabled: true,
		config: { transactionIds: null },
	});

	function transactionEnvelope(
		overrides: Partial<TransactionFulfillmentEnvelope> = {},
	): TransactionFulfillmentEnvelope {
		return {
			instanceId: "p",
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
			...overrides,
		};
	}

	it("uses backend fulfillment numbers and status", () => {
		const display = EVALUATION_OUTCOME_RENDERERS.transactionFulfillment(
			funding,
			transactionEnvelope(),
			context(),
		);
		expect(display.status).toBe("not-satisfied");
		expect(display.outcomeDate).toBe("2026-05-01");
		expect(display.progress?.fraction).toBe(0.87);

		const satisfied = EVALUATION_OUTCOME_RENDERERS.transactionFulfillment(
			funding,
			transactionEnvelope({
				status: "satisfied",
				deterministic: {
					completionRate: 1,
					destinationLimitedAmount: 0,
					firstUnderfulfilledDate: null,
					realizedAmount: 1000,
					requestedAmount: 1000,
					unfulfilledAmount: 0,
				},
			}),
			context(),
		);
		expect(satisfied.outcomeText).toBe("No projected funding gaps");
	});

	it("lists exactly the backend funding-gap evidence entries", () => {
		const evidence = {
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
				{
					id: "bill-1",
					transactionId: "bill",
					date: "2026-02-06",
					name: "Bill",
					amount: -300,
					flow: "expense",
				},
			],
		};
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
			fundingGap: evidence,
		};
		const display = EVALUATION_OUTCOME_RENDERERS.transactionFulfillment(
			funding,
			transactionEnvelope(),
			context({ transactions: [event] }),
		);
		expect(display.fundingGaps).toHaveLength(1);
		expect(display.fundingGaps[0]).toMatchObject({
			id: "bigbill-2026-02-07-0",
			name: "Big bill",
			fundingAccount: { id: "checking", name: "Everyday checking" },
			openingBalance: 1000,
			requiredAmount: 1500,
			unfulfilledAmount: 300,
		});
		expect(display.fundingGaps[0]?.transactions).toEqual([
			{
				id: "salary-1",
				date: "2026-02-05",
				name: "Salary",
				amount: 500,
				kind: "income",
			},
			{
				id: "bill-1",
				date: "2026-02-06",
				name: "Bill",
				amount: -300,
				kind: "other",
			},
		]);
	});

	it("uses saved transaction categories for funding-gap entry kinds", () => {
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
						id: "rent-1",
						transactionId: "rent",
						date: "2026-02-01",
						name: "Rent",
						amount: -1200,
						flow: "expense",
					},
					{
						id: "salary-1",
						transactionId: "salary",
						date: "2026-02-05",
						name: "Salary",
						amount: 500,
						flow: "income",
					},
					{
						id: "mystery-1",
						transactionId: "mystery",
						date: "2026-02-06",
						name: "Mystery spend",
						amount: -100,
						flow: "expense",
					},
				],
			},
		};
		const display = EVALUATION_OUTCOME_RENDERERS.transactionFulfillment(
			funding,
			transactionEnvelope(),
			context({
				transactions: [event],
				model: {
					accounts: [],
					transactions: [
						{ id: "rent", name: "Rent", category: "RENT_AND_UTILITIES" },
						{ id: "salary", name: "Salary", category: "INCOME" },
					],
					schedules: [],
				},
			}),
		);
		expect(
			display.fundingGaps[0]?.transactions.map((entry) => entry.kind),
		).toEqual(["housing", "income", "other"]);
	});

	it("maps leaves, provisional hints, and broad groups through their category group", () => {
		const cases = [
			["FOOD_AND_DRINK", "groceries"],
			["FOOD_AND_DRINK_GROCERIES", "groceries"],
			["FOOD_AND_DRINK_DINING_OUT", "groceries"],
			["FOOD_AND_DRINK_COFFEE", "groceries"],
			["RENT_AND_UTILITIES", "housing"],
			["RENT_AND_UTILITIES_HOUSING_BILLS", "housing"],
			["RENT_AND_UTILITIES_PHONE", "housing"],
			["HOME_IMPROVEMENT", "repair"],
			["GOVERNMENT_AND_NON_PROFIT", "tax"],
			["GOVERNMENT_AND_NON_PROFIT_TAXES_AND_GOVERNMENT_FEES", "tax"],
			["GOVERNMENT_AND_NON_PROFIT_DONATIONS", "tax"],
			["TRANSFER_IN", "transfer"],
			["TRANSFER_IN_ACCOUNT_TRANSFER", "transfer"],
			["TRANSFER_IN_FROM_PEOPLE", "transfer"],
			["TRANSFER_OUT", "transfer"],
			["TRANSFER_OUT_ACCOUNT_TRANSFER", "transfer"],
			["TRANSFER_OUT_PAYMENTS_TO_PEOPLE", "transfer"],
			["INCOME", "income"],
			["FUTURE_CATEGORY", "other"],
		] as const;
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
				entries: cases.map(([id], index) => ({
					id: `${id}-${index}`,
					transactionId: id,
					date: "2026-02-01",
					name: id,
					amount: -100,
					flow: "expense",
				})),
			},
		};
		const display = EVALUATION_OUTCOME_RENDERERS.transactionFulfillment(
			funding,
			transactionEnvelope(),
			context({
				transactions: [event],
				model: {
					accounts: [],
					transactions: cases.map(([id]) => ({
						id,
						name: id,
						category: id,
					})),
					schedules: [],
				},
			}),
		);

		expect(
			display.fundingGaps[0]?.transactions.map((entry) => entry.kind),
		).toEqual(cases.map(([, kind]) => kind));
	});

	it("skips evidence whose shortfall rounds to zero", () => {
		const event: TransactionResult = {
			date: "2026-02-07",
			transactionId: "bigbill",
			name: "Big bill",
			requested: 100,
			realized: 100,
			fromId: "checking",
			toId: null,
			available: 100,
			constraint: "Protected account balance",
			accountDeltas: [{ accountId: "checking", delta: -100 }],
			fulfillment: { unfulfilledAmount: 0 },
			fundingGap: {
				fundingAccountId: "checking",
				fundingAccountName: "Everyday checking",
				openingBalance: 1000,
				requiredAmount: 100,
				availableAmount: 100,
				unfulfilledAmount: 0,
				windowStartDate: "2026-02-01",
				entries: [],
			},
		};
		const display = EVALUATION_OUTCOME_RENDERERS.transactionFulfillment(
			funding,
			transactionEnvelope(),
			context({ transactions: [event] }),
		);
		expect(display.fundingGaps).toEqual([]);
	});

	it("uses backend cycle spend numbers and status", () => {
		const cycle = evaluationFromInstance("cycleFulfillment", {
			instanceId: "c",
			name: "Monthly spend",
			enabled: true,
			config: { accountIds: ["cash"], statementDay: 1, budget: 5000 },
		});
		const envelope: CycleFulfillmentEnvelope = {
			instanceId: "c",
			status: "not-satisfied",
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
		};
		const display = EVALUATION_OUTCOME_RENDERERS.cycleFulfillment(
			cycle,
			envelope,
			context(),
		);
		expect(display.outcomeText).toBe("Over budget");
		expect(display.progress).toMatchObject({
			fraction: 1.12,
			current: "$5,600.00",
		});
	});
});
