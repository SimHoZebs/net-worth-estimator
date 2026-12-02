// @vitest-environment jsdom
import { cleanup, renderHook, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, expect, it } from "vitest";
import { acceptTestResource } from "../mocks/resource.ts";
import { stubTestServer } from "../mocks/waypointServer.ts";
import { resetServerQueryCache, serverQueryClient } from "./serverQuery.ts";
import { useScopedRows } from "./useScopedRows.ts";

beforeEach(() => {
	acceptTestResource();
	resetServerQueryCache();
});

afterEach(() => {
	cleanup();
	resetServerQueryCache();
});

it("observes and fetches only the selected resource", async () => {
	const server = stubTestServer();
	server.setRevision("current");
	const hook = renderHook(() =>
		useScopedRows(["transactions", "transactions"]),
	);
	await waitFor(() =>
		expect(hook.result.current.rows.transactions?.revision).toBe("current"),
	);
	const observedKeys = serverQueryClient()
		.getQueryCache()
		.getAll()
		.filter((query) => query.observers.length > 0)
		.map((query) => query.queryKey);
	expect(observedKeys).toHaveLength(1);
	expect(observedKeys[0]?.[2]).toBe("transactions");
	expect(
		server.fetcher.mock.calls.filter(([url]) =>
			String(url).endsWith("/v1/transactions"),
		),
	).toHaveLength(1);
});

it("keeps disabled observations limited to selected resources", () => {
	const hook = renderHook(() =>
		useScopedRows(["status", "balances"], { enabled: false }),
	);
	expect(hook.result.current.active).toBe(false);
	expect(
		serverQueryClient()
			.getQueryCache()
			.getAll()
			.filter((query) => query.observers.length > 0)
			.map((query) => query.queryKey[2]),
	).toEqual(["status", "balances"]);
});

it("keeps derived rows stable across rerenders with inline arguments", () => {
	const hook = renderHook(
		({ kinds }: { kinds: readonly ["transactions", "transactions"] }) =>
			useScopedRows(kinds, { enabled: false }),
		{ initialProps: { kinds: ["transactions", "transactions"] as const } },
	);
	const first = hook.result.current;
	hook.rerender({ kinds: ["transactions", "transactions"] });
	// Live observer wrappers refresh by design; the data-backed derivations
	// below must not.
	expect(hook.result.current.rows).toBe(first.rows);
	expect(hook.result.current.revisions).toBe(first.revisions);
	expect(hook.result.current.revision).toBe(first.revision);
	expect(hook.result.current.fingerprint).toBe(first.fingerprint);
});

it("selects no kinds when the kinds list is empty", async () => {
	const server = stubTestServer();
	server.setRevision("current");
	const hook = renderHook(() => useScopedRows([]));
	await new Promise((resolve) => setTimeout(resolve, 10));
	expect(hook.result.current.rows).toEqual({
		balances: undefined,
		checkpoints: undefined,
		schedules: undefined,
		transactions: undefined,
		evaluations: undefined,
		purchases: undefined,
	});
	expect(hook.result.current.revisions).toEqual([]);
	expect(hook.result.current.selectedKinds).toEqual([]);
	const observedKeys = serverQueryClient().getQueryCache().getAll().length;
	expect(observedKeys).toBe(0);
});
