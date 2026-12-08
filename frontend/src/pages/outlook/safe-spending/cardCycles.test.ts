import { describe, expect, it } from "vitest";
import type { SafeSpendingPaycheckStatement } from "@/api/generated/model/safeSpendingPaycheckStatement.ts";
import type { SafeSpendingPaycheckStatementKind } from "@/api/generated/model/safeSpendingPaycheckStatementKind.ts";
import type { SafeSpendingSummary } from "@/api/generated/model/safeSpendingSummary.ts";
import { summaryFixture } from "@/mocks/safeSpendingSummary.ts";
import { paycheck } from "@/mocks/safeSpendingTestBuilders.ts";
import {
	buildCardCyclePaychecks,
	shownPaychecks,
	type CardCycleStatementRow,
} from "./cardCycles.ts";

function statement(
	cardAccountId: string,
	start: string,
	close: string,
	kind: SafeSpendingPaycheckStatementKind,
	payoffDate: string,
	overrides: Partial<SafeSpendingPaycheckStatement> = {},
): SafeSpendingPaycheckStatement {
	return {
		cardAccountId,
		start,
		close,
		kind,
		payoffDate,
		amount: 100,
		outstanding: kind === "closed" ? 100 : kind === "open" ? 50 : 0,
		...overrides,
	};
}

/** The user's mockup: four cards A–D, cash cut ~Dec 22, Dec 30 + Jan 30. */
function mockupSummary(
	overrides: Partial<SafeSpendingSummary> = {},
): SafeSpendingSummary {
	return summaryFixture({
		cashAsOf: "2026-12-22",
		effectiveCardAccountIds: ["card-a", "card-b", "card-c", "card-d"],
		paychecks: [
			paycheck({
				date: "2026-12-30",
				periodEnd: "2027-01-29",
				received: false,
				left: -1297.12,
				statements: [
					statement(
						"card-b",
						"2026-11-20",
						"2026-12-19",
						"closed",
						"2026-12-30",
					),
					statement("card-d", "2026-11-28", "2026-12-27", "open", "2026-12-30"),
					statement(
						"card-a",
						"2026-11-18",
						"2026-12-17",
						"closed",
						"2026-12-30",
					),
					statement(
						"card-c",
						"2026-11-06",
						"2026-12-05",
						"closed",
						"2026-12-30",
					),
				],
			}),
			paycheck({
				date: "2027-01-30",
				periodEnd: "2027-02-27",
				received: false,
				left: 2588.68,
				statements: [
					statement("card-b", "2026-12-20", "2027-01-19", "open", "2027-01-30"),
					statement(
						"card-d",
						"2026-12-28",
						"2027-01-27",
						"scheduled",
						"2027-01-30",
					),
					statement("card-a", "2026-12-18", "2027-01-17", "open", "2027-01-30"),
					statement("card-c", "2026-12-06", "2027-01-05", "open", "2027-01-30"),
				],
			}),
		],
		...overrides,
	});
}

const accounts = ["a", "b", "c", "d"].map((letter) => ({
	id: `card-${letter}`,
	name: `Card ${letter.toUpperCase()}`,
	kind: "credit_card" as const,
	enabled: true,
	archived: false,
	balance: 0,
	minBalance: 0,
	maxBalance: null,
	color: null,
	observedOn: "2026-12-22",
	balanceCheck: false,
	source: "Manual entry",
	readOnly: false,
	displayBasis: "available" as const,
}));

function openCycles(cycles: readonly CardCycleStatementRow[]): string[] {
	return cycles.map((cycle) => cycle.cardAccountId);
}

