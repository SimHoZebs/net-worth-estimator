import { fireEvent, render, screen } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { Account } from "../../domain/model.ts";
import { financialModelFixture } from "../../mocks/financialModel.ts";
import { AccountDetailPage, AccountDetailView } from "./AccountDetailPage.tsx";

const {
	accountEditMock,
	projectionMock,
	schedulesMock,
	readOnlyMock,
	savedRows,
	navigateMock,
	focusSearchMock,
	transactionsRenderMock,
	openEditorMock,
} = vi.hoisted(() => ({
	accountEditMock: vi.fn(),
	projectionMock: vi.fn(),
	schedulesMock: vi.fn(),
	readOnlyMock: vi.fn(),
	savedRows: {
		accounts: vi.fn(),
		transactions: vi.fn(),
		scheduleTransactions: vi.fn(),
		startDate: vi.fn(),
	},
	navigateMock: vi.fn(),
	focusSearchMock: vi.fn(),
	transactionsRenderMock: vi.fn(),
	openEditorMock: vi.fn(),
}));

vi.mock("@tanstack/react-router", () => ({
	Link: ({
		children,
		to,
		...props
	}: {
		children: ReactNode;
		to: string;
		[key: string]: unknown;
	}) => (
		<a href={to} {...props}>
			{children}
		</a>
	),
	useRouter: () => ({ navigate: navigateMock }),
}));
vi.mock("../../components/activity/useAccountEdit.ts", () => ({
	useAccountEdit: accountEditMock,
}));
vi.mock("../../state/useRemoteProjection.ts", () => ({
	DEFAULT_PROJECTION_YEARS: 10,
	useRemoteProjection: projectionMock,
}));
vi.mock("../../state/workspaceResources.ts", () => ({
	useSchedules: schedulesMock,
}));
vi.mock("../../state/cardKindSuggestion.ts", () => ({
	useCardKindSuggestion: () => ({
		finding: null,
		dismissing: false,
		dismiss: vi.fn(),
	}),
}));
vi.mock("../../state/useUserScope.ts", () => ({
	useUserReadOnly: readOnlyMock,
}));
vi.mock("../../state/savedState.ts", () => ({
	useSavedAccounts: savedRows.accounts,
	useSavedTransactions: savedRows.transactions,
	useSavedScheduleTransactions: savedRows.scheduleTransactions,
	useSavedStartDate: savedRows.startDate,
}));
vi.mock("../../workspace/useWorkspaceOverlayActions.ts", () => ({
	useWorkspaceOverlayActions: () => ({ openEditor: openEditorMock }),
}));
vi.mock("../../components/activity/AccountDetails.tsx", () => ({
	AccountDetails: () => <div>Account settings</div>,
}));
vi.mock("../../components/activity/CardStatementsList.tsx", () => ({
	CardStatementsList: ({ accountId }: { accountId: string }) => (
		<div>Account statements for {accountId}</div>
	),
}));
vi.mock("../../components/activity/LoanDetails.tsx", () => ({
	LoanDetails: () => <div>Loan settings</div>,
}));
vi.mock("../../components/activity/CardKindSuggestion.tsx", () => ({
	CardKindSuggestion: () => null,
	focusAccountKindPicker: vi.fn(),
}));
vi.mock("../../components/activity/RecurringRules.tsx", () => ({
	RecurringRules: () => <div>Recurring rules</div>,
}));
vi.mock("../../components/activity/Transactions.tsx", () => ({
	Transactions: ({
		occurrences,
		onSourceChange,
		canRequestProjection,
		projected,
	}: {
		occurrences: { name: string }[];
		onSourceChange?: (source: string) => void;
		canRequestProjection?: boolean;
		projected?: { loading: boolean; error: string | null; requested: boolean };
	}) => {
		transactionsRenderMock({ canRequestProjection, projected });
		return (
			<section aria-label="Account transactions">
				<ul>
					{occurrences.map((occurrence) => (
						<li key={occurrence.name}>{occurrence.name}</li>
					))}
				</ul>
				{canRequestProjection && (
					<button type="button" onClick={() => onSourceChange?.("projected")}>
						Request projection
					</button>
				)}
				{projected?.loading && <p role="status">Loading projected activity…</p>}
				{projected?.error && <p role="alert">{projected.error}</p>}
			</section>
		);
	},
}));
vi.mock("./AccountDeleteSection.tsx", () => ({
	AccountDeleteSection: ({ onDeleted }: { onDeleted: () => void }) => (
		<button type="button" onClick={onDeleted}>
			Delete account fixture
		</button>
	),
}));
vi.mock("./accountSearchFocus.ts", () => ({
	focusAccountSearchOnNextMount: focusSearchMock,
}));

