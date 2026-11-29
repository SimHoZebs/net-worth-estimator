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