describe("card cycles grouped row model", () => {
	it("renders the mockup scenario in exact per-paycheck order", () => {
		const groups = buildCardCyclePaychecks(mockupSummary(), accounts);
		expect(groups.map((group) => group.paycheck.date)).toEqual([
			"2026-12-30",
			"2027-01-30",
		]);
		expect(groups.map((group) => group.left)).toEqual([-1297.12, 2588.68]);
		expect(groups.map((group) => openCycles(group.cycles))).toEqual([
			["card-d"],
			["card-c", "card-a", "card-b"],
		]);
		const dec = groups[0]!.cycles[0]!;
		expect(dec).toMatchObject({
			cardAccountId: "card-d",
			name: "Card D",
			start: "2026-11-28",
			close: "2026-12-27",
			testId: "card-cycle-card-d-2026-12-27",
		});
		expect(dec.name).toBe("Card D");
		const jan = groups[1]!.cycles;
		expect(jan[0]).toMatchObject({
			cardAccountId: "card-c",
			start: "2026-12-06",
			close: "2027-01-05",
		});
	});

	it("keeps closed and scheduled statements out; no paycheck extension from them", () => {
		const summary = mockupSummary({
			effectiveCardAccountIds: ["card-a"],
			paychecks: [
				paycheck({
					date: "2026-12-30",
					received: false,
					statements: [
						statement(
							"card-a",
							"2026-11-18",
							"2026-12-17",
							"closed",
							"2026-12-30",
							{
								outstanding: 0,
							},
						),
						statement(
							"card-a",
							"2026-12-18",
							"2027-01-17",
							"scheduled",
							"2027-01-30",
						),
					],
				}),
			],
		});
		const groups = buildCardCyclePaychecks(summary, accounts);
		expect(groups.map((group) => group.paycheck.date)).toEqual(["2026-12-30"]);
		expect(groups[0]!.cycles).toEqual([]);
	});

	it("keeps paychecks without open cycles inside the shown range with header + left + bills", () => {
		const summary = mockupSummary({
			effectiveCardAccountIds: ["card-a"],
			paychecks: [
				paycheck({
					date: "2026-12-30",
					periodEnd: "2027-01-29",
					received: false,
					left: 100,
					statements: [
						statement(
							"card-a",
							"2026-11-18",
							"2026-12-17",
							"open",
							"2026-12-30",
						),
					],
				}),
				paycheck({
					date: "2027-01-30",
					periodEnd: "2027-02-27",
					received: false,
					left: 200,
					statements: [
						statement(
							"card-a",
							"2026-12-18",
							"2027-01-17",
							"closed",
							"2027-01-30",
						),
					],
					bills: [
						{
							id: "jan-bill",
							name: "January bill",
							date: "2027-01-15",
							amount: 10,
							status: "unpaid",
							accountId: "checking",
							scheduleId: null,
							transactionId: null,
							actualDate: null,
						},
					],
				}),
				paycheck({
					date: "2027-02-28",
					received: false,
					left: 300,
					statements: [
						statement(
							"card-a",
							"2027-01-18",
							"2027-02-17",
							"open",
							"2027-02-28",
						),
					],
				}),
			],
		});
		const groups = buildCardCyclePaychecks(summary, accounts);
		expect(groups.map((group) => group.paycheck.date)).toEqual([
			"2026-12-30",
			"2027-01-30",
			"2027-02-28",
		]);
		const middle = groups[1]!;
		expect(middle.cycles).toEqual([]);
		expect(middle.left).toBe(200);
		expect(middle.paycheck.date).toBe("2027-01-30");
		expect(middle.paycheck.bills?.[0]?.id).toBe("jan-bill");
	});

	it("leaves null left unknown", () => {
		const summary = mockupSummary({
			effectiveCardAccountIds: [],
			paychecks: [paycheck({ date: "2026-12-30", left: null })],
		});
		const [group] = buildCardCyclePaychecks(summary, accounts);
		expect(group!.left).toBeNull();
	});

	it("shows only the default paycheck when no tracked cards", () => {
		const empty = mockupSummary({
			effectiveCardAccountIds: [],
			paychecks: [
				paycheck({ date: "2026-12-30", received: true, left: 100 }),
				paycheck({ date: "2027-01-30", received: false, left: 200 }),
			],
		});
		const groups = buildCardCyclePaychecks(empty, accounts);
		expect(groups).toHaveLength(1);
		expect(groups[0]!.paycheck.date).toBe("2027-01-30");
		expect(groups[0]!.left).toBe(200);
		expect(groups[0]!.cycles).toEqual([]);
	});

	it("shows only the last published paycheck when all are received", () => {
		const received = mockupSummary({
			effectiveCardAccountIds: [],
			paychecks: [
				paycheck({ date: "2026-12-30", received: true }),
				paycheck({ date: "2027-01-30", received: true, left: null }),
			],
		});
		const groups = buildCardCyclePaychecks(received, accounts);
		expect(groups).toHaveLength(1);
		expect(groups[0]!.paycheck.date).toBe("2027-01-30");
		expect(groups[0]!.left).toBeNull();
	});

	it("sorts open rows by close ascending, tie-broken by effective card order", () => {
		const summary = mockupSummary({
			effectiveCardAccountIds: ["card-c", "card-a", "card-b"],
			paychecks: [
				paycheck({
					date: "2026-12-30",
					received: false,
					statements: [
						statement(
							"card-a",
							"2026-11-18",
							"2026-12-17",
							"open",
							"2026-12-30",
						),
						statement(
							"card-b",
							"2026-11-20",
							"2026-12-19",
							"open",
							"2026-12-30",
						),
						statement(
							"card-c",
							"2026-11-06",
							"2026-12-17",
							"open",
							"2026-12-30",
						),
						statement(
							"card-a",
							"2026-11-18",
							"2026-12-17",
							"closed",
							"2026-12-30",
						),
					],
				}),
			],
		});
		const groups = buildCardCyclePaychecks(summary, accounts);
		expect(openCycles(groups[0]!.cycles)).toEqual([
			"card-c", // ordered first, tie on close
			"card-a",
			"card-b", // close Dec 19 after Dec 17
		]);
	});

	it("sorts unknown cards after ordered ones on a close tie", () => {
		const summary = mockupSummary({
			effectiveCardAccountIds: ["card-b"],
			paychecks: [
				paycheck({
					date: "2026-12-30",
					received: false,
					statements: [
						statement(
							"card-z",
							"2026-11-18",
							"2026-12-17",
							"open",
							"2026-12-30",
						),
						statement(
							"card-b",
							"2026-11-20",
							"2026-12-17",
							"open",
							"2026-12-30",
						),
					],
				}),
			],
		});
		const groups = buildCardCyclePaychecks(summary, accounts);
		expect(openCycles(groups[0]!.cycles)).toEqual(["card-b", "card-z"]);
	});

	it("excludes scheduled statements on paychecks after the last open-paying paycheck", () => {
		const base = mockupSummary();
		const paychecks = [...(base.paychecks ?? [])];
		paychecks.push(
			paycheck({
				date: "2027-02-28",
				received: false,
				statements: [
					statement(
						"card-a",
						"2027-01-18",
						"2027-02-17",
						"scheduled",
						"2027-02-28",
					),
				],
			}),
		);
		const groups = buildCardCyclePaychecks({ ...base, paychecks }, accounts);
		expect(groups.at(-1)!.paycheck.date).toBe("2027-01-30");
	});
});

