import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { summaryFixture } from "@/mocks/safeSpendingSummary.ts";
import {
	spendingActivity,
	spendingReviewFixture,
} from "@/mocks/spendingReview.ts";
import { defaultSafeSpendingSettings } from "@/mocks/safeSpendingTestBuilders.ts";
import type { SafeSpendingSettingsState } from "@/state/useSafeSpendingSettings.ts";
import { SafeSpendingDetail } from "./SafeSpendingDetail.tsx";
import type { SafeSpendingDetailTab } from "./safeSpendingDetailModel.ts";

vi.mock("@/state/useUserScope.ts", () => ({
	useUserReadOnly: () => false,
	useUserScope: () => ({
		status: "pending",
		key: "pending",
		apiBaseUrl: "",
		resource: null,
		subject: null,
	}),
}));
vi.mock("@/state/savedState.ts", () => ({
	useSavedSchedules: () => [],
	useSavedScheduleTransactions: () => [],
}));
vi.mock("./SafeSpendingDetailShell.tsx", () => ({
	SafeSpendingDetailShell: ({ children }: { children: React.ReactNode }) => (
		<div data-testid="shell">{children}</div>
	),
}));
vi.mock("./SafeSpendingBreakdown.tsx", () => ({
	SafeSpendingBreakdown: () => <div data-testid="breakdown" />,
}));
vi.mock("./SafeSpendingActivityPanel.tsx", () => ({
	SafeSpendingActivityPanel: () => <div data-testid="activity-panel" />,
}));
vi.mock("./SafeSpendingSpendingPanel.tsx", () => ({
	SafeSpendingSpendingPanel: () => <div data-testid="spending-panel" />,
}));
vi.mock("./SafeSpendingConfigurePanel.tsx", () => ({
	SafeSpendingConfigurePanel: () => <div data-testid="configure-panel" />,
}));
vi.mock("../../../components/editors/EditorDialog.tsx", () => ({
	DiscardConfirm: () => null,
	useDiscardGuard: () => ({
		requestClose: (close: () => void) => close(),
		confirming: false,
		dismissConfirm: vi.fn(),
		dirty: false,
		busy: false,
	}),
}));
vi.mock("./useSafeSpendingDraft.ts", () => ({
	useSafeSpendingDraft: () => ({
		dirty: false,
		saving: false,
		values: {},
		setValue: vi.fn(),
		save: vi.fn(),
	}),
}));

const settingsState: SafeSpendingSettingsState = {
	...defaultSafeSpendingSettings,
	saved: defaultSafeSpendingSettings,
	pending: false,
	error: false,
	mutating: false,
	updateSettings: vi.fn(),
	retry: vi.fn(),
};

const review = spendingReviewFixture({
	activity: spendingActivity({ count: 7 }),
});

function renderDetail(tab: SafeSpendingDetailTab) {
	return render(
		<SafeSpendingDetail
			tab={tab}
			onTabChange={vi.fn()}
			onClose={vi.fn()}
			settingsState={settingsState}
			summary={summaryFixture()}
			review={review}
			accounts={[]}
			transactions={[]}
			transactionOrder="oldest"
			onTransactionOrderChange={vi.fn()}
		/>,
	);
}

describe("SafeSpendingDetail tabs", () => {
	it("renders the breakdown above the transaction list on the renamed tab", () => {
		renderDetail("details");
		const breakdown = screen.getByTestId("breakdown");
		const panel = screen.getByTestId("activity-panel");
		expect(
			breakdown.compareDocumentPosition(panel) &
				Node.DOCUMENT_POSITION_FOLLOWING,
		).toBeTruthy();
		expect(screen.queryByTestId("spending-panel")).toBeNull();
	});

	it("renders the Spending panel on the spending tab", () => {
		renderDetail("spending");
		expect(screen.getByTestId("spending-panel")).toBeTruthy();
		expect(screen.queryByTestId("breakdown")).toBeNull();
		expect(screen.queryByTestId("activity-panel")).toBeNull();
	});

	it("keeps Configure as a tab", () => {
		renderDetail("configure");
		expect(screen.getByTestId("configure-panel")).toBeTruthy();
		expect(screen.queryByTestId("breakdown")).toBeNull();
		expect(screen.queryByTestId("activity-panel")).toBeNull();
	});
});
