import { render, renderHook, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { SafeSpendingSettings } from "@/api/contracts.ts";
import { financialModelFixture } from "@/mocks/financialModel.ts";
import { summaryFixture } from "@/mocks/safeSpendingSummary.ts";
import { SafeSpendingPreview } from "./SafeSpendingPreview.tsx";
import { buildSafeSpendingActivity } from "./safeSpendingActivity.ts";
import { resolveSafeSpendingSelections } from "./useSafeSpendingSelections.ts";
import { useSafeSpendingActivity } from "./useSafeSpendingActivity.ts";

const observers = vi.hoisted(() => ({
	summary: vi.fn(),
	settings: vi.fn(),
	accounts: vi.fn(),
	transactions: vi.fn(),
	schedules: vi.fn(),
	transferLinks: vi.fn(),
}));

vi.mock("@/state/useSafeSpendingSummary.ts", () => ({
	useSafeSpendingSummary: observers.summary,
}));
vi.mock("@/state/useSafeSpendingSettings.ts", () => ({
	useSafeSpendingSettings: observers.settings,
}));
vi.mock("@/state/savedState.ts", () => ({
	useSavedAccounts: observers.accounts,
	useSavedTransactions: observers.transactions,
	useSavedSchedules: observers.schedules,
}));
vi.mock("@/state/analyses.ts", () => ({
	useTransferLinks: observers.transferLinks,
}));
vi.mock("./SafeSpendingBudget.tsx", () => ({
	SafeSpendingBudget: () => null,
}));

const settings: SafeSpendingSettings = {
	cycleStartDay: 20,
	paydayDay: 30,
	savingsTarget: 0,
	accountIds: null,
	spendingAccountIds: null,
	incomeScheduleIds: [],
	transactionIds: null,
};
const accounts = financialModelFixture.accounts;
const transactions = financialModelFixture.transactions;
const summary = summaryFixture({
	cycleStart: "2026-11-01",
	cycleEnd: "2026-11-30",
	cashAsOf: "2026-11-30",
});

beforeEach(() => {
	observers.summary.mockReset().mockReturnValue({
		data: summary,
		isError: false,
		isPending: false,
		refetch: vi.fn(),
	});
	observers.settings.mockReset().mockReturnValue({
		saved: settings,
		pending: false,
		error: false,
		mutating: false,
		revision: 0,
		updateSettings: vi.fn(),
		retry: vi.fn(),
	});
	observers.accounts.mockReset().mockReturnValue(accounts);
	observers.transactions.mockReset().mockReturnValue(transactions);
	observers.schedules.mockReset().mockReturnValue([]);
	observers.transferLinks.mockReset().mockReturnValue({
		data: { links: [] },
		isError: false,
		isFetching: false,
		refetch: vi.fn(),
	});
});

describe("useSafeSpendingActivity", () => {
	it("derives from resolved inputs without installing duplicate observers", () => {
		const transferLinks = { links: [] };
		const { result } = renderHook(() =>
			useSafeSpendingActivity({
				accounts,
				transactions,
				savedRules: [],
				rules: [],
				settings,
				summary,
				transferLinks,
				order: "oldest",
			}),
		);

		for (const observer of Object.values(observers))
			expect(observer).not.toHaveBeenCalled();

		const { trackedIds, spendingIds } = resolveSafeSpendingSelections({
			accounts,
			rules: [],
			savedRules: [],
			settings,
			displayToday: summary.cashAsOf,
		});
		expect(result.current).toEqual(
			buildSafeSpendingActivity({
				accounts,
				transactions,
				trackedIds,
				spendingIds,
				summary,
				transferLinks: [],
				order: "oldest",
			}),
		);
	});

	it("keeps one summary observer when the detail is open", () => {
		render(
			<SafeSpendingPreview
				detail="configure"
				onDetail={vi.fn()}
				onTabChange={vi.fn()}
			/>,
		);

		expect(screen.getByRole("dialog")).toBeTruthy();
		expect(observers.summary).toHaveBeenCalledOnce();
	});
});
