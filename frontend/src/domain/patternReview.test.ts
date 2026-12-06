import { describe, expect, it } from "vitest";
import type { AnalysisFinding } from "@/api/generated/model/analysisFinding.ts";
import { findingStateLabel } from "./paymentFindings.ts";
import {
	groupPatternReviews,
	reviewDirection,
	reviewPurposeLabel,
	reviewSummary,
	reviewTabFor,
	reviewTitle,
} from "./patternReview.ts";
import type { Transaction } from "./model.ts";

function payment(
	id: string,
	overrides: Partial<AnalysisFinding> = {},
): AnalysisFinding {
	return {
		id,
		transactionId: id,
		streamId: "stream",
		kind: "income",
		provider: "acme",
		product: "monthly",
		role: "inflow",
		strength: "strong",
		status: "active",
		stale: false,
		dismissed: false,
		runId: "run",
		feedbackRevision: 0,
		pattern: {
			patternId: "payroll",
			currency: "USD",
			typicalAmount: "2000.00",
		},
		evidence: [{ code: "income", reason: "test", transactionIds: [id] }],
		...overrides,
	} as AnalysisFinding;
}

function recurring(id: string, transactionId: string): AnalysisFinding {
	return {
		id,
		transactionId,
		streamId: "stream",
		kind: "recurring",
		provider: "acme",
		product: "monthly",
		role: "inflow",
		strength: "moderate",
		status: "active",
		stale: false,
		dismissed: false,
		runId: "run",
		feedbackRevision: 0,
		evidence: [
			{
				code: "recurring.cadence",
				reason: "test",
				transactionIds: ["one", "two"],
			},
		],
	} as AnalysisFinding;
}

function makeReviewRow() {
	return groupPatternReviews([
		payment("one"),
		payment("two"),
		recurring("rep-one", "one"),
		recurring("rep-two", "two"),
	])[0]!;
}

describe("pattern review grouping", () => {
	it("groups purpose and repetition of one stream into one row", () => {
		const row = makeReviewRow();
		expect(row.payments).toHaveLength(1);
		expect(row.repetition).toHaveLength(1);
		expect(row.tab).toBe("review");
	});
	it("keeps withdrawn evidence in a separate row", () => {
		const rows = groupPatternReviews([
			payment("one"),
			payment("old", { status: "withdrawn" }),
		]);
		expect(rows).toHaveLength(2);
		expect(rows.map((row) => row.tab)).toEqual(["review", "review"]);
	});
	it("keeps non-recurring findings without a stream standalone", () => {
		const rows = groupPatternReviews([
			payment("one", { streamId: undefined }),
			payment("two", { streamId: undefined }),
		]);
		expect(rows).toHaveLength(2);
	});
	it("merges recurring findings without a stream by product and occurrence set", () => {
		const rows = groupPatternReviews([
			{ ...recurring("rep-one", "one"), streamId: undefined },
			{ ...recurring("rep-two", "two"), streamId: undefined },
		]);
		expect(rows).toHaveLength(1);
		expect(rows[0]!.findings.map((finding) => finding.id)).toEqual([
			"rep-one",
			"rep-two",
		]);
		expect(rows[0]!.repetition).toHaveLength(1);
	});
	it("saves a merged recurring row when a streamless sibling is confirmed", () => {
		const rows = groupPatternReviews([
			{ ...recurring("rep-one", "one"), streamId: undefined },
			{
				...recurring("rep-two", "two"),
				streamId: undefined,
				status: "withdrawn",
				review: { decision: "confirmed", provider: "acme", answeredAt: 1 },
			},
		]);
		expect(rows).toHaveLength(1);
		expect(rows[0]!.tab).toBe("saved");
		expect(rows[0]!.findings.map((finding) => finding.id)).toEqual([
			"rep-one",
			"rep-two",
		]);
	});
	it("ignores findings outside the review queue", () => {
		expect(
			groupPatternReviews([
				payment("one", { kind: "bnpl", pattern: undefined }),
			]),
		).toHaveLength(0);
	});
	it("assigns tabs from answers only", () => {
		const confirmed = payment("one", {
			review: { decision: "confirmed", provider: "acme", answeredAt: 1 },
		});
		const rejected = payment("two", {
			review: { decision: "rejected", provider: "acme", answeredAt: 1 },
		});
		expect(reviewTabFor([confirmed, rejected])).toBe("saved");
		expect(reviewTabFor([rejected])).toBe("dismissed");
		expect(reviewTabFor([payment("three", { dismissed: true })])).toBe(
			"dismissed",
		);
		expect(reviewTabFor([payment("four")])).toBe("review");
		expect(
			reviewTabFor([payment("five", { stale: true, status: "withdrawn" })]),
		).toBe("review");
	});
});

