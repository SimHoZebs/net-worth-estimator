import type {
	FinancialModel,
	TransactionAmountResolution,
} from "../api/contracts.ts";
import type { Evaluation, Transaction } from "../domain/model.ts";
import {
	financialModelFixture,
	type FinancialModelFixture,
} from "./financialModel.ts";

const stamp = (date: string) =>
	Math.floor(Date.parse(`${date}T00:00:00Z`) / 1000);

export function fixtureAmount(row: Transaction): TransactionAmountResolution {
	return row.annualIncrease === 0
		? {
				resolver: "expression",
				config: { expression: String(row.amount) },
				inputs: {},
			}
		: {
				resolver: "expression",
				config: { expression: `${row.amount} * growth` },
				inputs: {
					growth: {
						source: "provider",
						provider: "growth-factor",
						arguments: {
							annualGrowthRate: row.annualIncrease / 100,
							startDate: row.startDate,
						},
					},
				},
			};
}

/** Build the financial model fixture from display rows. */
export function fixtureModel(
	data: FinancialModelFixture = financialModelFixture,
): FinancialModel {
	return {
		sourcePath: "/configs/household.json",
		accounts: data.accounts.map(
			({ id, name, kind, enabled, minBalance, maxBalance, color }) => ({
				id,
				name,
				kind,
				enabled,
				minBalance,
				maxBalance,
				color,
				statementClosingDay: null,
				statementClosingDaySource: null,
				kindSource: null,
			}),
		),
		checkpoints: data.accounts.map((account) => ({
			observedAt: account.observedAt ?? stamp(account.observedOn) + 86399,
			AccountId: account.id,
			Balance: account.balance,
			source: account.readOnly ? "banksync" : "user",
		})),
		transactions: data.transactions
			.filter((row) => row.kind === "transaction")
			.map((row) => ({
				id: row.id,
				name: row.name,
				sourceAccountId: row.fromId,
				destinations: row.destinations.length ? row.destinations : null,
				amount: fixtureAmount(row),
				postedTime: stamp(row.postedDate ?? row.startDate),
				transactionTime: stamp(row.startDate),
				enabled: row.enabled,
				source: row.syncOwned ? "banksync" : "user",
				pending: row.pending ?? false,
				void: row.void,
				...(row.claimScheduleId && row.claimOccurrenceDate
					? {
							claim: {
								scheduleId: row.claimScheduleId,
								occurrenceDate: row.claimOccurrenceDate,
							},
						}
					: {}),
			})),
		schedules: data.transactions
			.filter((row) => row.kind === "schedule")
			.map((row, priority) => ({
				id: row.id,
				name: row.name,
				sourceAccountId: row.fromId,
				destinations: row.destinations.length ? row.destinations : null,
				amount: fixtureAmount(row),
				recurrence: { unit: "month", interval: 1, monthlyMode: "byDate" },
				startDate: row.startDate,
				endDate: row.endDate,
				annualCap: null,
				priority,
				enabled: row.enabled,
			})),
		plannedPurchases: data.plannedPurchases.map((row, priority) => ({
			id: row.id,
			name: row.name,
			cost: row.amount,
			fundingAccountId: row.fromId ?? "",
			earliestDate: row.startDate,
			priority,
			enabled: row.enabled,
			setAsidePerPaycheck: row.setAsidePerPaycheck,
		})),
		paymentTerms: data.paymentTerms ?? [],
		evaluations: {
			financialIndependence: [],
			transactionFulfillment: [],
			cycleFulfillment: [],
			netWorthThreshold: data.evaluations
				.filter(
					(row): row is Extract<Evaluation, { kind: "netWorthThreshold" }> =>
						row.kind === "netWorthThreshold",
				)
				.map((row) => ({
					instanceId: row.instanceId,
					name: row.name,
					enabled: row.enabled,
					config: row.config,
				})),
			accountBalance: data.evaluations
				.filter(
					(row): row is Extract<Evaluation, { kind: "accountBalance" }> =>
						row.kind === "accountBalance",
				)
				.map((row) => ({
					instanceId: row.instanceId,
					name: row.name,
					enabled: row.enabled,
					config: row.config,
				})),
		},
	};
}
