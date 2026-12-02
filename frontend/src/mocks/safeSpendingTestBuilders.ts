import type { Schedule } from "@/api/generated/model/schedule.ts";
import type { SafeSpendingSettings } from "@/api/contracts.ts";
import type { Account, Transaction } from "@/domain/model.ts";
import { financialModelFixture } from "@/mocks/financialModel.ts";

/** Shared Safe Spending test builders. Produce the exact objects tests used. */

export function transaction(
	id: string,
	overrides: Partial<Transaction> = {},
): Transaction {
	return {
		...financialModelFixture.transactions[0]!,
		id,
		name: id,
		kind: "transaction",
		amount: 10,
		amountKnown: true,
		fromId: "card",
		toId: null,
		destinations: [],
		startDate: "2026-11-10",
		endDate: null,
		enabled: true,
		readOnly: false,
		void: false,
		pending: false,
		transactionTime: null,
		...overrides,
	};
}

export function schedule(overrides: Partial<Schedule> = {}): Schedule {
	return {
		id: "income",
		name: "Income",
		amount: {
			resolver: "expression",
			config: { expression: "1000" },
			inputs: {},
		},
		annualCap: null,
		destinations: ["checking"],
		enabled: true,
		endDate: null,
		priority: 0,
		recurrence: { unit: "month", interval: 1, monthlyMode: "byDate" },
		sourceAccountId: null,
		startDate: "2026-01-01",
		...overrides,
	};
}

export function account(overrides: Partial<Account> = {}): Account {
	return {
		id: "account",
		name: "Account",
		kind: "cash",
		enabled: true,
		archived: false,
		balance: 0,
		minBalance: 0,
		maxBalance: null,
		color: null,
		observedOn: "2026-01-31",
		balanceCheck: true,
		source: "Manual entry",
		readOnly: false,
		displayBasis: "available",
		...overrides,
	};
}

export const defaultSafeSpendingSettings: SafeSpendingSettings = {
	cycleStartDay: 20,
	cardPayoffDay: 30,
	savingsTarget: 0,
	cardAccountIds: null,
	cashAccountIds: null,
	incomeScheduleIds: [],
	billScheduleIds: null,
};