function editStub(account: Account) {
	return {
		draft: {
			name: account.name,
			balance: String(account.balance),
			kind: account.kind,
			enabled: account.enabled,
			displayBasis: account.displayBasis ?? "available",
			minBalance: String(account.minBalance),
			maxBalance: account.maxBalance === null ? "" : String(account.maxBalance),
			noCeiling: account.maxBalance === null,
			minimumFixed: "",
			minimumPercent: "",
			dueDay: "",
			statementClosingDay:
				account.statementClosingDay == null
					? ""
					: String(account.statementClosingDay),
		},
		formId: "account-form",
		activeField: null,
		update: vi.fn(),
		submit: vi.fn(),
		reset: vi.fn(),
		clearTerms: vi.fn(),
		error: null,
		saving: false,
		dirty: false,
		confirmCancel: false,
		setConfirmCancel: vi.fn(),
		observedAt: null,
		setObservedAt: vi.fn(),
		balanceAtTime: undefined,
		balanceAtTimeQuery: {
			isFetching: false,
			isPending: false,
			isError: false,
			refetch: vi.fn(),
		},
		saveBlocked: false,
	};
}

const baseAccount = financialModelFixture.accounts.find(
	(account) => account.id === "checking",
)!;
const transaction = financialModelFixture.transactions.find(
	(row) =>
		row.kind === "transaction" &&
		row.startDate <= financialModelFixture.startDate &&
		(row.fromId === baseAccount.id || row.toId === baseAccount.id),
)!;

function setAccount(account: Account) {
	savedRows.accounts.mockReturnValue([account]);
	accountEditMock.mockImplementation((current: Account) => editStub(current));
}

function renderView(account: Account) {
	setAccount(account);
	return render(
		<AccountDetailView
			accountId={account.id}
			onClose={vi.fn()}
			onEdit={vi.fn()}
		/>,
	);
}

beforeEach(() => {
	accountEditMock.mockReset();
	projectionMock.mockReset();
	schedulesMock.mockReset();
	readOnlyMock.mockReset();
	navigateMock.mockReset();
	focusSearchMock.mockReset();
	transactionsRenderMock.mockReset();
	openEditorMock.mockReset();
	savedRows.accounts.mockReset();
	savedRows.transactions.mockReset();
	savedRows.scheduleTransactions.mockReset();
	savedRows.startDate.mockReset();
	savedRows.accounts.mockReturnValue([baseAccount]);
	savedRows.transactions.mockReturnValue([transaction]);
	savedRows.scheduleTransactions.mockReturnValue([]);
	savedRows.startDate.mockReturnValue(financialModelFixture.startDate);
	readOnlyMock.mockReturnValue(false);
	accountEditMock.mockImplementation((account: Account) => editStub(account));
	projectionMock.mockReturnValue({
		base: null,
		loading: false,
		baseError: null,
		retryProjection: vi.fn(),
	});
	schedulesMock.mockReturnValue({
		data: { schedules: [] },
		isPending: false,
		isError: false,
		refetch: vi.fn(),
	});
});

describe("account detail data ownership", () => {
	it.each(["accounts", "transactions", "startDate"] as const)(
		"waits for %s before rendering the detail",
		(source) => {
			savedRows[source].mockReturnValue(null);
			render(<AccountDetailPage accountId={baseAccount.id} />);
			expect(screen.getByRole("status").textContent).toBe("Loading accounts…");
			expect(savedRows.accounts).toHaveBeenCalledTimes(1);
			const detailSubscriptions = source === "accounts" ? 0 : 1;
			expect(savedRows.transactions).toHaveBeenCalledTimes(detailSubscriptions);
			expect(savedRows.startDate).toHaveBeenCalledTimes(detailSubscriptions);
		},
	);

	it("shows not found for a missing or archived ID and navigates back", () => {
		const { unmount } = render(<AccountDetailPage accountId="missing" />);
		expect(
			screen.getByRole("heading", { name: "Account not found" }),
		).toBeTruthy();
		fireEvent.click(screen.getByRole("button", { name: "Back to accounts" }));
		expect(navigateMock).toHaveBeenCalledWith({ to: "/accounts" });
		unmount();
		savedRows.accounts.mockReturnValue([
			{ ...baseAccount, id: "old", archived: true },
		]);
		render(<AccountDetailPage accountId="old" />);
		expect(
			screen.getByRole("heading", { name: "Account not found" }),
		).toBeTruthy();
	});

	it("remounts on account navigation so a dirty draft does not carry over", () => {
		const first = { ...baseAccount, id: "checking", name: "First" };
		const second = { ...baseAccount, id: "savings", name: "Second" };
		savedRows.accounts.mockReturnValue([first, second]);
		const firstEdit = editStub(first);
		firstEdit.draft.name = "Unsaved first";
		accountEditMock.mockReturnValueOnce(firstEdit);
		accountEditMock.mockReturnValueOnce(editStub(second));
		const { rerender } = render(<AccountDetailPage accountId="checking" />);
		expect(
			(screen.getByLabelText("Account name") as HTMLInputElement).value,
		).toBe("Unsaved first");
		rerender(<AccountDetailPage accountId="savings" />);
		expect(
			(screen.getByLabelText("Account name") as HTMLInputElement).value,
		).toBe("Second");
		expect(accountEditMock).toHaveBeenCalledTimes(2);
	});
});

