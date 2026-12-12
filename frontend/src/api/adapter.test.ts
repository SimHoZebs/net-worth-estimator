import { describe, expect, it } from "vitest";
import {
	isHistoricalTransaction,
	visibleAccounts,
	visibleTransactions,
	type Account,
	type Transaction,
} from "../domain/model.ts";
import {
	balanceRowBounds,
	balanceRowToDisplay,
	plannedPurchaseRowToDisplay,
} from "./adapter.ts";
import type { AccountBalanceRow } from "./generated/model/accountBalanceRow.ts";
import {
	type BackendPlannedPurchase,
	NO_CEILING_SENTINEL,
	NO_FLOOR_SENTINEL,
} from "./contracts.ts";

function balanceRow(
	overrides: Partial<AccountBalanceRow> = {},
): AccountBalanceRow {
	return {
		archived: false,
		balance: 100,
		enabled: true,
		hasCheckpoint: true,
		id: "cash",
		kind: "cash",
		maxBalance: null,
		minBalance: null,
		name: "Cash",
		observedOn: "2026-01-31",
		readOnly: false,
		syncOwned: false,
		statementClosingDay: 19,
		statementClosingDaySource: null,
		kindSource: null,
		...overrides,
	};
}

function purchaseRow(
	overrides: Partial<BackendPlannedPurchase> = {},
): BackendPlannedPurchase {
	return {
		id: "laptop",
		name: "Laptop",
		fundingAccountId: "cash",
		cost: 500,
		earliestDate: "2026-03-01",
		enabled: true,
		priority: 0,
		setAsidePerPaycheck: null,
		...overrides,
	};
}

