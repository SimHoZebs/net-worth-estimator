import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { SettleCandidateRow } from "@/api/generated/model/settleCandidateRow.ts";
import type { Transaction } from "@/domain/model.ts";
import { financialModelFixture } from "@/mocks/financialModel.ts";
import {
	TransactionInsightsPanel,
	voidMergeConflict,
	type InsightSuggestion,
} from "./TransactionInsights.tsx";

vi.mock("../../state/analyses.ts", () => ({
	useReviewAnalysisFinding: () => ({
		mutate: vi.fn(),
		isPending: false,
		isError: false,
	}),
	useDismissAnalysisFinding: () => ({
		mutate: vi.fn(),
		isPending: false,
		isError: false,
	}),
}));

function hold(overrides: Partial<Transaction> = {}): Transaction {
	return {
		...financialModelFixture.transactions[0]!,
		id: "hold",
		name: "Vanished hold",
		kind: "transaction",
		void: true,
		pending: false,
		claimScheduleId: "rule",
		claimOccurrenceDate: "2026-10-15",
		...overrides,
	};
}

function candidate(
	overrides: Partial<SettleCandidateRow> = {},
): SettleCandidateRow {
	return {
		transactionId: "posted",
		name: "Posted charge",
		amount: 42.1,
		date: "2026-10-16",
		...overrides,
	};
}

function renderVoidPanel(
	voidRow: Transaction,
	candidates: SettleCandidateRow[],
) {
	const suggestions: InsightSuggestion[] = [
		{ kind: "void", voidRow, candidates, priority: 0 },
	];
	render(
		<QueryClientProvider client={new QueryClient()}>
			<TransactionInsightsPanel
				suggestions={suggestions}
				names={new Map()}
				readOnly={false}
				onDone={() => {}}
				onMergeVoid={async () => true}
			/>
		</QueryClientProvider>,
	);
}

describe("voidMergeConflict", () => {
	it("flags a doubly-claimed pair with different occurrences", () => {
		expect(
			voidMergeConflict(
				hold(),
				candidate({
					claimScheduleId: "rule",
					claimOccurrenceDate: "2026-10-22",
				}),
			),
		).toBe(true);
		expect(
			voidMergeConflict(
				hold(),
				candidate({
					claimScheduleId: "other",
					claimOccurrenceDate: "2026-10-15",
				}),
			),
		).toBe(true);
	});

	it("keeps the move path for a shared occurrence or an unclaimed charge", () => {
		expect(
			voidMergeConflict(
				hold(),
				candidate({
					claimScheduleId: "rule",
					claimOccurrenceDate: "2026-10-15",
				}),
			),
		).toBe(false);
		expect(voidMergeConflict(hold(), candidate())).toBe(false);
		expect(
			voidMergeConflict(
				hold({ claimScheduleId: null }),
				candidate({
					claimScheduleId: "rule",
					claimOccurrenceDate: "2026-10-15",
				}),
			),
		).toBe(false);
		expect(voidMergeConflict(hold(), null)).toBe(false);
	});
});

describe("merge and remove hold", () => {
	it("disables the merge with an explanation when occurrences differ", () => {
		renderVoidPanel(hold(), [
			candidate({ claimScheduleId: "rule", claimOccurrenceDate: "2026-10-22" }),
		]);
		expect(
			(
				screen.getByRole("button", {
					name: /merge and remove hold/i,
				}) as HTMLButtonElement
			).disabled,
		).toBe(true);
		expect(screen.getByText(/release one claim before merging/i)).toBeTruthy();
	});

	it("keeps the merge when both sides record the same occurrence", () => {
		renderVoidPanel(hold(), [
			candidate({ claimScheduleId: "rule", claimOccurrenceDate: "2026-10-15" }),
		]);
		expect(
			(
				screen.getByRole("button", {
					name: /merge and remove hold/i,
				}) as HTMLButtonElement
			).disabled,
		).toBe(false);
		expect(screen.getByText(/its claim stays/i)).toBeTruthy();
	});

	it("moves the claim when the posted charge records none", () => {
		renderVoidPanel(hold(), [candidate()]);
		expect(
			(
				screen.getByRole("button", {
					name: /merge and remove hold/i,
				}) as HTMLButtonElement
			).disabled,
		).toBe(false);
		expect(screen.getByText(/records the occurrence of/i)).toBeTruthy();
	});
});