describe("account detail behavior", () => {
	it.each(["available", "posted"] as const)(
		"styles both recorded balances identically with %s basis",
		(displayBasis) => {
			const account: Account = {
				...baseAccount,
				name: "Amazon Credit Card",
				kind: "credit_card",
				balance: -276,
				observedBalance: -276,
				availableBalance: 0,
				displayBasis,
				readOnly: true,
			};
			const { container } = renderView(account);
			const labels = Array.from(container.querySelectorAll("dt"));
			expect(labels.map((label) => label.textContent)).toEqual([
				"Available balance",
				"Posted balance",
			]);
			const available = labels[0]!.nextElementSibling!;
			const posted = labels[1]!.nextElementSibling!;
			expect(available.textContent).toBe("$0.00");
			expect(posted.textContent).toBe("-$276.00");
			expect(available.className).toBe(posted.className);
			expect(available.className).toContain(
				"text-lg font-semibold tabular-nums text-foreground",
			);
		},
	);

	it("renders a manual posted balance and transactions without adjustment UI", () => {
		const account: Account = {
			...baseAccount,
			balance: 1250,
			observedBalance: 1250,
			availableBalance: null,
			readOnly: false,
		};
		const { container } = renderView(account);
		expect(
			(screen.getByLabelText("Balance (USD)") as HTMLInputElement).value,
		).toBe("1250");
		expect(screen.getByText(transaction.name)).toBeTruthy();
		expect(
			screen.queryByRole("region", { name: "Balance history" }),
		).toBeNull();
		expect(container.textContent).not.toMatch(
			/adjustment|previous balance|balance history|manual entry|synced balance check/i,
		);
		expect(accountEditMock).toHaveBeenCalledWith(account, false, false);
	});

	it("renders a synced posted balance without adjustment or source labels", () => {
		const account: Account = {
			...baseAccount,
			balance: 980,
			observedBalance: 980,
			observedAt: 1773133200,
			availableBalance: null,
			displayBasis: "posted",
			readOnly: true,
			source: "Synced balance check",
			institution: "Fixture Bank",
		};
		const { container } = renderView(account);
		expect(screen.getByText("Posted balance")).toBeTruthy();
		expect(screen.queryByLabelText("Balance (USD)")).toBeNull();
		expect(
			screen.queryByRole("region", { name: "Balance history" }),
		).toBeNull();
		expect(container.textContent).not.toMatch(
			/adjustment|previous balance|balance history|manual entry|synced balance check|bank balance/i,
		);
		expect(accountEditMock).toHaveBeenCalledWith(account, true, true);
	});

	it("locks editing in a read-only workspace", () => {
		readOnlyMock.mockReturnValue(true);
		const account: Account = {
			...baseAccount,
			balance: 100,
			observedBalance: 100,
			availableBalance: null,
			readOnly: false,
		};
		renderView(account);
		expect(
			(screen.getByLabelText("Account name") as HTMLInputElement).readOnly,
		).toBe(true);
		expect(
			(screen.getByLabelText("Balance (USD)") as HTMLInputElement).readOnly,
		).toBe(true);
		expect(accountEditMock).toHaveBeenCalledWith(account, true, false);
	});

	it("renders all four tabs for an eligible card", () => {
		const account: Account = {
			...baseAccount,
			kind: "credit_card",
			balance: -125,
			observedBalance: -125,
			availableBalance: null,
		};
		renderView(account);
		expect(screen.getByText(transaction.name)).toBeTruthy();
		fireEvent.click(screen.getByRole("tab", { name: /Recurring/ }));
		expect(screen.getByText("Recurring rules")).toBeTruthy();
		fireEvent.click(screen.getByRole("tab", { name: "Statements" }));
		expect(
			screen.getByText(`Account statements for ${account.id}`),
		).toBeTruthy();
		fireEvent.click(screen.getByRole("tab", { name: "Details" }));
		expect(screen.getByText("Account settings")).toBeTruthy();
	});

	it("requests the projection only after projected activity is asked for", () => {
		const account: Account = {
			...baseAccount,
			balance: 100,
			observedBalance: 100,
			availableBalance: null,
		};
		savedRows.transactions.mockReturnValue([
			{ ...transaction, startDate: "2099-01-01" },
		]);
		renderView(account);
		expect(projectionMock.mock.lastCall?.[0]).toMatchObject({ enabled: false });
		expect(transactionsRenderMock.mock.lastCall?.[0]).toMatchObject({
			projected: { requested: false, loading: false, error: null },
		});
		fireEvent.click(screen.getByRole("button", { name: "Request projection" }));
		expect(projectionMock.mock.lastCall?.[0]).toMatchObject({ enabled: true });
		expect(transactionsRenderMock.mock.lastCall?.[0]).toMatchObject({
			projected: { requested: true, loading: false, error: null },
		});
		expect(projectionMock).toHaveBeenCalledTimes(2);
	});

	it("returns to the accounts list after a successful deletion", () => {
		render(<AccountDetailPage accountId={baseAccount.id} />);
		fireEvent.click(screen.getByRole("tab", { name: "Details" }));
		fireEvent.click(
			screen.getByRole("button", { name: "Delete account fixture" }),
		);
		expect(focusSearchMock).toHaveBeenCalledOnce();
		expect(navigateMock).toHaveBeenCalledWith({ to: "/accounts" });
	});
});
