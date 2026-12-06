import { cleanup, render, screen } from "@testing-library/react";
import type { AnchorHTMLAttributes, PropsWithChildren } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { financialModelFixture } from "@/mocks/financialModel.ts";
import {
	independenceConfig,
	independenceItem,
} from "@/mocks/financialIndependence.ts";
import { evaluationFixture, projectionFixture } from "@/mocks/projection.ts";
import type { Account, Evaluation, Transaction } from "@/domain/model.ts";
import type {
	Projection,
	FinancialIndependenceRanges,
} from "@/domain/result.ts";
import {
	DEFAULT_PROJECTION_YEARS,
	type UseRemoteProjectionOptions,
} from "@/state/useRemoteProjection.ts";
import { Outlook } from "../Outlook.tsx";

type RemoteResult = {
	base: Projection | Error | null;
	range: FinancialIndependenceRanges | null;
	status: "disabled" | "pending" | "error" | "success";
	isPlaceholderData: boolean;
	loading: boolean;
	baseError: string | null;
	retryProjection: () => void;
};

type BalancesResult = {
	data: { accounts: unknown[] } | undefined;
	isError: boolean;
	isRefetchError: boolean;
	error: Error | null;
	refetch: () => void;
};

const state = vi.hoisted(() => ({
	accounts: null as Account[] | null,
	transactions: null as Transaction[] | null,
	transactionAccountCalls: [] as (Account[] | null)[],
	activityInputs: [] as unknown[],
	evalSummary: null as {
		evaluations: {
			financialIndependence: ReturnType<typeof independenceConfig>[];
			netWorthThreshold: never[];
			accountBalance: never[];
			transactionFulfillment: never[];
			cycleFulfillment: never[];
		};
	} | null,
	pins: null as string[] | null,
	remote: null as RemoteResult | null,
	calls: [] as UseRemoteProjectionOptions[],
	pinToggles: [] as string[],
	balances: null as BalancesResult | null,
	balanceCalls: 0,
	balanceRetries: 0,
	retries: 0,
	readOnly: false,
	sourceSearch: null as unknown,
}));

vi.mock("@tanstack/react-router", () => ({
	Link: ({
		to,
		search,
		children,
		...props
	}: PropsWithChildren<AnchorHTMLAttributes<HTMLAnchorElement>> & {
		to: string;
		search: unknown;
	}) => {
		state.sourceSearch = search;
		return (
			<a href={to} {...props}>
				{children}
			</a>
		);
	},
}));

vi.mock("@/state/useRemoteProjection.ts", async (importOriginal) => {
	const actual =
		await importOriginal<typeof import("@/state/useRemoteProjection.ts")>();
	return {
		...actual,
		useRemoteProjection: (options: UseRemoteProjectionOptions) => {
			state.calls.push(options);
			return state.remote;
		},
	};
});

vi.mock("@/state/savedState.ts", () => ({
	useSavedAccountsQuery: () => {
		state.balanceCalls++;
		if (!state.balances) throw new Error("Missing balance fixture");
		return { query: state.balances, accounts: state.accounts };
	},
	useSavedTransactionsForAccounts: (accounts: Account[] | null) => {
		state.transactionAccountCalls.push(accounts);
		return state.transactions;
	},
	useSavedSchedules: () => [],
}));

vi.mock("@/state/pinnedEvaluations.ts", () => ({
	usePinnedEvaluations: () => ({
		ids: state.pins,
		loading: false,
		toggle: async (id: string) => {
			state.pinToggles.push(id);
			return true;
		},
	}),
}));

vi.mock("@/state/workspaceResources.ts", () => ({
	useCheckpoints: () => ({ data: undefined }),
	useServerStatus: () => ({ data: { readOnly: state.readOnly } }),
	useEvaluationSummary: () => ({ data: state.evalSummary }),
}));

vi.mock("@/state/useUserScope.ts", () => ({
	useUserScope: () => ({ status: "ready" }),
	useUserReadOnly: () => state.readOnly,
}));

vi.mock("@/workspace/useWorkspaceOverlayActions.ts", () => ({
	useWorkspaceOverlayActions: () => ({ openEvidence: () => {} }),
}));

vi.mock("@/workspace/useWorkspaceOverlays.ts", () => ({
	useWorkspaceOverlays: () => ({ safeSpendingDetail: null }),
}));

