import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { PatternToExistingSchedulePreview } from "@/api/generated/model/patternToExistingSchedulePreview.ts";
import type { PatternToNewSchedulePreview } from "@/api/generated/model/patternToNewSchedulePreview.ts";
import type { Transaction } from "@/domain/model.ts";
import { financialModelFixture } from "@/mocks/financialModel.ts";
import {
	ExistingScheduleDialog,
	ExistingScheduleLink,
	FORECAST_SCHEDULE_LINK_HEADING,
	NewScheduleDialog,
} from "./RecurringPatterns.tsx";

const previewState = vi.hoisted(() => ({
	preview: null as PatternToExistingSchedulePreview | null,
	patternPreview: null as PatternToNewSchedulePreview | null,
	existingPending: false,
	existingError: false,
	newError: false,
	existingRefetch: vi.fn(async () => undefined),
	newRefetch: vi.fn(async () => undefined),
	catalogItems: [
		{ kind: "schedule", id: "sched-1", name: "Phone Payments" },
	] as { kind: string; id: string; name: string }[],
	transactions: [] as Transaction[],
	addMutate: vi.fn(),
}));

vi.mock("@/state/workspaceResources.ts", () => ({
	useTransactionCatalog: () => ({
		data: { items: previewState.catalogItems },
	}),
}));

vi.mock("@/state/savedState.ts", () => ({
	useSavedAccounts: () => [],
	useSavedTransactions: () => previewState.transactions,
}));

vi.mock("@/state/analyses.ts", () => ({
	usePatternToExistingSchedulePreview: (
		_findingId: string,
		scheduleId?: string,
	) => {
		if (!scheduleId) {
			return {
				data: undefined,
				isPending: false,
				isError: false,
				refetch: previewState.existingRefetch,
			};
		}
		if (previewState.existingPending) {
			return {
				data: undefined,
				isPending: true,
				isError: false,
				refetch: previewState.existingRefetch,
			};
		}
		if (previewState.existingError) {
			return {
				data: undefined,
				isPending: false,
				isError: true,
				refetch: previewState.existingRefetch,
			};
		}
		return {
			data: previewState.preview,
			isPending: false,
			isError: false,
			refetch: previewState.existingRefetch,
		};
	},
	usePatternToNewSchedulePreview: () => ({
		data: previewState.patternPreview,
		isPending: false,
		isError: previewState.newError,
		refetch: previewState.newRefetch,
	}),
	useAddPatternToExistingSchedule: () => ({
		mutate: previewState.addMutate,
		isPending: false,
	}),
	useCreatePatternToNewSchedule: () => ({
		mutate: vi.fn(),
		isPending: false,
	}),
}));

function basePreview(
	overrides: Partial<PatternToExistingSchedulePreview>,
): PatternToExistingSchedulePreview {
	return {
		findingId: "finding-1",
		patternKey: "key",
		merchant: "Zelle",
		cadence: "monthly",
		accountId: "checking",
		scheduleId: "sched-1",
		scheduleName: "Phone Payments",
		claimable: true,
		assignments: [],
		...overrides,
	};
}

function basePatternPreview(
	overrides: Partial<PatternToNewSchedulePreview>,
): PatternToNewSchedulePreview {
	return {
		findingId: "finding-1",
		patternKey: "key",
		merchant: "Zelle",
		cadence: "monthly",
		accountId: "checking",
		creatable: true,
		currency: "USD",
		direction: "outflow",
		occurrences: [],
		typicalAmount: "85.00",
		upcoming: [],
		...overrides,
	};
}

