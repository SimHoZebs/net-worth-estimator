import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook } from "@testing-library/react";
import { createElement, type ReactNode } from "react";
import { describe, expect, it, vi } from "vitest";
import { useWorkspaceActivity } from "./activity.ts";

const mocks = vi.hoisted(() => ({
	statuses: [] as Array<{ type: string; state: string }>,
}));

vi.mock("./analyses.ts", () => ({
	useAnalyses: () => ({ data: { analyses: mocks.statuses } }),
}));
vi.mock("./useUserScope.ts", () => ({
	useUserScope: () => ({ key: "user-a", status: "ready" }),
}));

function harness() {
	const client = new QueryClient();
	const wrapper = ({ children }: { children: ReactNode }) =>
		createElement(QueryClientProvider, { client }, children);
	return { client, wrapper };
}

function hold(client: QueryClient, queryKey: readonly unknown[]) {
	let finish!: () => void;
	void client.fetchQuery({
		queryKey,
		queryFn: () =>
			new Promise<string>((resolve) => {
				finish = () => resolve("done");
			}),
	});
	return () => finish();
}

describe("useWorkspaceActivity", () => {
	it("is idle when no Analysis or projection work is in flight", () => {
		mocks.statuses = [{ type: "bnpl", state: "succeeded" }];
		const { wrapper } = harness();
		const { result } = renderHook(() => useWorkspaceActivity(), { wrapper });
		expect(result.current.running).toBe(false);
		expect(result.current.activeAnalyses).toBe(0);
	});

	it("counts queued work but spins only for running Analysis", () => {
		mocks.statuses = [{ type: "transfer", state: "queued" }];
		const { wrapper } = harness();
		const { result } = renderHook(() => useWorkspaceActivity(), { wrapper });
		expect(result.current.activeAnalyses).toBe(1);
		expect(result.current.running).toBe(false);
	});

	it("counts queued and running Analysis types", () => {
		mocks.statuses = [
			{ type: "bnpl", state: "running" },
			{ type: "transfer", state: "queued" },
			{ type: "recurring", state: "failed" },
		];
		const { wrapper } = harness();
		const { result } = renderHook(() => useWorkspaceActivity(), { wrapper });
		expect(result.current.activeAnalyses).toBe(2);
		expect(result.current.running).toBe(true);
	});

	it("reads in-flight projections for the current user without starting one", async () => {
		mocks.statuses = [];
		const { client, wrapper } = harness();
		const { result } = renderHook(() => useWorkspaceActivity(), { wrapper });
		expect(client.getQueryCache().getAll()).toHaveLength(0);

		let finishOther!: () => void;
		let finishOwn!: () => void;
		await act(async () => {
			finishOther = hold(client, ["deterministic-projection", "user-b", "m"]);
		});
		expect(result.current.projectionRunning).toBe(false);

		await act(async () => {
			finishOwn = hold(client, ["deterministic-projection", "user-a", "m"]);
		});
		expect(result.current.projectionRunning).toBe(true);
		expect(result.current.running).toBe(true);

		await act(async () => {
			finishOwn();
			finishOther();
		});
		expect(result.current.projectionRunning).toBe(false);
		expect(result.current.running).toBe(false);
	});

	it("reports range calculation in flight", async () => {
		mocks.statuses = [];
		const { client, wrapper } = harness();
		const { result } = renderHook(() => useWorkspaceActivity(), { wrapper });
		let finish!: () => void;
		await act(async () => {
			finish = hold(client, ["stochastic-projection", "user-a", "m", 20]);
		});
		expect(result.current.rangesRunning).toBe(true);
		await act(async () => finish());
		expect(result.current.rangesRunning).toBe(false);
	});
});
