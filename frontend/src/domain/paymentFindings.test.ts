import { describe, expect, it } from "vitest";
import type { AnalysisEvidence } from "@/api/generated/model/analysisEvidence.ts";
import type { AnalysisFinding } from "@/api/generated/model/analysisFinding.ts";
import { findingStateLabel, groupPaymentPatterns } from "./paymentFindings.ts";

const paymentLabel = (finding: AnalysisFinding) =>
	findingStateLabel(finding, "label");

describe("payment classifications", () => {
	const rent = {
		id: "rent",
		kind: "rent",
		status: "active",
		stale: false,
		feedbackRevision: 0,
		strength: "strong",
		evidence: [] as AnalysisEvidence[],
		pattern: {
			patternId: "shared",
			currency: "USD",
			typicalAmount: "1800",
		},
	} as AnalysisFinding;
	it("keeps assessments separate from operational status", () => {
		expect(
			paymentLabel({
				...rent,
				judgment: {
					requestId: "r",
					status: "ready",
					decision: "unsupported",
					strength: "strong",
				},
			}),
		).toBe("Not rent");
		expect(
			paymentLabel({
				...rent,
				judgment: {
					requestId: "r",
					status: "ready",
					decision: "uncertain",
					strength: "moderate",
				},
			}),
		).toBe("Possible rent");
		expect(
			paymentLabel({
				...rent,
				judgment: { requestId: "r", status: "pending" },
			}),
		).toBe("Review pending");
	});
	it("does not merge distinct classifications of the same stream", () => {
		expect(
			groupPaymentPatterns([
				rent,
				{ ...rent, id: "mortgage", kind: "mortgage" },
			]),
		).toHaveLength(2);
	});
	it("keeps assessment status distinct from review decisions", () => {
		expect(findingStateLabel(rent, "status")).toBe("Needs review");
		expect(
			findingStateLabel(
				{
					...rent,
					review: { decision: "confirmed", provider: "acme", answeredAt: 1 },
				},
				"status",
			),
		).toBe("Confirmed");
	});
});
