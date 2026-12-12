import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { AnalysisFinding } from "@/api/generated/model/analysisFinding.ts";
import type { PatternToExistingSchedulePreview } from "@/api/generated/model/patternToExistingSchedulePreview.ts";
import type { PatternToNewSchedulePreview } from "@/api/generated/model/patternToNewSchedulePreview.ts";
import type { RecurringPattern } from "@/domain/recurringPatterns.ts";
import type { Transaction } from "@/domain/model.ts";
import { financialModelFixture } from "@/mocks/financialModel.ts";
import {
	Sheet,
	SheetBody,
	SheetContent,
	SheetDescription,
	SheetHeader,
	SheetTitle,
} from "@/components/ui/sheet.tsx";
import { FORECAST_SCHEDULE_LINK_HEADING } from "../analysis/RecurringPatterns.tsx";
import {
	TransactionInsightsPanel,
	type InsightSuggestion,
} from "./TransactionInsights.tsx";

const mocks = vi.hoisted(() => ({
	preview: null as PatternToExistingSchedulePreview | null,
	patternPreview: null as PatternToNewSchedulePreview | null,
	existingPending: false,
	transactions: [] as Transaction[],
	addMutate: vi.fn(),
}));

vi.mock("@/state/analyses.ts", () => ({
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
	usePatternToExistingSchedulePreview: () =>
		mocks.existingPending
			? { data: undefined, isPending: true, isError: false }
			: { data: mocks.preview, isPending: false, isError: false },
	useAddPatternToExistingSchedule: () => ({
		mutate: mocks.addMutate,
		isPending: false,
	}),
	usePatternToNewSchedulePreview: () => ({
		data: mocks.patternPreview,
		isPending: false,
		isError: false,
	}),
	useCreatePatternToNewSchedule: () => ({ mutate: vi.fn(), isPending: false }),
}));

vi.mock("@/state/workspaceResources.ts", () => ({
	useTransactionCatalog: () => ({
		data: {
			items: [
				{ kind: "schedule", id: "sched-1", name: "Phone Payments" },
				{ kind: "transaction", id: "t1", name: "Phone Payment" },
				{ kind: "transaction", id: "t2", name: "Phone Payment" },
			],
		},
	}),
}));

vi.mock("@/state/savedState.ts", () => ({
	useSavedAccounts: () => [],
	useSavedTransactions: () => mocks.transactions,
}));

function savedTransaction(
	id: string,
	overrides: Partial<Transaction> = {},
): Transaction {
	return {
		...financialModelFixture.transactions[0]!,
		id,
		name: "Phone Payment",
		kind: "transaction",
		amount: 999,
		amountKnown: true,
		fromId: "checking",
		toId: null,
		destinations: [],
		startDate: "2026-08-03",
		...overrides,
	};
}

function recurringFinding(id: string, transactionId: string): AnalysisFinding {
	return {
		id,
		transactionId,
		kind: "recurring",
		provider: "acme",
		product: "monthly",
		role: "outflow",
		strength: "moderate",
		status: "active",
		stale: false,
		dismissed: false,
		runId: "run-1",
		feedbackRevision: 0,
		evidence: [
			{
				code: "recurring.cadence",
				reason: "test",
				transactionIds: ["t1", "t2"],
			},
		],
	} as AnalysisFinding;
}

function recurringSuggestion(): InsightSuggestion {
	const anchor = recurringFinding("finding-1", "t1");
	const pattern: RecurringPattern = {
		key: "pattern-1",
		merchant: "acme",
		cadence: "monthly",
		findings: [anchor, recurringFinding("finding-2", "t2")],
		anchor,
	};
	return { kind: "recurring", pattern, priority: 2 };
}

const names = new Map([
	["t1", "Phone Payment"],
	["t2", "Phone Payment"],
]);

function renderPanel(suggestions: InsightSuggestion[]) {
	return render(
		<TransactionInsightsPanel
			suggestions={suggestions}
			names={names}
			readOnly={false}
			onDone={() => {}}
		/>,
	);
}

beforeEach(() => {
	mocks.preview = {
		findingId: "finding-1",
		patternKey: "key",
		merchant: "Phone Payment",
		cadence: "monthly",
		accountId: "checking",
		scheduleId: "sched-1",
		scheduleName: "Phone Payments",
		claimable: true,
		assignments: [
			{ transactionId: "t1", date: "2026-09-03", amount: "85.00" },
			{ transactionId: "t2", date: "2026-10-03", amount: "85.00" },
		],
	};
	mocks.patternPreview = {
		findingId: "finding-1",
		patternKey: "key",
		merchant: "Phone Payment",
		cadence: "monthly",
		accountId: "checking",
		creatable: true,
		currency: "USD",
		direction: "outflow",
		occurrences: [
			{ transactionId: "t1", date: "2026-08-03", amount: "84.00" },
			{ transactionId: "t2", date: "2026-08-03", amount: "84.00" },
		],
		typicalAmount: "84.00",
		upcoming: [],
	};
	mocks.existingPending = false;
	mocks.transactions = [savedTransaction("t1"), savedTransaction("t2")];
	mocks.addMutate.mockReset();
});

