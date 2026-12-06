import type { Schedule } from "@/api/generated/model/schedule.ts";
import type { SafeSpendingBill } from "@/api/generated/model/safeSpendingBill.ts";
import type { SafeSpendingPaycheck } from "@/api/generated/model/safeSpendingPaycheck.ts";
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

export function bill(
	overrides: Partial<SafeSpendingBill> = {},
): SafeSpendingBill {
	return {
		id: "schedule:bill:2026-11-01",
		transactionId: null,
		actualDate: null,
		scheduleId: "bill",
		accountId: "checking",
		name: "bill",
		date: "2026-11-01",
		amount: 10,
		status: "unpaid",
		...overrides,
	};
}

export function paycheck(
	overrides: Partial<SafeSpendingPaycheck> = {},
): SafeSpendingPaycheck {
	return {
		date: "2026-11-30",
		periodEnd: "2026-12-29",
		amount: 1000,
		received: false,
		statements: [],
		billsTotal: 0,
		billsPaid: 0,
		billsScheduled: 0,
		bills: [],
		savingsGoal: 0,
		left: 1000,
		cashLow: 1000,
		purchases: [],
		purchasesTotal: 0,
		...overrides,
	};
}

export const defaultSafeSpendingSettings: SafeSpendingSettings = {
	cardPayoffDay: 30,
	savingsTarget: 0,
	cardAccountIds: null,
	cashAccountIds: null,
	incomeScheduleIds: null,
	billScheduleIds: null,
};
