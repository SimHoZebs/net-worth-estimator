import { renderHook } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { StatementPaymentSuggestionsOutputBody } from "@/api/generated/model/statementPaymentSuggestionsOutputBody.ts";
import { buildInsightSuggestions } from "./TransactionInsights.tsx";
import { useStatementPaymentReview } from "./useStatementPaymentReview.ts";
// Produced by the production StatementPaymentSuggestions function: the Go
// test backend/internal/domain/statement_payments_golden_test.go pins these
// bytes and this file consumes them. Regenerate on the Go side with
// UPDATE_GOLDEN=1 after reviewing the production diff.
import golden from "./testdata/statement-suggestions-golden.json";

vi.mock("@/state/cardStatements.ts", () => ({
	refreshCardStatements: vi.fn(),
	useCardStatements: () => ({ data: undefined }),
	useStatementPaymentSuggestions: () => ({
		data: golden as unknown as StatementPaymentSuggestionsOutputBody,
	}),
}));

describe("statement suggestion production path", () => {
	it("feeds production matches through the adapter into the insight queue", () => {
		const { result } = renderHook(() =>
			useStatementPaymentReview("pay-1", true, false, [
				{ id: "card", name: "Card" },
			]),
		);
		const suggestion = result.current.suggestion;
		expect(suggestion).toMatchObject({
			statementId: "2026-10-19~card",
			statementLabel: "Oct 19, 2026 statement",
			paymentAmount: 275.55,
			remainingBalance: 275.55,
			appliedAmount: 724.45,
			status: "partially-paid",
			accountName: "Card",
			evidence: "Payment matches the remaining statement balance.",
			matcherDetail:
				"Payment posted on or after the derived statement close. Payment currency matches the statement currency.",
		});
		const suggestions = buildInsightSuggestions({
			findings: [],
			transactionId: "pay-1",
			statementMatches: suggestion ? [suggestion] : [],
		});
		expect(suggestions).toHaveLength(1);
		expect(suggestions[0]).toMatchObject({ kind: "statement" });
	});
});
