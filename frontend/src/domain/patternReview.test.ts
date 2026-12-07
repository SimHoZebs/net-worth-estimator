import { describe, expect, it } from "vitest";
import type { AnalysisFinding } from "@/api/generated/model/analysisFinding.ts";
import { findingStateLabel } from "./paymentFindings.ts";
import {
	groupPatternReviews,
	reviewChips,
	reviewSummary,
	reviewTabFor,
	reviewTitle,
} from "./patternReview.ts";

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
	it("summarizes cadence, occurrences, and the typical amount", () => {
		expect(reviewSummary(makeReviewRow())).toEqual({
			cadence: "Monthly",
			recorded: 2,
			amount: {
				text: "2,000.00 USD typical",
				direction: "Deposit",
				inflow: true,
			},
		});
	});
	it("reports missing repetition and skips amounts without a purpose", () => {
		const [single] = groupPatternReviews([payment("one", { product: "" })]);
		expect(reviewSummary(single!).cadence).toBe("Repetition not established");
		const [repeating] = groupPatternReviews([recurring("rep-one", "one")]);
		expect(reviewSummary(repeating!)).toEqual({
			cadence: "Monthly",
			recorded: 1,
			amount: null,
		});
	});
	it("chips each classification plus a repetition marker", () => {
		const chips = reviewChips(makeReviewRow());
		expect(chips.map((chip) => chip.label)).toEqual(["income?", "Repeating"]);
		expect(chips.map((chip) => chip.tone)).toEqual(["secondary", "secondary"]);
		const [saved] = groupPatternReviews([
			payment("one", {
				review: { decision: "confirmed", provider: "acme", answeredAt: 1 },
			}),
			recurring("rep-one", "one"),
		]);
		expect(reviewChips(saved!).map((chip) => chip.label)).toEqual([
			"income",
			"Repeating",
		]);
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