describe("pattern review rows", () => {
	const names = new Map([
		["one", "ACME payroll"],
		["two", "ACME payroll"],
	]);
	it("titles the row after the most common saved name", () => {
		expect(reviewTitle(makeReviewRow(), names)).toBe("ACME payroll");
		expect(reviewTitle(makeReviewRow(), new Map())).toBe("Acme");
	});
	it("summarizes cadence and the signed typical amount", () => {
		expect(reviewSummary(makeReviewRow())).toEqual({
			cadence: "Monthly",
			accountName: null,
			lastDate: null,
			subtitle: "Monthly",
			amount: { text: "+$2,000.00", inflow: true, note: "typical" },
		});
	});
	it("reports missing repetition and skips amounts without a purpose", () => {
		const [single] = groupPatternReviews([payment("one", { product: "" })]);
		expect(reviewSummary(single!).cadence).toBe("Repetition not established");
		const [repeating] = groupPatternReviews([recurring("rep-one", "one")]);
		expect(reviewSummary(repeating!)).toEqual({
			cadence: "Monthly",
			accountName: null,
			lastDate: null,
			subtitle: "Monthly",
			amount: null,
		});
	});
	it("labels purposes with capitalized kinds and Main income", () => {
		expect(reviewPurposeLabel(payment("one", { kind: "rent" }))).toBe("Rent");
		expect(reviewPurposeLabel(payment("one", { kind: "utility" }))).toBe(
			"Utility",
		);
		expect(reviewPurposeLabel(payment("one"))).toBe("Income");
		expect(
			reviewPurposeLabel(
				payment("one", {
					review: { decision: "confirmed", provider: "acme", answeredAt: 1 },
				}),
			),
		).toBe("Income");
		expect(
			reviewPurposeLabel(
				payment("one", {
					evidence: [
						{
							code: "income.main-inflow",
							reason: "test",
							transactionIds: ["one"],
						},
					],
				}),
			),
		).toBe("Main income");
	});
	it("groups rows by direction for Money in / Money out", () => {
		const [inflow] = groupPatternReviews([payment("one", { role: "inflow" })]);
		const [outflow] = groupPatternReviews([
			payment("two", { role: "outflow", kind: "rent" }),
		]);
		const [recurringOnly] = groupPatternReviews([recurring("rep-one", "one")]);
		expect(reviewDirection(inflow!)).toBe("inflow");
		expect(reviewDirection(outflow!)).toBe("outflow");
		expect(reviewDirection(recurringOnly!)).toBe("inflow");
	});
	it("words chips with the existing finding states", () => {
		expect(findingStateLabel(payment("one"), "chip")).toBe("income?");
		expect(
			findingStateLabel(
				payment("one", {
					review: { decision: "confirmed", provider: "acme", answeredAt: 1 },
				}),
				"chip",
			),
		).toBe("income");
		expect(
			findingStateLabel(
				payment("one", {
					review: { decision: "rejected", provider: "acme", answeredAt: 1 },
				}),
				"chip",
			),
		).toBe("Not income");
		expect(findingStateLabel(payment("one", { dismissed: true }), "chip")).toBe(
			"Dismissed",
		);
		expect(
			findingStateLabel(payment("one", { status: "withdrawn" }), "chip"),
		).toBe("Withdrawn");
		expect(findingStateLabel(payment("one", { stale: true }), "chip")).toBe(
			"Awaiting analysis",
		);
		expect(
			findingStateLabel(
				payment("one", { judgment: { requestId: "r", status: "pending" } }),
				"chip",
			),
		).toBe("Review pending");
	});
});