describe("balance rows to display accounts", () => {
	it("keeps a declared credit card kind instead of coercing it to cash", () => {
		expect(
			balanceRowToDisplay(
				balanceRow({ id: "card", kind: "credit_card", balance: -250 }),
			).kind,
		).toBe("credit_card");
	});

	it("rejects an unknown account kind instead of silently calling it cash", () => {
		expect(() =>
			balanceRowToDisplay(balanceRow({ kind: "mystery" as never })),
		).toThrow(/Invalid account kind/);
	});

	it("rejects an unknown display basis instead of defaulting silently", () => {
		expect(() =>
			balanceRowToDisplay(balanceRow({ displayBasis: "mystery" as never })),
		).toThrow(/Invalid account display basis/);
	});

	it("keeps the posted observation separate from the current server balance", () => {
		expect(
			balanceRowToDisplay(
				balanceRow({
					balance: 900,
					observedBalance: 1000,
					observedAt: 1773133200,
				}),
			),
		).toMatchObject({
			balance: 900,
			observedBalance: 1000,
			observedAt: 1773133200,
		});
	});
	it("keeps the modeled balance as authority while carrying bank available cash", () => {
		expect(
			balanceRowToDisplay(
				balanceRow({
					balance: 798,
					componentBalance: 798.01,
					availableBalance: 1244.43,
				}),
			),
		).toMatchObject({ balance: 798.01, availableBalance: 1244.43 });
	});
	it("keeps a bank-reported zero available figure as current evidence", () => {
		expect(
			balanceRowToDisplay(
				balanceRow({
					balance: 100,
					componentBalance: 50,
					availableBalance: 0,
				}),
			),
		).toMatchObject({ balance: 50, availableBalance: 0 });
	});
	it("leaves current available evidence missing when the row reports none", () => {
		expect(
			balanceRowToDisplay(balanceRow({ balance: 100, componentBalance: 50 })),
		).toMatchObject({ balance: 50, availableBalance: null });
	});
	it("maps balance-check presence to balance verification and source labels", () => {
		expect(balanceRowToDisplay(balanceRow())).toMatchObject({
			id: "cash",
			balance: 100,
			observedOn: "2026-01-31",
			balanceCheck: true,
			source: "Balance check",
			readOnly: false,
			syncOwned: false,
		});
		expect(
			balanceRowToDisplay(balanceRow({ hasCheckpoint: false })),
		).toMatchObject({
			balanceCheck: false,
			source: "No balance check",
		});
		expect(
			balanceRowToDisplay(balanceRow({ syncOwned: true, readOnly: true })),
		).toMatchObject({
			source: "Synced balance check",
			readOnly: true,
			syncOwned: true,
		});
	});

	it("defaults null bounds to zero floor and unbounded ceiling", () => {
		expect(balanceRowToDisplay(balanceRow())).toMatchObject({
			minBalance: 0,
			maxBalance: null,
		});
		expect(
			balanceRowToDisplay(balanceRow({ minBalance: 250, maxBalance: 1000 })),
		).toMatchObject({ minBalance: 250, maxBalance: 1000 });
	});

	it("keeps a negative floor while an absent ceiling stays unbounded", () => {
		expect(
			balanceRowToDisplay(balanceRow({ minBalance: -5000, maxBalance: null })),
		).toMatchObject({ minBalance: -5000, maxBalance: null });
	});

	it("maps a negative ceiling to unbounded", () => {
		expect(
			balanceRowToDisplay(balanceRow({ minBalance: -5000, maxBalance: -10 })),
		).toMatchObject({ minBalance: -5000, maxBalance: null });
	});

	it("maps backend no-bound sentinels to absent before clamping", () => {
		expect(
			balanceRowToDisplay(
				balanceRow({
					minBalance: NO_FLOOR_SENTINEL,
					maxBalance: NO_CEILING_SENTINEL,
				}),
			),
		).toMatchObject({ minBalance: 0, maxBalance: null });
	});

	it("translates row bounds once for display and kind-change writes", () => {
		expect(balanceRowBounds({ minBalance: null, maxBalance: null })).toEqual({
			minBalance: null,
			maxBalance: null,
		});
		expect(
			balanceRowBounds({
				minBalance: NO_FLOOR_SENTINEL,
				maxBalance: NO_CEILING_SENTINEL,
			}),
		).toEqual({ minBalance: null, maxBalance: null });
		// A negative ceiling is absent for writes too: persistSyncedAccountKind
		// omits a null bound, so it never re-sends the negative ceiling.
		expect(balanceRowBounds({ minBalance: -5000, maxBalance: -10 })).toEqual({
			minBalance: -5000,
			maxBalance: null,
		});
		expect(balanceRowBounds({ minBalance: 250, maxBalance: 1000 })).toEqual({
			minBalance: 250,
			maxBalance: 1000,
		});
	});

	it("carries bridge identity for synced accounts", () => {
		expect(
			balanceRowToDisplay(
				balanceRow({
					syncOwned: true,
					institution: "Chase",
					syncedName: "Chase Checking 8472",
					currency: "USD",
				}),
			),
		).toMatchObject({
			institution: "Chase",
			syncedName: "Chase Checking 8472",
			currency: "USD",
		});
		const manual = balanceRowToDisplay(balanceRow());
		expect(manual.institution).toBeUndefined();
		expect(manual.syncedName).toBeUndefined();
		expect(manual.currency).toBeUndefined();
	});

	it("carries the computed catalog logo key without changing the account itself", () => {
		expect(
			balanceRowToDisplay(balanceRow({ recognizedBusinessKey: "chase" })),
		).toMatchObject({ recognizedBusinessKey: "chase" });
		const unknown = balanceRowToDisplay(balanceRow());
		expect(unknown.recognizedBusinessKey).toBeUndefined();
	});

	it("carries colors and falls back to the row id for a blank name", () => {
		expect(balanceRowToDisplay(balanceRow({ color: "#4287f5" })).color).toBe(
			"#4287f5",
		);
		expect(
			balanceRowToDisplay(balanceRow({ color: undefined })).color,
		).toBeNull();
		expect(balanceRowToDisplay(balanceRow({ name: "" })).name).toBe("cash");
	});

	it("keeps the server archived state for display filtering", () => {
		const accounts = [
			balanceRowToDisplay(balanceRow()),
			balanceRowToDisplay(
				balanceRow({ id: "loan", kind: "debt", archived: true, balance: 0 }),
			),
		];
		expect(visibleAccounts(accounts).map((account) => account.id)).toEqual([
			"cash",
		]);
	});

	it("defaults the display basis to available", () => {
		expect(balanceRowToDisplay(balanceRow()).displayBasis).toBe("available");
		expect(
			balanceRowToDisplay(balanceRow({ displayBasis: undefined })).displayBasis,
		).toBe("available");
	});

	it("carries an explicit posted display basis", () => {
		expect(
			balanceRowToDisplay(balanceRow({ displayBasis: "posted" })).displayBasis,
		).toBe("posted");
	});
});