describe("shownPaychecks range", () => {
	it("returns an empty range when no paychecks are published", () => {
		expect(shownPaychecks(mockupSummary({ paychecks: [] }))).toEqual([]);
	});

	it("extends a shorter range to include the default paycheck", () => {
		const simple = mockupSummary({
			effectiveCardAccountIds: [],
			paychecks: [
				paycheck({ date: "2026-12-01", received: true }),
				paycheck({ date: "2026-12-30", received: false }),
			],
		});
		expect(shownPaychecks(simple).map((p) => p.date)).toEqual(["2026-12-30"]);
	});

	it("includes the latest received paycheck when it has a bill row visible under the cutoff", () => {
		const receivedBill = {
			id: "received-bill",
			name: "received",
			date: "2026-12-21",
			amount: 10,
			status: "paid" as const,
			accountId: "checking",
			scheduleId: null,
			transactionId: null,
			actualDate: null,
		};
		const summary = mockupSummary({
			effectiveCardAccountIds: [],
			paychecks: [
				paycheck({
					date: "2026-12-01",
					periodEnd: "2026-12-29",
					received: true,
					bills: [receivedBill],
				}),
				paycheck({ date: "2026-12-30", received: false }),
			],
		});
		expect(shownPaychecks(summary, "2026-12-22").map((p) => p.date)).toEqual([
			"2026-12-01",
			"2026-12-30",
		]);
		// Bills hidden by `visibleBefore` cannot pull in the received paycheck.
		const onCutoff = {
			...summary,
			paychecks: [
				{
					...summary.paychecks![0]!,
					bills: [{ ...receivedBill, date: "2026-12-22" }],
				},
				summary.paychecks![1]!,
			],
		};
		expect(shownPaychecks(onCutoff, "2026-12-22").map((p) => p.date)).toEqual([
			"2026-12-30",
		]);
		// With no cutoff, any served bill row counts.
		expect(shownPaychecks(onCutoff).map((p) => p.date)).toContain("2026-12-01");
	});
});