describe("pattern review summary with saved transactions", () => {
	const account = {
		id: "checking",
		name: "Everyday checking",
	} as unknown as import("./model.ts").Account;

	function member(
		id: string,
		overrides: Partial<Transaction> = {},
	): Transaction {
		return {
			id,
			name: id,
			amount: 100,
			amountKnown: true,
			fromId: null,
			toId: "checking",
			destinations: ["checking"],
			kind: "transaction",
			startDate: "2026-01-01",
			endDate: null,
			annualIncrease: 0,
			enabled: true,
			readOnly: false,
			claimScheduleId: null,
			claimOccurrenceDate: null,
			postedDate: null,
			void: false,
			...overrides,
		};
	}

	function contextFor(members: Transaction[]) {
		return {
			transactionsById: new Map(members.map((t) => [t.id, t])),
			accounts: [account],
		};
	}

	it("includes account name, last date, and subtitle", () => {
		const members = [
			member("one", { amount: 100, startDate: "2026-01-01", toId: "checking" }),
			member("two", { amount: 100, startDate: "2026-02-01", toId: "checking" }),
		];
		// Members referenced by finding ids; align member ids with finding ids.
		const row = groupPatternReviews([
			payment("one", {
				pattern: { patternId: "p", currency: "USD", typicalAmount: "100.00" },
			}),
			payment("two", {
				pattern: { patternId: "p", currency: "USD", typicalAmount: "100.00" },
			}),
		])[0]!;
		const summary = reviewSummary(row, members, contextFor(members));
		expect(summary.accountName).toBe("Everyday checking");
		expect(summary.lastDate).toBe("2026-02-01");
		expect(summary.subtitle).toBe(
			"Monthly · Everyday checking · last Feb 1, 2026",
		);
		expect(summary.amount).toEqual({
			text: "+$100.00",
			inflow: true,
			note: "typical",
		});
	});

	it("signs outflow amounts negative", () => {
		const [row] = groupPatternReviews([
			payment("one", {
				role: "outflow",
				kind: "rent",
				pattern: { patternId: "p", currency: "USD", typicalAmount: "85.00" },
			}),
		]);
		const members = [
			member("one", {
				amount: 85,
				fromId: "checking",
				toId: null,
				destinations: [],
			}),
		];
		const summary = reviewSummary(row!, members, contextFor(members));
		expect(summary.amount?.text).toBe("−$85.00");
		expect(summary.amount?.inflow).toBe(false);
		expect(summary.accountName).toBe("Everyday checking");
	});

	it("shows a range when member amounts vary more than ~5% from typical", () => {
		const members = [
			member("one", { amount: 80, startDate: "2026-01-01" }),
			member("two", { amount: 95, startDate: "2026-02-01" }),
		];
		const row = groupPatternReviews([
			payment("one", {
				kind: "rent",
				role: "outflow",
				pattern: { patternId: "p", currency: "USD", typicalAmount: "85.00" },
			}),
			payment("two", {
				kind: "rent",
				role: "outflow",
				pattern: { patternId: "p", currency: "USD", typicalAmount: "85.00" },
			}),
		])[0]!;
		const summary = reviewSummary(row, members, contextFor(members));
		expect(summary.amount?.note).toBe("$80.00–$95.00");
		expect(summary.amount?.text).toBe("−$85.00");
	});

	it("keeps typical when members vary within ~5%", () => {
		const members = [
			member("one", { amount: 100 }),
			member("two", { amount: 103 }),
		];
		const row = groupPatternReviews([
			payment("one", {
				pattern: { patternId: "p", currency: "USD", typicalAmount: "100.00" },
			}),
		])[0]!;
		expect(reviewSummary(row, members, contextFor(members)).amount?.note).toBe(
			"typical",
		);
	});

	it("falls back to the median member amount when no pattern typical", () => {
		const members = [
			member("one", { amount: 10 }),
			member("two", { amount: 20 }),
			member("three", { amount: 30 }),
		];
		const [row] = groupPatternReviews([recurring("one", "one")]);
		const summary = reviewSummary(row!, members, contextFor(members));
		expect(summary.amount?.text).toBe("+$20.00");
	});
});
describe("unknown-amount member transactions", () => {
	const account = {
		id: "checking",
		name: "Everyday checking",
	} as unknown as import("./model.ts").Account;

	function member(
		id: string,
		overrides: Partial<Transaction> = {},
	): Transaction {
		return {
			id,
			name: id,
			amount: 999,
			amountKnown: true,
			fromId: null,
			toId: "checking",
			destinations: ["checking"],
			kind: "transaction",
			startDate: "2026-01-01",
			endDate: null,
			annualIncrease: 0,
			enabled: true,
			readOnly: false,
			claimScheduleId: null,
			claimOccurrenceDate: null,
			postedDate: null,
			void: false,
			...overrides,
		};
	}

	it("excludes amountKnown=false members from summary amounts", () => {
		const members = [
			member("one", { amount: 100, amountKnown: true }),
			member("two", { amount: 999999, amountKnown: false }),
		];
		const row = groupPatternReviews([
			payment("one", {
				pattern: { patternId: "p", currency: "USD", typicalAmount: "" },
			}),
		])[0]!;
		const summary = reviewSummary(row, members, {
			transactionsById: new Map(members.map((t) => [t.id, t])),
			accounts: [account],
		});
		expect(summary.amount?.text).toBe("+$100.00");
		expect(summary.amount?.note).toBe("typical");
	});
});
