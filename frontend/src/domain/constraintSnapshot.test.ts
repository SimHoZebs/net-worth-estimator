import { describe, expect, it } from "vitest";
import { financialModelFixture } from "../mocks/financialModel.ts";
import { transactionFixture, projectionFixture } from "../mocks/projection.ts";
import { accountTransactions } from "./accountActivity.ts";
import { failureLedger } from "./constraintSnapshot.ts";
import type { TransactionResult } from "./result.ts";

function move(overrides: Partial<TransactionResult>): TransactionResult {
	return transactionFixture(overrides);
}

function checkingProjection(transactions: TransactionResult[]) {
	return projectionFixture({
		points: [
			{
				date: financialModelFixture.startDate,
				total: 20000,
				balances: { checking: 20000 },
			},
		],
		transactions,
	});
}

/** Ledger over the already-derived account view, mirroring production. */
function ledgerFor({
	accounts = financialModelFixture.accounts,
	transactions = financialModelFixture.transactions,
	projection,
	failure,
}: {
	accounts?: typeof financialModelFixture.accounts;
	transactions?: typeof financialModelFixture.transactions;
	projection: ReturnType<typeof checkingProjection>;
	failure: TransactionResult;
}) {
	const accountId = failure.fromId ?? failure.toId ?? "";
	return failureLedger({
		accounts,
		transactions,
		accountId,
		accountView: accountId
			? accountTransactions({
					accountId,
					accounts,
					transactions,
					startDate: financialModelFixture.startDate,
					projection,
				})
			: [],
		failure,
	});
}

describe("failure ledger", () => {
	function decemberFailure() {
		return move({
			date: "2026-12-05",
			transactionId: "renovation",
			name: "Home renovation",
			requested: 9000,
			realized: 6350,
			fromId: "checking",
			toId: null,
			constraintTypes: ["source-floor"],
			accountDeltas: [{ accountId: "checking", delta: -6350 }],
		});
	}

	it("selects the failure month as real rows with the failure flagged", () => {
		const failure = decemberFailure();
		const ledger = ledgerFor({
			projection: checkingProjection([
				move({
					date: "2026-11-05",
					transactionId: "living",
					name: "Everyday living",
					requested: 5400,
					realized: 5400,
					fromId: "checking",
					toId: null,
					accountDeltas: [{ accountId: "checking", delta: -5400 }],
				}),
				move({
					date: "2026-12-01",
					transactionId: "pay",
					name: "Take-home pay",
					requested: 11200,
					realized: 11200,
					fromId: null,
					toId: "checking",
					accountDeltas: [{ accountId: "checking", delta: 11200 }],
				}),
				move({
					date: "2026-12-20",
					transactionId: "living",
					name: "Everyday living",
					requested: 5400,
					realized: 5400,
					fromId: "checking",
					toId: null,
					accountDeltas: [{ accountId: "checking", delta: -5400 }],
				}),
				failure,
			]),
			failure,
		});
		// November stays out; December reads in time order with the same
		// figures the account dialog shows for these transactions.
		expect(ledger?.month).toBe("Dec 2026");
		expect(ledger?.overflow).toBe(0);
		expect(ledger?.rows.map((row) => row.transaction.name)).toEqual([
			"Take-home pay",
			"Home renovation",
			"Everyday living",
		]);
		expect(ledger?.rows.map((row) => row.failing)).toEqual([
			false,
			true,
			false,
		]);
		const failing = ledger?.rows.find((row) => row.failing);
		expect(failing?.transaction).toMatchObject({
			direction: "out",
			amount: 6350,
			requested: 9000,
			shortfall: 2650,
			counterparty: "External spending",
		});
		expect(failing?.savedTransaction?.id).toBe("renovation");
		expect(ledger?.rows[0]?.savedTransaction?.id).toBe("pay");
		expect(ledger?.summary).toContain(
			"during Dec 2026: Take-home pay Dec 1 +$11,200.00; " +
				"Home renovation Dec 5 −$6,350.00, short $2,650.00; " +
				"Everyday living Dec 20 −$5,400.00.",
		);
	});

	it("caps peers at the nearest transactions and always shows the failure", () => {
		const failure = move({
			date: "2026-12-15",
			transactionId: "renovation",
			name: "Home renovation",
			requested: 9000,
			realized: 6350,
			fromId: "checking",
			toId: null,
			constraintTypes: ["source-floor"],
			accountDeltas: [{ accountId: "checking", delta: -6350 }],
		});
		const busy: TransactionResult[] = [];
		for (let day = 1; day <= 7; day++) {
			busy.push(
				move({
					date: `2026-12-${String(day).padStart(2, "0")}`,
					transactionId: `extra-${day}`,
					name: `Extra ${day}`,
					requested: 100,
					realized: 100,
					fromId: "checking",
					toId: null,
					accountDeltas: [{ accountId: "checking", delta: -100 }],
				}),
			);
		}
		const ledger = ledgerFor({
			projection: checkingProjection([...busy, failure]),
			failure,
		});
		expect(ledger?.rows.map((row) => row.transaction.date)).toEqual([
			"2026-12-03",
			"2026-12-04",
			"2026-12-05",
			"2026-12-06",
			"2026-12-07",
			"2026-12-15",
		]);
		expect(ledger?.rows.filter((row) => row.failing)).toHaveLength(1);
		expect(ledger?.overflow).toBe(2);
		expect(ledger?.summary).toContain("plus 2 more");
	});

	it("carries the recognized logo key into the failure ledger account icon", () => {
		const failure = decemberFailure();
		const accounts = financialModelFixture.accounts.map((account) =>
			account.id === "checking"
				? { ...account, recognizedBusinessKey: "chase" }
				: account,
		);
		const ledger = ledgerFor({
			accounts,
			projection: checkingProjection([failure]),
			failure,
		});
		expect(ledger?.accountIcon).toMatchObject({
			id: "checking",
			recognizedBusinessKey: "chase",
		});
	});

	it("returns null without an internal account", () => {
		const external = move({ fromId: null, toId: null });
		expect(
			ledgerFor({
				projection: checkingProjection([external]),
				failure: external,
			}),
		).toBeNull();
	});
});