describe("link to existing schedule from suggestions", () => {
	it("renders inline with no dialog and Back returns to the question with focus restored", async () => {
		const user = userEvent.setup();
		renderPanel([recurringSuggestion()]);
		expect(
			screen.getByText("Add this repeating payment to your forecast?"),
		).toBeTruthy();
		const linkButton = screen.getByRole("button", {
			name: /Link to existing schedule for Phone Payment/i,
		});
		await user.click(linkButton);

		expect(screen.queryByRole("dialog")).toBeNull();
		expect(
			screen.getByRole("heading", {
				name: FORECAST_SCHEDULE_LINK_HEADING,
				level: 3,
			}),
		).toBeTruthy();
		expect(
			screen.queryByText("Add this repeating payment to your forecast?"),
		).toBeNull();

		const rows = screen.getAllByRole("row");
		expect(rows).toHaveLength(2);
		expect(rows[0]!.textContent).toContain("Phone Payment");
		expect(rows[0]!.textContent).toContain("Sep 3, 2026");
		expect(rows[0]!.textContent).toContain("−$85.00");
		expect(rows[0]!.textContent).not.toContain("$999");
		expect(rows[1]!.textContent).toContain("Oct 3, 2026");

		await user.click(screen.getByRole("button", { name: "Back" }));
		expect(
			screen.getByText("Add this repeating payment to your forecast?"),
		).toBeTruthy();
		await waitFor(() =>
			expect(document.activeElement).toBe(
				screen.getByRole("button", {
					name: /Link to existing schedule for Phone Payment/i,
				}),
			),
		);
	});

	it("shows pattern payments above the select while the existing preview is pending", async () => {
		const user = userEvent.setup();
		mocks.existingPending = true;
		renderPanel([recurringSuggestion()]);
		await user.click(
			screen.getByRole("button", {
				name: /Link to existing schedule for Phone Payment/i,
			}),
		);
		expect(screen.queryByRole("dialog")).toBeNull();
		const paymentsHeading = screen.getByRole("heading", { name: "Payments" });
		const selectLabel = screen.getByText("Existing forecast schedule");
		// The payments section sits above the schedule select.
		expect(
			paymentsHeading.compareDocumentPosition(selectLabel) &
				Node.DOCUMENT_POSITION_FOLLOWING,
		).toBeTruthy();
		const rows = screen.getAllByRole("row");
		expect(rows).toHaveLength(2);
		expect(rows[0]!.textContent).toContain("Phone Payment");
		expect(rows[0]!.textContent).toContain("Aug 3, 2026");
		expect(rows[0]!.textContent).toContain("−$84.00");
		expect(rows[0]!.textContent).not.toContain("Sep 3, 2026");
		expect(screen.getByText("Checking the forecast schedule…")).toBeTruthy();
	});

	it("stays mounted when the queue refresh removes the active suggestion", async () => {
		const user = userEvent.setup();
		const { rerender } = renderPanel([recurringSuggestion()]);
		await user.click(
			screen.getByRole("button", {
				name: /Link to existing schedule for Phone Payment/i,
			}),
		);
		expect(
			screen.getByRole("heading", { name: FORECAST_SCHEDULE_LINK_HEADING }),
		).toBeTruthy();

		rerender(
			<TransactionInsightsPanel
				suggestions={[]}
				names={names}
				readOnly={false}
				onDone={() => {}}
			/>,
		);
		expect(screen.queryByRole("dialog")).toBeNull();
		expect(
			screen.getByRole("heading", { name: FORECAST_SCHEDULE_LINK_HEADING }),
		).toBeTruthy();
		expect(screen.getAllByRole("row")).toHaveLength(2);

		await user.click(screen.getByRole("button", { name: "Back" }));
		expect(screen.getByText("All caught up")).toBeTruthy();
		expect(screen.getByRole("button", { name: "Done" })).toBeTruthy();
	});

	it("restores focus to the link button after Back inside the real sheet", async () => {
		const user = userEvent.setup();
		render(
			<Sheet open>
				<SheetContent side="right">
					<SheetHeader>
						<SheetTitle>Suggestions</SheetTitle>
						<SheetDescription>
							Small checks to improve future estimates
						</SheetDescription>
					</SheetHeader>
					<SheetBody>
						<TransactionInsightsPanel
							suggestions={[recurringSuggestion()]}
							names={names}
							readOnly={false}
							onDone={() => {}}
						/>
					</SheetBody>
				</SheetContent>
			</Sheet>,
		);
		await user.click(
			screen.getByRole("button", {
				name: /Link to existing schedule for Phone Payment/i,
			}),
		);
		expect(
			screen.getByRole("heading", { name: FORECAST_SCHEDULE_LINK_HEADING }),
		).toBeTruthy();
		await user.click(screen.getByRole("button", { name: "Back" }));
		expect(
			screen.getByText("Add this repeating payment to your forecast?"),
		).toBeTruthy();
		await waitFor(() =>
			expect(document.activeElement).toBe(
				screen.getByRole("button", {
					name: /Link to existing schedule for Phone Payment/i,
				}),
			),
		);
	});
});
