import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { PatternToExistingSchedulePreview } from "@/api/generated/model/patternToExistingSchedulePreview.ts";
import { ExistingScheduleDialog } from "./RecurringPatterns.tsx";

const previewState = vi.hoisted(() => ({
	preview: null as PatternToExistingSchedulePreview | null,
}));

vi.mock("@/state/workspaceResources.ts", () => ({
	useTransactionCatalog: () => ({
		data: {
			items: [{ kind: "schedule", id: "sched-1", name: "Phone Payments" }],
		},
	}),
}));

vi.mock("@/state/analyses.ts", () => ({
	usePatternToExistingSchedulePreview: () => ({
		data: previewState.preview,
		isPending: false,
		isError: false,
	}),
	useAddPatternToExistingSchedule: () => ({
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
});
