import { describe, expect, it } from "vitest";
import type { TransactionRow } from "../api/generated/model/transactionRow.ts";
import {
	growthPercentOf,
	literalAmountOf,
	transactionStartDateOf,
	transactionToDisplay,
} from "./transactionRows.ts";

describe("transaction rows", () => {
	it("reads literal and calculated amounts", () => {
		expect(
			literalAmountOf({
				resolver: "expression",
				config: { expression: "200" },
				inputs: {},
			}),
		).toBe(200);
		expect(
			literalAmountOf({
				resolver: "expression",
				config: { expression: "(500) * growth" },
				inputs: {
					growth: {
						source: "provider",
						provider: "growth-factor",
						arguments: { annualGrowthRate: 0.03 },
					},
				},
			}),
		).toBeNull();
		expect(
			literalAmountOf({
				resolver: "other",
				config: { value: 42 },
				inputs: {},
			}),
		).toBe(42);
		expect(
			growthPercentOf({
				resolver: "expression",
				config: { expression: "(500) * growth" },
				inputs: {
					growth: {
						source: "provider",
						provider: "growth-factor",
						arguments: { annualGrowthRate: 0.03 },
					},
				},
			}),
		).toBeCloseTo(3, 10);
		expect(
			growthPercentOf({
				resolver: "expression",
				config: { expression: "200" },
				inputs: {},
			}),
		).toBe(0);
	});

	it("normalizes a row start day from its date or timestamps", () => {
		const stamp = (iso: string) => Math.floor(Date.parse(iso) / 1000);
		const row = {
			amount: {
				resolver: "expression",
				config: { expression: "10" },
				inputs: {},
			},
			destinations: null,
			enabled: true,
			endDate: null,
			name: "Row",
			readOnly: false,
			sourceAccountId: null,
			syncOwned: false,
		};
		expect(
			transactionStartDateOf({
				...row,
				id: "dated",
				startDate: "2026-05-01",
				transactionTime: stamp("2026-04-12T00:00:00Z"),
				postedTime: stamp("2026-04-14T00:00:00Z"),
			}),
		).toBe("2026-05-01");
		expect(
			transactionStartDateOf({
				...row,
				id: "transaction-stamp",
				startDate: "",
				transactionTime: stamp("2026-04-12T00:00:00Z"),
				postedTime: stamp("2026-04-14T00:00:00Z"),
			}),
		).toBe("2026-04-12");
		expect(
			transactionStartDateOf({
				...row,
				id: "posted-stamp",
				startDate: "",
				postedTime: stamp("2026-04-14T00:00:00Z"),
			}),
		).toBe("2026-04-14");
		expect(
			transactionStartDateOf({ ...row, id: "untimed", startDate: "" }),
		).toBe("");
	});

	it("treats malformed amount shapes as no literal instead of throwing", () => {
		expect(literalAmountOf({ config: "200" })).toBeNull();
		expect(literalAmountOf({ config: { value: Number.NaN } })).toBeNull();
		expect(literalAmountOf(null)).toBeNull();
		expect(
			growthPercentOf({
				config: {},
				inputs: "growth",
			} as unknown as TransactionRow["amount"]),
		).toBe(0);
		expect(
			growthPercentOf({
				config: {},
				inputs: { growth: { arguments: "0.03" } },
			} as unknown as TransactionRow["amount"]),
		).toBe(0);
	});

	it("maps narrow rows to display transactions", () => {
		const rule = transactionToDisplay(
			{
				id: "salary",
				name: "Salary",
				sourceAccountId: null,
				destinations: ["cash"],
				amount: {
					resolver: "expression",
					config: { expression: "(500) * growth" },
					inputs: {
						growth: {
							source: "provider",
							provider: "growth-factor",
							arguments: { annualGrowthRate: 0.03 },
						},
					},
				},
				startDate: "2026-02-01",
				endDate: null,
				enabled: true,
				syncOwned: false,
				readOnly: false,
			},
			{ requested: 515 },
		);
		expect(rule).toMatchObject({
			id: "salary",
			amount: 515,
			amountKnown: true,
			fromId: null,
			toId: "cash",
			destinations: ["cash"],
			kind: "transaction",
			annualIncrease: 3,
			postedDate: null,
			pending: false,
			void: false,
		});
		const transaction = transactionToDisplay({
			id: "once-1",
			name: "Groceries",
			sourceAccountId: "cash",
			destinations: null,
			amount: {
				resolver: "expression",
				config: { expression: "200" },
				inputs: {},
			},
			startDate: "2026-02-15",
			endDate: null,
			enabled: true,
			syncOwned: false,
			readOnly: false,
		} as never);
		expect(transaction).toMatchObject({
			kind: "transaction",
			amount: 200,
			amountKnown: true,
			annualIncrease: 0,
		});
		const varied = transactionToDisplay(
			{
				id: "varied",
				name: "Varied",
				sourceAccountId: null,
				destinations: ["cash"],
				amount: { resolver: "other", config: {}, inputs: {} },
				startDate: "2026-02-01",
				endDate: null,
				enabled: true,
				syncOwned: false,
				readOnly: false,
			},
			null,
		);
		expect(varied).toMatchObject({
			amount: 0,
			amountKnown: false,
			kind: "transaction",
		});
		const bankRow = transactionToDisplay({
			id: "void-1",
			name: "Vanished auth",
			sourceAccountId: "cash",
			destinations: null,
			amount: {
				resolver: "expression",
				config: { expression: "42.10" },
				inputs: {},
			},
			startDate: "2026-02-15",
			endDate: null,
			enabled: false,
			syncOwned: true,
			readOnly: true,
			pending: false,
			void: true,
			postedTime: 1785817200,
			transactionTime: 1785800000,
		} as never);
		expect(bankRow).toMatchObject({ pending: false, void: true });
		// A vanished hold never posted: even a legacy fabricated posted
		// instant must not surface as a posted date.
		expect(bankRow.postedDate).toBeNull();
		const pendingRow = transactionToDisplay({
			id: "pending-1",
			name: "Live auth",
			sourceAccountId: "cash",
			destinations: null,
			amount: {
				resolver: "expression",
				config: { expression: "18.50" },
				inputs: {},
			},
			startDate: "2026-02-16",
			endDate: null,
			enabled: false,
			syncOwned: true,
			readOnly: true,
			pending: true,
			transactionTime: 1785800000,
		} as never);
		expect(pendingRow).toMatchObject({
			pending: true,
			void: false,
			postedDate: null,
		});
	});

	it("degrades malformed row extras to defaults", () => {
		const display = transactionToDisplay({
			id: "odd-1",
			name: "Odd row",
			sourceAccountId: null,
			destinations: null,
			amount: {
				resolver: "expression",
				config: { expression: "10" },
				inputs: {},
			},
			startDate: "2026-02-15",
			endDate: null,
			enabled: true,
			syncOwned: false,
			readOnly: false,
			claim: "salary",
			receiptIds: ["r1", 7],
		} as never);
		expect(display.claimScheduleId).toBeNull();
		expect(display.claimOccurrenceDate).toBeNull();
		expect(display.receiptIds).toEqual(["r1"]);
	});

	it("keeps settled bank occurrence and posting dates distinct", () => {
		const transactionTime = 1773129600;
		const postedTime = 1773226800;
		const settled = transactionToDisplay({
			id: "settled-1",
			name: "Corner Store",
			sourceAccountId: "card",
			destinations: null,
			amount: {
				resolver: "expression",
				config: { expression: "42.10" },
				inputs: {},
			},
			startDate: "2026-03-10",
			endDate: null,
			enabled: true,
			syncOwned: true,
			readOnly: false,
			pending: false,
			void: false,
			postedTime,
			transactionTime,
		} as never);
		expect(settled).toMatchObject({
			startDate: "2026-03-10",
			postedDate: "2026-03-11",
			pending: false,
			void: false,
			transactionTime,
		});
	});

	it("preserves read-only business logo metadata in the display row", () => {
		const row = transactionToDisplay({
			id: "spotify-1",
			name: "Spotify",
			sourceAccountId: "card",
			destinations: null,
			amount: {
				resolver: "expression",
				config: { expression: "12" },
				inputs: {},
			},
			startDate: "2026-11-20",
			endDate: null,
			enabled: true,
			syncOwned: true,
			readOnly: false,
			recognizedBusinessKey: "spotify",
		});
		expect(row.recognizedBusinessKey).toBe("spotify");
	});

	it("reads the occurrence claim from its wire member", () => {
		const row = transactionToDisplay({
			id: "rent",
			name: "Rent",
			sourceAccountId: "cash",
			destinations: null,
			amount: {
				resolver: "expression",
				config: { expression: "100" },
				inputs: {},
			},
			startDate: "2026-02-01",
			endDate: null,
			enabled: true,
			claim: { scheduleId: "housing", occurrenceDate: "2026-02-01" },
		} as never);
		expect(row.claimScheduleId).toBe("housing");
		expect(row.claimOccurrenceDate).toBe("2026-02-01");
	});

	it("carries every stored destination, not just the form draft", () => {
		const row = transactionToDisplay({
			id: "split",
			name: "Split transfer",
			sourceAccountId: "checking",
			destinations: ["savings", "brokerage"],
			amount: {
				resolver: "expression",
				config: { expression: "100" },
				inputs: {},
			},
			startDate: "2026-02-01",
			endDate: null,
			enabled: true,
		} as never);
		expect(row.toId).toBe("savings");
		expect(row.destinations).toEqual(["savings", "brokerage"]);
	});
});
