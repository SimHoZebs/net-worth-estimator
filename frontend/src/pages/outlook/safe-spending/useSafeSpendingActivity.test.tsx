import { render, renderHook, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { financialModelFixture } from "@/mocks/financialModel.ts";
import { defaultSafeSpendingSettings } from "@/mocks/safeSpendingTestBuilders.ts";
import { summaryFixture } from "@/mocks/safeSpendingSummary.ts";
import { SafeSpendingPreview } from "./SafeSpendingPreview.tsx";
import { buildSafeSpendingActivity } from "./safeSpendingActivity.ts";
import { useSafeSpendingActivity } from "./useSafeSpendingActivity.ts";

const observers = vi.hoisted(() => ({
	summary: vi.fn(),
	settings: vi.fn(),
	transactions: vi.fn(),
	schedules: vi.fn(),
	scheduleTransactions: vi.fn(),
	transferLinks: vi.fn(),
}));

vi.mock("@/state/useSafeSpendingSummary.ts", () => ({
	useSafeSpendingSummary: observers.summary,
}));
vi.mock("@/state/useSafeSpendingSettings.ts", () => ({
	useSafeSpendingSettings: observers.settings,
}));
vi.mock("@/state/savedState.ts", () => ({
	useSavedTransactionsForAccounts: observers.transactions,
	useSavedSchedules: observers.schedules,
	useSavedScheduleTransactions: observers.scheduleTransactions,
}));
vi.mock("@/state/analyses.ts", () => ({
	useTransferLinks: observers.transferLinks,
}));
vi.mock("./SafeSpendingBudget.tsx", () => ({
	SafeSpendingBudget: () => null,
}));

const settings = defaultSafeSpendingSettings;
const accounts = financialModelFixture.accounts;
const transactions = financialModelFixture.transactions;
const summary = summaryFixture({
	periodStart: "2026-10-30",
	cashAsOf: "2026-11-30",
	effectiveCashAccountIds: ["checking"],
	effectiveCardAccountIds: ["card"],
	effectiveBillScheduleIds: [],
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
	observers.transactions.mockReset().mockReturnValue(transactions);
	observers.schedules.mockReset().mockReturnValue([]);
	observers.scheduleTransactions.mockReset().mockReturnValue([]);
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
				summary,
				transferLinks,
				order: "oldest",
			}),
		);

		for (const observer of Object.values(observers))
			expect(observer).not.toHaveBeenCalled();

		expect(result.current).toEqual(
			buildSafeSpendingActivity({
				accounts,
				transactions,
				trackedIds: summary.effectiveCardAccountIds ?? [],
				spendingIds: summary.effectiveCashAccountIds ?? [],
				summary,
				transferLinks: [],
				order: "oldest",
			}),
		);
	});

	it("keeps one summary observer when the detail is open", () => {
		render(
			<SafeSpendingPreview
				accounts={accounts}
				detail="configure"
				onDetail={vi.fn()}
				onTabChange={vi.fn()}
			/>,
		);

		expect(screen.getByRole("dialog")).toBeTruthy();
		expect(observers.summary).toHaveBeenCalledOnce();
		expect(observers.transactions).toHaveBeenCalledWith(accounts);
	});
});

describe("SafeSpendingPreview details link", () => {
	it("opens the Details tab; the card itself is unchanged apart from link text", async () => {
		const user = userEvent.setup();
		const onDetail = vi.fn();
		render(
			<SafeSpendingPreview
				accounts={accounts}
				detail={null}
				onDetail={onDetail}
				onTabChange={vi.fn()}
			/>,
		);

		const action = screen.getByRole("button", { name: "Details" });
		expect(action.textContent).toContain("Details");
		expect(
			screen.queryByRole("button", { name: /transactions this period/i }),
		).toBeNull();
		await user.click(action);
		expect(onDetail).toHaveBeenCalledWith("details");
	});
});
