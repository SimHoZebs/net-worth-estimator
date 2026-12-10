import { describe, expect, it } from "vitest";
import type { SettleCandidateRow } from "@/api/generated/model/settleCandidateRow.ts";
import type { Transaction } from "@/domain/model.ts";
import { buildInsightSuggestions } from "./TransactionInsights.tsx";

function hold(overrides: Partial<Transaction> = {}): Transaction {
	return {
		id: "hold",
		claimScheduleId: null,
		claimOccurrenceDate: null,
		void: false,
		pending: false,
		...overrides,
	} as Transaction;
}

const posted: SettleCandidateRow[] = [
	{
		transactionId: "posted",
		name: "Posted charge",
		amount: 135,
		date: "2026-11-01",
	},
];

describe("settle suggestions in the insight queue", () => {
	it("queues a vanished hold with server-ranked candidates", () => {
		const suggestions = buildInsightSuggestions({
			findings: [],
			transactionId: "hold",
			holdRow: hold({ void: true }),
			candidates: posted,
		});
		expect(suggestions).toHaveLength(1);
		expect(suggestions[0]?.kind).toBe("hold");
	});

	it("queues a pending hold with server-ranked candidates", () => {
		const suggestions = buildInsightSuggestions({
			findings: [],
			transactionId: "hold",
			holdRow: hold({ pending: true }),
			candidates: posted,
		});
		expect(suggestions).toHaveLength(1);
		expect(suggestions[0]).toMatchObject({ kind: "hold" });
	});

	it("queues no suggestion without candidates", () => {
		expect(
			buildInsightSuggestions({
				findings: [],
				transactionId: "hold",
				holdRow: hold({ pending: true }),
				candidates: [],
			}),
		).toEqual([]);
	});

	it("reacts to the server list without rechecking row lifecycle", () => {
		// Eligibility is the server's classification: settled rows never
		// receive candidates and auto-converting pending holds receive an
		// empty list, so a non-empty list always queues the hold action.
		const suggestions = buildInsightSuggestions({
			findings: [],
			transactionId: "hold",
			holdRow: hold(),
			candidates: posted,
		});
		expect(suggestions).toHaveLength(1);
		expect(suggestions[0]).toMatchObject({ kind: "hold" });
	});
});
