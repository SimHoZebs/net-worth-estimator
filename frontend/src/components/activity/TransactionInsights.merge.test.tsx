import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { SettleCandidateRow } from "@/api/generated/model/settleCandidateRow.ts";
import type { Transaction } from "@/domain/model.ts";
import { financialModelFixture } from "@/mocks/financialModel.ts";
import {
	TransactionInsightsPanel,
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

function renderHoldPanel(
	holdRow: Transaction,
	candidates: SettleCandidateRow[],
) {
	const suggestions: InsightSuggestion[] = [
		{ kind: "hold", holdRow, candidates, priority: 0 },
	];
	render(
		<QueryClientProvider client={new QueryClient()}>
			<TransactionInsightsPanel
				suggestions={suggestions}
				names={new Map()}
				readOnly={false}
				onDone={() => {}}
				onMergeHold={async () => ({ ok: true })}
			/>
		</QueryClientProvider>,
	);
}

describe("merge and remove hold", () => {
	it("keeps the merge available when occurrences differ; the server decides", () => {
		renderHoldPanel(hold(), [
			candidate({ claimScheduleId: "rule", claimOccurrenceDate: "2026-10-22" }),
		]);
		expect(
			(
				screen.getByRole("button", {
					name: /merge and remove hold/i,
				}) as HTMLButtonElement
			).disabled,
		).toBe(false);
		expect(screen.queryByText(/release one claim before merging/i)).toBeNull();
	});

	it("keeps the merge when both sides record the same occurrence", () => {
		renderHoldPanel(hold(), [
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
		renderHoldPanel(hold(), [candidate()]);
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