vi.mock("@/state/useSafeSpendingSettings.ts", () => ({
	useSafeSpendingSettings: () => ({
		saved: { savingsTarget: 0 },
		pending: false,
		error: false,
		retry: vi.fn(),
	}),
}));
vi.mock("@/state/useSafeSpendingSummary.ts", () => ({
	useSafeSpendingSummary: () => ({
		data: {},
		isError: false,
		isPending: false,
		refetch: vi.fn(),
	}),
}));
vi.mock("@/state/analyses.ts", () => ({
	useTransferLinks: () => ({ data: { links: [] }, isError: false }),
}));
vi.mock("./safe-spending/useSafeSpendingActivity.ts", () => ({
	useSafeSpendingActivity: (input: unknown) => {
		state.activityInputs.push(input);
		return { count: 1 };
	},
}));
vi.mock("./safe-spending/SafeSpendingBudget.tsx", () => ({
	SafeSpendingBudget: () => "Safe spending budget",
}));

vi.mock("../../components/chart/NetWorthTrendPlot.tsx", () => ({
	NetWorthTrendPlot: () => "Trend plot",
}));

vi.mock("../../components/chart/AccountLinesPlot.tsx", () => ({
	AccountLinesPlot: () => "Account lines",
}));

const checking: Account = financialModelFixture.accounts[0]!;
const transactions = financialModelFixture.transactions;
const evaluations: Evaluation[] = financialModelFixture.evaluations;
const pinned: Evaluation = evaluations[0]!;

function remoteResult(overrides: Partial<RemoteResult> = {}): RemoteResult {
	return {
		base: projectionFixture({
			evaluations: [
				evaluationFixture({ evaluation: pinned }),
				independenceItem(),
			],
		}),
		range: null,
		status: "success",
		isPlaceholderData: false,
		loading: false,
		baseError: null,
		retryProjection: () => {
			state.retries++;
		},
		...overrides,
	};
}

afterEach(cleanup);

beforeEach(() => {
	state.accounts = [checking];
	state.transactions = transactions;
	state.transactionAccountCalls = [];
	state.activityInputs = [];
	state.evalSummary = {
		evaluations: {
			financialIndependence: [independenceConfig()],
			netWorthThreshold: [],
			accountBalance: [],
			transactionFulfillment: [],
			cycleFulfillment: [],
		},
	};
	state.pins = ["financial-independence", pinned.instanceId];
	state.remote = remoteResult();
	state.calls = [];
	state.pinToggles = [];
	state.balances = {
		data: { accounts: [] },
		isError: false,
		isRefetchError: false,
		error: null,
		refetch: () => {
			state.balanceRetries++;
		},
	};
	state.balanceCalls = 0;
	state.balanceRetries = 0;
	state.retries = 0;
	state.readOnly = false;
	state.sourceSearch = null;
});