describe("planned purchase rows to display purchases", () => {
	it("maps cost, funding account, and earliest date", () => {
		expect(plannedPurchaseRowToDisplay(purchaseRow())).toEqual({
			id: "laptop",
			name: "Laptop",
			amount: 500,
			fromId: "cash",
			startDate: "2026-03-01",
			enabled: true,
			readOnly: false,
			setAsidePerPaycheck: null,
		});
	});

	it("clamps negative costs and falls back to the row id", () => {
		expect(
			plannedPurchaseRowToDisplay(purchaseRow({ cost: -20, name: "" })),
		).toMatchObject({ amount: 0, name: "laptop" });
	});
});

describe("display visibility helpers over saved rows", () => {
	const accounts: Account[] = [
		{
			id: "cash",
			name: "Cash",
			kind: "cash",
			enabled: true,
			archived: false,
			balance: 100,
			minBalance: 0,
			maxBalance: null,
			color: null,
			observedOn: "2026-01-31",
			balanceCheck: true,
			source: "Balance check",
			displayBasis: "available",
			readOnly: false,
		},
		{
			id: "loan",
			name: "Loan",
			kind: "debt",
			enabled: true,
			archived: true,
			balance: 0,
			minBalance: 0,
			maxBalance: null,
			color: null,
			observedOn: "2026-01-31",
			balanceCheck: true,
			source: "Balance check",
			displayBasis: "available",
			readOnly: false,
		},
	];
	const transactions: Transaction[] = [
		{
			id: "salary",
			name: "Salary",
			amount: 250,
			amountKnown: true,
			fromId: null,
			toId: "cash",
			destinations: ["cash"],
			kind: "schedule",
			startDate: "2026-02-05",
			endDate: null,
			annualIncrease: 2,
			enabled: true,
			claimScheduleId: null,
			claimOccurrenceDate: null,
			postedDate: null,
			void: false,
		},
		{
			id: "repayment",
			name: "Repayment",
			amount: 50,
			amountKnown: true,
			fromId: "cash",
			toId: "loan",
			destinations: ["loan"],
			kind: "schedule",
			startDate: "2026-02-05",
			endDate: null,
			annualIncrease: 0,
			enabled: true,
			claimScheduleId: null,
			claimOccurrenceDate: null,
			postedDate: null,
			void: false,
		},
	];
	it("hides archived accounts and their transactions", () => {
		expect(visibleAccounts(accounts).map((account) => account.id)).toEqual([
			"cash",
		]);
		expect(
			visibleTransactions({ transactions, accounts }).map(
				(transaction) => transaction.id,
			),
		).toEqual(["salary"]);
	});

	it("hides a transaction whose secondary destination is archived", () => {
		const multi = {
			...transactions[0]!,
			id: "split",
			destinations: ["cash", "loan"],
		};
		expect(
			visibleTransactions({ transactions: [multi], accounts }).map(
				(transaction) => transaction.id,
			),
		).toEqual([]);
	});

	it("classifies one-time transactions at or before the start as historical", () => {
		const startDate = "2026-02-01";
		expect(
			isHistoricalTransaction(
				{
					...transactions[0]!,
					kind: "transaction",
					startDate: "2026-02-01",
				},
				startDate,
			),
		).toBe(true);
		expect(isHistoricalTransaction(transactions[0]!, startDate)).toBe(false);
		expect(
			isHistoricalTransaction(
				{ ...transactions[0]!, kind: "transaction", startDate: "2026-03-01" },
				startDate,
			),
		).toBe(false);
	});
});
