import { describe, expect, it } from "vitest";
import { EVALUATION_OUTCOME_RENDERERS } from "./evalOutcomes.ts";
import { evaluationFromInstance } from "../domain/model.ts";
import type { TransactionResult } from "../domain/result.ts";
import type {
	FinancialModel,
	TransactionEvent,
	ProjectionResult,
} from "./contracts.ts";
import { projectionTransactions } from "./projectionTransactions.ts";

function serverProjection(events: TransactionEvent[]): ProjectionResult {
	return {
		timeline: { rows: [] },
		accountSummaries: [],
		totals: {
			externalInflowAmount: 0,
			externalOutflowAmount: 0,
			internalTransferAmount: 0,
		},
		milestones: {
			latestHistoricalDate: null,
			projectionStartDate: "2026-01-31",
		},
		summary: { currentNetWorth: 0, finalNetWorth: 0 },
		evaluations: {
			financialIndependence: [],
			netWorthThreshold: [],
			accountBalance: [],
			transactionFulfillment: [],
			cycleFulfillment: [],
		},
		transactionEvents: events,
	};
}

function event(overrides: Partial<TransactionEvent> = {}): TransactionEvent {
	return {
		date: "2026-02-05",
		sequence: 1,
		origin: { transactionId: "bill" },
		requestedAmount: 200,
		realizedAmount: 100,
		accountDeltas: [{ accountId: "checking", delta: -100 }],
		bindingConstraints: [{ type: "source-floor", accountId: "checking" }],
		availableAmount: 100,
		fulfillment: { unfulfilledAmount: 100 },
		fundingGap: {
			fundingAccountId: "checking",
			fundingAccountName: "Everyday checking",
			openingBalance: 200,
			requiredAmount: 200,
			availableAmount: 100,
			unfulfilledAmount: 100,
			windowStartDate: "2026-02-01",
			entries: [],
		},
		...overrides,
	};
}


function fundingGapsOf(transactions: TransactionResult[]) {
	return EVALUATION_OUTCOME_RENDERERS.transactionFulfillment(
		evaluationFromInstance("transactionFulfillment", {
			instanceId: "funding",
			name: "Funding gaps",
			enabled: true,
			config: { transactionIds: null },
		}),
		{
			instanceId: "funding",
			status: "not-satisfied",
			deterministic: {
				completionRate: 0.5,
				destinationLimitedAmount: 0,
				firstUnderfulfilledDate: "2026-02-05",
				realizedAmount: 100,
				requestedAmount: 200,
				unfulfilledAmount: 100,
			},
			probabilistic: null,
			diagnostics: [],
		},
		{
			currentNetWorth: 0,
			accountBalances: new Map(),
			projectionStartDate: "2026-01-31",
			firstProjectedDate: "2026-02-05",
			transactions,
			model: null,
			horizonEndDate: null,
		},
	).fundingGaps;
}

describe("projection transaction evidence", () => {
	it("retains canonical fulfillment without a configured evaluation", () => {
		const transactions = projectionTransactions(
			serverProjection([event()]),
			null,
		);
		expect(transactions[0]).toMatchObject({
			transactionId: "bill",
			fromId: "checking",
			available: 100,
			constraintTypes: ["source-floor"],
			fulfillment: { unfulfilledAmount: 100 },
			fundingGap: expect.objectContaining({
				fundingAccountId: "checking",
				unfulfilledAmount: 100,
			}),
		});
		const gaps = fundingGapsOf(transactions);
		expect(gaps).toHaveLength(1);
		expect(gaps[0]?.unfulfilledAmount).toBe(100);
	});

	it("does not list a funding gap without backend evidence", () => {
		const transactions = projectionTransactions(
			serverProjection([
				event({
					bindingConstraints: [
						{ type: "destination-ceiling", accountIds: ["loan"] },
					],
					fulfillment: { unfulfilledAmount: 0 },
					fundingGap: undefined,
				}),
			]),
			null,
		);
		expect(transactions[0]?.constraintTypes).toEqual(["destination-ceiling"]);
		expect(fundingGapsOf(transactions)).toEqual([]);
	});

	it("does not invent a constraint label from rounded amounts", () => {
		const transactions = projectionTransactions(
			serverProjection([
				event({
					bindingConstraints: [],
					fulfillment: { unfulfilledAmount: 0.5 },
					realizedAmount: 199.5,
				}),
			]),
			null,
		);
		expect(transactions[0]?.constraint).toBeNull();
		expect(transactions[0]?.fulfillment?.unfulfilledAmount).toBe(0.5);
	});

	it("preserves same-day execution order and excludes historical events", () => {
		const transactions = projectionTransactions(
			serverProjection([
				event({ date: "2026-01-30", sequence: 0 }),
				event({
					sequence: 1,
					origin: { transactionId: "z-first" },
				}),
				event({
					sequence: 2,
					origin: { transactionId: "a-second" },
				}),
			]),
			null,
		);
		expect(
			transactions.map((transaction) => transaction.transactionId),
		).toEqual(["z-first", "a-second"]);
	});

	it("resolves names from the model index with transactions winning ties", () => {
		const model = {
			checkpoints: [],
			transactions: [
				{
					id: "bill",
					name: "Electric bill",
					sourceAccountId: "checking",
					destinations: ["utility"],
					enabled: true,
				},
			],
			schedules: [
				{
					id: "bill",
					name: "Stale rule bill",
					sourceAccountId: "savings",
					destinations: ["utility"],
					enabled: true,
				},
			],
		} as unknown as FinancialModel;
		const transactions = projectionTransactions(
			serverProjection([event()]),
			model,
		);
		expect(transactions[0]).toMatchObject({
			transactionId: "bill",
			name: "Electric bill",
			fromId: "checking",
			toId: "utility",
		});
	});
});