function savedTransaction(overrides: Partial<Transaction> = {}): Transaction {
	return {
		...financialModelFixture.transactions[0]!,
		id: "t1",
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

beforeEach(() => {
	previewState.preview = null;
	previewState.patternPreview = null;
	previewState.existingPending = false;
	previewState.existingError = false;
	previewState.newError = false;
	previewState.existingRefetch.mockReset();
	previewState.newRefetch.mockReset();
	previewState.catalogItems = [
		{ kind: "schedule", id: "sched-1", name: "Phone Payments" },
	];
	previewState.transactions = [];
	previewState.addMutate.mockReset();
});

describe("ExistingScheduleDialog", () => {
	it("tells the user linking moves the schedule start", () => {
		previewState.preview = basePreview({
			scheduleStartDateMoved: true,
			scheduleStartDate: "2026-09-02",
		});
		render(
			<ExistingScheduleDialog
				findingId="finding-1"
				title="Zelle"
				names={new Map()}
				readOnly={false}
				onClose={() => {}}
			/>,
		);
		const line = screen.getByText(/Linking moves this schedule's start to/i);
		expect(line.textContent).toContain("Sep 2, 2026");
	});

	it("shows no start-move line when the schedule start is unchanged", () => {
		previewState.preview = basePreview({ scheduleStartDateMoved: false });
		render(
			<ExistingScheduleDialog
				findingId="finding-1"
				title="Zelle"
				names={new Map()}
				readOnly={false}
				onClose={() => {}}
			/>,
		);
		expect(
			screen.queryByText(/Linking moves this schedule's start to/i),
		).toBeNull();
	});

	it("renders assignment rows once the existing preview loads", () => {
		previewState.transactions = [savedTransaction()];
		previewState.patternPreview = basePatternPreview({
			occurrences: [
				{ transactionId: "t1", date: "2026-08-03", amount: "84.00" },
				{ transactionId: "t2", date: "2026-08-03", amount: "84.00" },
			],
		});
		previewState.preview = basePreview({
			assignments: [
				{ transactionId: "t1", date: "2026-09-03", amount: "85.00" },
				{ transactionId: "t2", date: "2026-10-03", amount: "86.50" },
			],
		});
		render(
			<ExistingScheduleDialog
				findingId="finding-1"
				title="Zelle"
				names={new Map([["t2", "Fallback Payment"]])}
				readOnly={false}
				onClose={() => {}}
			/>,
		);
		expect(screen.getByText("Payments this link updates.")).toBeTruthy();
		expect(screen.getByRole("heading", { name: "Payments" }).tagName).toBe(
			"H3",
		);
		const rows = screen.getAllByRole("row");
		expect(rows).toHaveLength(2);
		// The assignment date and amount are what the link records, so they
		// win over the pattern occurrence and the saved transaction values.
		expect(rows[0]!.textContent).toContain("Phone Payment");
		expect(rows[0]!.textContent).toContain("Sep 3, 2026");
		expect(rows[0]!.textContent).toContain("−$85.00");
		expect(rows[0]!.textContent).not.toContain("$999");
		expect(rows[0]!.textContent).not.toContain("Aug 3, 2026");
		// Unresolved transactions fall back to the names map title.
		expect(rows[1]!.textContent).toContain("Fallback Payment");
		expect(rows[1]!.textContent).toContain("Oct 3, 2026");
		expect(rows[1]!.textContent).toContain("−$86.50");
	});
});

describe("forecast preview failures offer a working retry", () => {
	it("new schedule dialog refetches its preview", async () => {
		const user = userEvent.setup();
		previewState.newError = true;
		render(
			<NewScheduleDialog
				findingId="finding-1"
				title="Zelle"
				readOnly={false}
				onClose={() => {}}
			/>,
		);
		expect(
			screen.getByText(/The forecast plan could not be loaded\. Try again\./),
		).toBeTruthy();
		await user.click(screen.getByRole("button", { name: "Retry" }));
		expect(previewState.newRefetch).toHaveBeenCalledOnce();
	});

	it("existing schedule dialog refetches its preview", async () => {
		const user = userEvent.setup();
		previewState.existingError = true;
		render(
			<ExistingScheduleDialog
				findingId="finding-1"
				title="Zelle"
				names={new Map()}
				readOnly={false}
				onClose={() => {}}
			/>,
		);
		expect(
			screen.getByText(/The link preview could not be loaded\. Try again\./),
		).toBeTruthy();
		await user.click(screen.getByRole("button", { name: "Retry" }));
		expect(previewState.existingRefetch).toHaveBeenCalledOnce();
	});
});

describe("ExistingScheduleLink payments", () => {
	const names = new Map([["t2", "Fallback Payment"]]);

	function linkElement(onClose: () => void) {
		return (
			<ExistingScheduleLink
				findingId="finding-1"
				title="Phone Payment"
				names={names}
				readOnly={false}
				onClose={onClose}
			/>
		);
	}

	it("shows pattern payments while the existing preview is pending or errors, then switches to assignments", () => {
		previewState.transactions = [savedTransaction()];
		previewState.patternPreview = basePatternPreview({
			direction: "inflow",
			occurrences: [
				{ transactionId: "t1", date: "2026-08-03", amount: "84.00" },
				{ transactionId: "t2", date: "2026-07-03", amount: "86.50" },
			],
		});
		previewState.existingPending = true;
		const onClose = vi.fn();
		const { rerender } = render(linkElement(onClose));

		// Pending: pattern occurrences, signed by the pattern direction
		// (inflow) rather than the fallback outflow default.
		expect(screen.getByRole("heading", { name: "Payments" })).toBeTruthy();
		let rows = screen.getAllByRole("row");
		expect(rows).toHaveLength(2);
		expect(rows[0]!.textContent).toContain("Phone Payment");
		expect(rows[0]!.textContent).toContain("Aug 3, 2026");
		expect(rows[0]!.textContent).toContain("+$84.00");
		expect(rows[0]!.textContent).not.toContain("$999");
		expect(rows[1]!.textContent).toContain("Fallback Payment");
		expect(rows[1]!.textContent).toContain("Jul 3, 2026");
		expect(rows[1]!.textContent).toContain("+$86.50");

		// Error: the same pattern payments stay.
		previewState.existingPending = false;
		previewState.existingError = true;
		rerender(linkElement(onClose));
		rows = screen.getAllByRole("row");
		expect(rows).toHaveLength(2);
		expect(rows[0]!.textContent).toContain("Aug 3, 2026");
		expect(rows[0]!.textContent).toContain("+$84.00");

		// Loaded: rows switch in place to the assignment dates/amounts.
		previewState.existingError = false;
		previewState.preview = basePreview({
			assignments: [
				{ transactionId: "t1", date: "2026-09-03", amount: "85.00" },
				{ transactionId: "t2", date: "2026-10-03", amount: "86.50" },
			],
		});
		rerender(linkElement(onClose));
		expect(screen.getByRole("heading", { name: "Payments" })).toBeTruthy();
		rows = screen.getAllByRole("row");
		expect(rows).toHaveLength(2);
		expect(rows[0]!.textContent).toContain("Sep 3, 2026");
		expect(rows[0]!.textContent).toContain("+$85.00");
		expect(rows[0]!.textContent).not.toContain("Aug 3, 2026");
		expect(rows[1]!.textContent).toContain("Oct 3, 2026");
		expect(rows[1]!.textContent).toContain("+$86.50");
	});

	it("shows pattern payments with no schedule selected", () => {
		previewState.catalogItems = [];
		previewState.transactions = [savedTransaction()];
		previewState.patternPreview = basePatternPreview({
			direction: "outflow",
			occurrences: [
				{ transactionId: "t1", date: "2026-08-03", amount: "84.00" },
			],
		});
		previewState.preview = basePreview({
			assignments: [
				{ transactionId: "t1", date: "2026-09-03", amount: "85.00" },
			],
		});
		render(linkElement(() => {}));
		expect(
			screen.getByText("Forecast schedule for these recorded payments."),
		).toBeTruthy();
		const rows = screen.getAllByRole("row");
		expect(rows).toHaveLength(1);
		expect(rows[0]!.textContent).toContain("Phone Payment");
		expect(rows[0]!.textContent).toContain("Aug 3, 2026");
		expect(rows[0]!.textContent).toContain("−$84.00");
		expect(rows[0]!.textContent).not.toContain("Sep 3, 2026");
	});
});

describe("ExistingScheduleLink inline", () => {
	it("renders without a dialog and Back returns via onClose", async () => {
		const user = userEvent.setup();
		const onClose = vi.fn();
		previewState.transactions = [savedTransaction()];
		previewState.preview = basePreview({
			assignments: [
				{ transactionId: "t1", date: "2026-09-03", amount: "85.00" },
			],
		});
		render(
			<ExistingScheduleLink
				findingId="finding-1"
				title="Phone Payment"
				names={new Map()}
				readOnly={false}
				onClose={onClose}
			/>,
		);
		expect(screen.queryByRole("dialog")).toBeNull();
		expect(
			screen.getByRole("heading", {
				name: FORECAST_SCHEDULE_LINK_HEADING,
				level: 3,
			}),
		).toBeTruthy();
		expect(screen.getByRole("heading", { name: "Payments" }).tagName).toBe(
			"H4",
		);
		await user.click(screen.getByRole("button", { name: "Back" }));
		expect(onClose).toHaveBeenCalledOnce();
	});

	it("shows the success message and Close returns via onClose", async () => {
		const user = userEvent.setup();
		const onClose = vi.fn();
		previewState.addMutate.mockImplementation((...args: unknown[]) => {
			const options = args[1] as {
				onSuccess: (result: unknown) => void;
			};
			options.onSuccess({ matches: [{}, {}] });
		});
		previewState.transactions = [savedTransaction()];
		previewState.preview = basePreview({
			assignments: [
				{ transactionId: "t1", date: "2026-09-03", amount: "85.00" },
			],
		});
		render(
			<ExistingScheduleLink
				findingId="finding-1"
				title="Phone Payment"
				names={new Map()}
				readOnly={false}
				onClose={onClose}
			/>,
		);
		await user.click(
			screen.getByRole("button", { name: "Link payments to schedule" }),
		);
		expect(
			screen.getByText(/2 recorded payments now record an occurrence of/),
		).toBeTruthy();
		await user.click(screen.getByRole("button", { name: "Close" }));
		expect(onClose).toHaveBeenCalledOnce();
	});
});