describe("Outlook projection ownership", () => {
	it("mounts one balance observer and one projection chain for the page", () => {
		render(<Outlook />);

		expect(state.balanceCalls).toBe(1);
		expect(state.transactionAccountCalls).toEqual([[checking]]);
		expect(state.activityInputs.at(-1)).toMatchObject({
			accounts: [checking],
			transactions,
		});
		expect(screen.getByRole("region", { name: "Safe spending" })).toBeTruthy();
		expect(screen.getByText("1 transaction this period")).toBeTruthy();
		expect(state.calls).toEqual([
			{
				enabled: true,
				years: DEFAULT_PROJECTION_YEARS,
				ranges: true,
				rangeEvaluationIds: ["financial-independence"],
			},
		]);
		expect(
			screen.getByRole("region", {
				name: /Net worth over the trailing/,
			}),
		).toBeTruthy();
		expect(
			screen.getByRole("heading", { name: "Pinned evaluations" }),
		).toBeTruthy();
		// Both sections render from the same mapped result.
		expect(screen.getByText(pinned.name)).toBeTruthy();
		expect(screen.getByText("Net worth")).toBeTruthy();
	});

	it("links an empty writable workspace to bank sync without a projection chain", () => {
		state.accounts = [];
		render(<Outlook />);

		expect(screen.getByText("Your workspace is ready")).toBeTruthy();
		const link = screen.getByRole("link", { name: "Connect bank accounts" });
		expect(link.getAttribute("href")).toBe("/sources");
		expect(state.sourceSearch).toEqual({});
		expect(
			screen.queryByRole("button", { name: "Add your first account" }),
		).toBeNull();
		expect(state.calls).toEqual([]);
	});

	it("keeps an empty read-only workspace free of connection actions", () => {
		state.accounts = [];
		state.readOnly = true;
		render(<Outlook />);

		expect(screen.getByText("Your workspace is ready")).toBeTruthy();
		expect(
			screen.queryByRole("link", { name: "Connect bank accounts" }),
		).toBeNull();
		expect(
			screen.queryByRole("button", { name: "Add your first account" }),
		).toBeNull();
		expect(state.calls).toEqual([]);
	});

	it("reports a first-load balance failure and retries the shared query", () => {
		state.accounts = null;
		state.balances = {
			data: undefined,
			isError: true,
			isRefetchError: false,
			error: new Error("Balances unavailable"),
			refetch: () => {
				state.balanceRetries++;
			},
		};
		render(<Outlook />);

		const alert = screen.getByRole("alert", {
			name: "Outlook account balances",
		});
		expect(alert.textContent).toContain("Balances unavailable");
		expect(state.calls).toEqual([]);
		screen.getByRole("button", { name: "Retry" }).click();
		expect(state.balanceRetries).toBe(1);
	});

	it("keeps cached projection content visible on a balance refetch failure", () => {
		state.balances = {
			data: { accounts: [] },
			isError: false,
			isRefetchError: true,
			error: new Error("Refresh failed"),
			refetch: () => {
				state.balanceRetries++;
			},
		};
		render(<Outlook />);

		expect(
			screen.getByRole("alert", { name: "Outlook account balances" }),
		).toBeTruthy();
		expect(
			screen.getByRole("region", { name: /Net worth over the trailing/ }),
		).toBeTruthy();
	});

	it("disables the range when the last financial-independence pin is removed", () => {
		const view = render(<Outlook />);
		expect(state.calls.at(0)?.ranges).toBe(true);

		state.pins = [];
		view.rerender(<Outlook />);

		expect(state.calls).toHaveLength(2);
		expect(state.calls.at(1)).toEqual({
			enabled: true,
			years: DEFAULT_PROJECTION_YEARS,
			ranges: false,
			rangeEvaluationIds: [],
		});
		expect(
			screen.queryByRole("heading", { name: "Pinned evaluations" }),
		).toBeNull();
	});

	it("keeps the range off for pins without a financial-independence evaluation", () => {
		state.pins = [pinned.instanceId];
		render(<Outlook />);

		expect(state.calls).toEqual([
			{
				enabled: true,
				years: DEFAULT_PROJECTION_YEARS,
				ranges: false,
				rangeEvaluationIds: [],
			},
		]);
		expect(screen.getByText(pinned.name)).toBeTruthy();
		expect(screen.queryByText("Financial independence")).toBeNull();
	});

	it("keeps pin controls on the shared result", () => {
		render(<Outlook />);
		screen
			.getByRole("button", {
				name: `Pin ${pinned.name} to Outlook`,
			})
			.click();
		expect(state.pinToggles).toEqual([pinned.instanceId]);
	});

	it("shows disabled pinned evaluations as Paused for every kind", () => {
		const disabledPinned =
			pinned.kind === "netWorthThreshold"
				? { ...pinned, enabled: false }
				: pinned;
		const disabledIndependence = independenceItem(
			undefined,
			{ ...independenceConfig(), enabled: false },
		);
		state.remote = remoteResult({
			base: projectionFixture({
				evaluations: [
					evaluationFixture({ evaluation: disabledPinned }),
					disabledIndependence,
				],
			}),
		});
		state.pins = [pinned.instanceId, "financial-independence"];
		render(<Outlook />);
		const section = screen.getByRole("region", { name: "Pinned evaluations" });
		expect(section.textContent.match(/Paused/g)).toHaveLength(2);
	});

	it("keeps the previous result visible and marked stale while the key changes", () => {
		state.remote = remoteResult({
			status: "success",
			isPlaceholderData: true,
			loading: true,
		});
		const view = render(<Outlook />);

		expect(state.calls).toHaveLength(1);
		expect(
			screen.getByRole("region", { name: /Net worth over the trailing/ }),
		).toBeTruthy();
		expect(screen.getByText(pinned.name)).toBeTruthy();
		expect(document.querySelector('section[aria-busy="true"]')).toBeTruthy();

		state.remote = remoteResult({
			base: new Error("Forester unreachable"),
			status: "error",
			baseError: "Forester unreachable",
		});
		view.rerender(<Outlook />);

		expect(
			screen.getByText(/Could not calculate recent net worth/),
		).toBeTruthy();
		screen.getByRole("button", { name: "Retry" }).click();
		expect(state.retries).toBe(1);
	});
});
