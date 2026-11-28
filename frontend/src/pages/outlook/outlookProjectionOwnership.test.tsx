import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { financialModelFixture } from "@/mocks/financialModel.ts";
import { evaluationFixture, projectionFixture } from "@/mocks/projection.ts";
import type { Account, Evaluation } from "@/domain/model.ts";
import type { Projection, RangeResult } from "@/domain/result.ts";
import {
	DEFAULT_PROJECTION_YEARS,
	type UseRemoteProjectionOptions,
} from "@/state/useRemoteProjection.ts";
import { Outlook } from "../Outlook.tsx";

type RemoteResult = {
	base: Projection | Error | null;
	range: RangeResult | null;
	status: "disabled" | "pending" | "error" | "success";
	isPlaceholderData: boolean;
	loading: boolean;
	baseError: string | null;
	retryProjection: () => void;
};

const state = vi.hoisted(() => ({
	accounts: null as Account[] | null,
	evaluations: null as Evaluation[] | null,
	pins: null as string[] | null,
	remote: null as RemoteResult | null,
	calls: [] as UseRemoteProjectionOptions[],
	pinToggles: [] as string[],
	retries: 0,
	readOnly: false,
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
	useSavedAccounts: () => state.accounts,
	useSavedEvaluations: () => state.evaluations,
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
	useAccountBalances: () => ({
		data: { accounts: [] },
		isError: false,
		isRefetchError: false,
		error: null,
		refetch: () => {},
	}),
	useCheckpoints: () => ({ data: undefined }),
	useServerStatus: () => ({ data: { readOnly: state.readOnly } }),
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

vi.mock("./safe-spending/SafeSpendingPreview.tsx", () => ({
	SafeSpendingPreview: () => "Safe spending",
}));

vi.mock("../../components/chart/NetWorthTrendPlot.tsx", () => ({
	NetWorthTrendPlot: () => "Trend plot",
}));

vi.mock("../../components/chart/AccountLinesPlot.tsx", () => ({
	AccountLinesPlot: () => "Account lines",
}));

const checking: Account = financialModelFixture.accounts[0]!;
const evaluations: Evaluation[] = financialModelFixture.evaluations;
const pinned: Evaluation = evaluations[0]!;

function remoteResult(overrides: Partial<RemoteResult> = {}): RemoteResult {
	return {
		base: projectionFixture({
			evaluations: [evaluationFixture({ evaluation: pinned })],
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
	state.evaluations = evaluations;
	state.pins = [pinned.id];
	state.remote = remoteResult();
	state.calls = [];
	state.pinToggles = [];
	state.retries = 0;
	state.readOnly = false;
});

describe("Outlook projection ownership", () => {
	it("mounts one projection chain for the chart and pinned cards", () => {
		render(<Outlook />);

		expect(state.calls).toEqual([
			{ enabled: true, years: DEFAULT_PROJECTION_YEARS, ranges: true },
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

	it("does not mount a projection chain for an empty workspace", () => {
		state.accounts = [];
		render(<Outlook />);

		expect(screen.getByText("Your workspace is ready")).toBeTruthy();
		expect(state.calls).toEqual([]);
	});

	it("disables ranges when the last matching pin is removed", () => {
		const view = render(<Outlook />);
		expect(state.calls.at(0)?.ranges).toBe(true);

		state.pins = [];
		view.rerender(<Outlook />);

		expect(state.calls).toHaveLength(2);
		expect(state.calls.at(1)).toEqual({
			enabled: true,
			years: DEFAULT_PROJECTION_YEARS,
			ranges: false,
		});
		expect(
			screen.queryByRole("heading", { name: "Pinned evaluations" }),
		).toBeNull();
	});

	it("keeps pin controls on the shared result", () => {
		render(<Outlook />);
		screen
			.getByRole("button", {
				name: `Pin ${pinned.name} to Outlook`,
			})
			.click();
		expect(state.pinToggles).toEqual([pinned.id]);
	});

	it("preserves placeholders, loading and retry from the single result", () => {
		state.remote = remoteResult({
			base: projectionFixture(),
			status: "pending",
			isPlaceholderData: true,
			loading: true,
		});
		const view = render(<Outlook />);

		expect(state.calls).toHaveLength(1);
		expect(
			screen.getByRole("region", { name: /Net worth over the trailing/ }),
		).toBeTruthy();
		expect(document.querySelector('[aria-busy="true"]')).toBeTruthy();
		expect(screen.queryByText(pinned.name)).toBeNull();

		state.remote = remoteResult({
			base: new Error("Forester unreachable"),
			status: "error",
			baseError: "Forester unreachable",
		});
		view.rerender(<Outlook />);

		expect(screen.getByText(/Could not calculate forecast/)).toBeTruthy();
		screen.getByRole("button", { name: "Retry forecast" }).click();
		expect(state.retries).toBe(1);
	});
});
