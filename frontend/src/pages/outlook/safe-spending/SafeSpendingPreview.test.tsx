import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { financialModelFixture } from "@/mocks/financialModel.ts";
import { defaultSafeSpendingSettings } from "@/mocks/safeSpendingTestBuilders.ts";
import { summaryFixture } from "@/mocks/safeSpendingSummary.ts";
import { spendingReviewFixture } from "@/mocks/spendingReview.ts";
import { SafeSpendingPreview } from "./SafeSpendingPreview.tsx";
import type { ReactNode } from "react";

const observers = vi.hoisted(() => ({
	summary: vi.fn(),
	settings: vi.fn(),
	transactions: vi.fn(),
	schedules: vi.fn(),
	scheduleTransactions: vi.fn(),
	review: vi.fn(),
}));

vi.mock("@/state/useSafeSpendingSummary.ts", () => ({
	useSafeSpendingSummary: observers.summary,
}));
vi.mock("@/state/useSafeSpendingSettings.ts", () => ({
	useSafeSpendingSettings: observers.settings,
}));
vi.mock("@/state/useSpendingReview.ts", () => ({
	useSpendingReview: observers.review,
}));
vi.mock("@/state/savedState.ts", () => ({
	useSavedTransactionsForAccounts: observers.transactions,
	useSavedSchedules: observers.schedules,
	useSavedScheduleTransactions: observers.scheduleTransactions,
}));
vi.mock("./SafeSpendingBudget.tsx", () => ({
	SafeSpendingBudget: () => null,
}));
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
		isFetching: false,
		refetch: vi.fn(),
	});
	observers.settings.mockReset().mockReturnValue({
		saved: settings,
		pending: false,
		error: false,
		mutating: false,
		updateSettings: vi.fn(),
		retry: vi.fn(),
	});
	observers.transactions.mockReset().mockReturnValue(transactions);
	observers.schedules.mockReset().mockReturnValue([]);
	observers.scheduleTransactions.mockReset().mockReturnValue([]);
	observers.review.mockReset().mockReturnValue({
		data: spendingReviewFixture(),
		isError: false,
		isFetching: false,
		refetch: vi.fn(),
	});
});

describe("SafeSpendingPreview", () => {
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
		expect(observers.review).toHaveBeenCalledWith({ enabled: true });
	});

	it("gates the review read to the open sheet", () => {
		render(
			<SafeSpendingPreview
				accounts={accounts}
				detail={null}
				onDetail={vi.fn()}
				onTabChange={vi.fn()}
			/>,
		);
		expect(observers.review).toHaveBeenCalledWith({ enabled: false });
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
