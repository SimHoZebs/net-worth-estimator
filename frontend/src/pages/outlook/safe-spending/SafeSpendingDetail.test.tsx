import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { summaryFixture } from "@/mocks/safeSpendingSummary.ts";
import { defaultSafeSpendingSettings } from "@/mocks/safeSpendingTestBuilders.ts";
import type { SafeSpendingSettingsState } from "@/state/useSafeSpendingSettings.ts";
import { SafeSpendingDetail } from "./SafeSpendingDetail.tsx";
import type { SafeSpendingActivity } from "./safeSpendingActivity.ts";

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
vi.mock("@/state/analyses.ts", () => ({
	useTransferLinks: () => ({
		isError: false,
		isFetching: false,
		refetch: vi.fn(),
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

const activity: SafeSpendingActivity = {
	spending: [],
	cashPayments: [],
	summary: { total: 0, byCard: [] },
	cashPaymentsTotal: 0,
	count: 0,
};

function renderDetail(tab: "details" | "configure") {
	return render(
		<SafeSpendingDetail
			tab={tab}
			onTabChange={vi.fn()}
			onClose={vi.fn()}
			settingsState={settingsState}
			summary={summaryFixture()}
			activity={activity}
			accounts={[]}
			transactions={[]}
			transactionOrder="oldest"
			onTransactionOrderChange={vi.fn()}
		/>,
	);
}

describe("SafeSpendingDetail Details tab", () => {
	it("renders the breakdown above the transaction list on the renamed tab", () => {
		renderDetail("details");
		const breakdown = screen.getByTestId("breakdown");
		const panel = screen.getByTestId("activity-panel");
		expect(
			breakdown.compareDocumentPosition(panel) &
				Node.DOCUMENT_POSITION_FOLLOWING,
		).toBeTruthy();
	});

	it("keeps Configure as a tab", () => {
		renderDetail("configure");
		expect(screen.getByTestId("configure-panel")).toBeTruthy();
		expect(screen.queryByTestId("breakdown")).toBeNull();
		expect(screen.queryByTestId("activity-panel")).toBeNull();
	});
});
