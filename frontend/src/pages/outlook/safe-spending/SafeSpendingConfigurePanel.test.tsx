import { act, render, renderHook, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import {
	account,
	defaultSafeSpendingSettings,
	schedule,
} from "@/mocks/safeSpendingTestBuilders.ts";
import { SafeSpendingConfigurePanel } from "./SafeSpendingConfigurePanel.tsx";
import { useSafeSpendingDraft } from "./useSafeSpendingDraft.ts";
import { emptySafeSpendingAutomatic } from "./useSafeSpendingSelections.ts";
import type { ReactNode } from "react";

vi.mock("@tanstack/react-router", () => ({
	Link: ({
		children,
		to,
		hash,
		className,
	}: {
		children: ReactNode;
		to: string;
		hash?: string;
		className?: string;
	}) => (
		<a href={`${to}${hash ? `#${hash}` : ""}`} className={className}>
			{children}
		</a>
	),
}));

const checking = account({ id: "checking", name: "Checking" });
const salary = schedule({
	id: "salary",
	name: "Salary",
	destinations: ["checking"],
	sourceAccountId: null,
});

function renderPanel(
	settings: Partial<typeof defaultSafeSpendingSettings>,
	automatic: typeof emptySafeSpendingAutomatic,
	monthlySavingsGoal?: number,
) {
	const hook = renderHook(() =>
		useSafeSpendingDraft({
			settings: { ...defaultSafeSpendingSettings, ...settings },
			updateSettings: vi.fn(async () => {}),
			accounts: [checking],
			schedules: [salary],
			automatic,
		}),
	);
	render(
		<SafeSpendingConfigurePanel
			formId="form"
			draft={hook.result.current}
			disabled={false}
			monthlySavingsGoal={monthlySavingsGoal}
		/>,
	);
	return hook;
}

function incomePill(name: string): HTMLElement {
	return screen.getByRole("button", { name: new RegExp(name) });
}

describe("SafeSpendingConfigurePanel income", () => {
	it("explains that automatic follows new cards and accounts", () => {
		renderPanel(
			{ incomeScheduleIds: null, cashAccountIds: ["checking"] },
			{
				...emptySafeSpendingAutomatic,
				income: ["salary"],
				candidateIncome: ["salary"],
			},
		);
		expect(
			screen.getByText("Automatic follows new cards and accounts."),
		).toBeTruthy();
		expect(screen.getByText("Safe spending settings")).toBeTruthy();
	});

	it("null income is automatic: shows the server effective selection", () => {
		renderPanel(
			{ incomeScheduleIds: null, cashAccountIds: ["checking"] },
			{
				...emptySafeSpendingAutomatic,
				income: ["salary"],
				candidateIncome: ["salary"],
			},
		);
		expect(incomePill("Salary").getAttribute("aria-pressed")).toBe("true");
	});

	it("explicit empty income selects none", () => {
		renderPanel(
			{ incomeScheduleIds: [], cashAccountIds: ["checking"] },
			{
				...emptySafeSpendingAutomatic,
				income: ["salary"],
				candidateIncome: ["salary"],
			},
		);
		expect(incomePill("Salary").getAttribute("aria-pressed")).toBe("false");
	});

	it("automatic until the user picks, then collapses back to null", () => {
		const hook = renderPanel(
			{ incomeScheduleIds: null, cashAccountIds: ["checking"] },
			{
				...emptySafeSpendingAutomatic,
				income: ["salary"],
				candidateIncome: ["salary"],
			},
		);
		// Automatic: salary effective, nothing explicit.
		expect(hook.result.current.draft.incomeScheduleIds).toBeNull();
		// User picks (toggles salary off): explicit empty list means none.
		act(() => hook.result.current.selections.toggleIncomeSource("salary"));
		expect(hook.result.current.draft.incomeScheduleIds).toEqual([]);
		// Toggling back to the automatic set collapses to null.
		act(() => hook.result.current.selections.toggleIncomeSource("salary"));
		expect(hook.result.current.draft.incomeScheduleIds).toBeNull();
	});
});
