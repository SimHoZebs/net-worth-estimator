import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, expect, it, vi } from "vitest";
import type { TransactionRow } from "../api/generated/model/transactionRow.ts";
import {
	acceptUserScope,
	canonicalApiBaseUrl,
	getUserScope,
	suspendUserScope,
} from "../auth/resourceScope.ts";
import { useCurrentPosition } from "./useCurrentPosition.ts";
import { resetServerQueryCache, serverQueryClient } from "./serverQuery.ts";
import {
	checkpointsOptions,
	schedulesOptions,
	transactionsOptions,
} from "./workspaceResources.ts";

afterEach(() => {
	cleanup();
	suspendUserScope();
	vi.unstubAllGlobals();
	vi.useRealTimers();
	resetServerQueryCache();
});

function wrapper({ children }: { children: ReactNode }) {
	return <QueryClientProvider client={cache}>{children}</QueryClientProvider>;
}
let cache: QueryClient;

function setup() {
	acceptUserScope(
		{
			apiBaseUrl: canonicalApiBaseUrl(""),
			resource: {
				id: `users/${"a".repeat(64)}`,
				permissions: ["user:read"],
			},
			subject: `users/${"a".repeat(64)}`,
		},
		suspendUserScope(),
	)!;
	resetServerQueryCache();
	cache = new QueryClient({
		defaultOptions: { queries: { retry: false, staleTime: 60_000 } },
	});
}

function seedRows(revision = "rows") {
	const client = serverQueryClient();
	client.setQueryData(checkpointsOptions().queryKey, {
		checkpoints: [{ AccountId: "cash", Balance: 100, observedAt: 1767311999 }],
		revision,
	});
	client.setQueryData(schedulesOptions().queryKey, {
		schedules: [],
		revision,
	});
	client.setQueryData(transactionsOptions().queryKey, {
		transactions: [
			{ id: "later-actual", startDate: "2026-01-01" } as TransactionRow,
		],
		revision,
	});
}

const result = {
	asOfDate: "2026-01-01",
	netWorth: 100,
	accounts: [{ accountId: "cash", balance: 100 }],
};

function stubPosition(respond: (url: string, init?: RequestInit) => unknown) {
	const calls: { url: string; init?: RequestInit }[] = [];
	vi.stubGlobal(
		"fetch",
		vi.fn(async (url: unknown, init?: RequestInit) => {
			calls.push({ url: String(url), init });
			const headers = new Headers({ "content-type": "application/json" });
			const resource = getUserScope().resource?.id;
			if (resource) headers.set("Waypoint-Resource", resource);
			const body = await respond(String(url), init);
			return new Response(JSON.stringify(body), { headers });
		}),
	);
	return calls;
}

it("exposes pending then success without any projection request", async () => {
	setup();
	seedRows();
	let finish!: (value: unknown) => void;
	const pending = new Promise<unknown>((resolve) => {
		finish = resolve;
	});
	let calls = 0;
	stubPosition(() => {
		calls += 1;
		return calls === 1 ? pending : { result };
	});
	const hook = renderHook(() => useCurrentPosition(), { wrapper });
	expect(hook.result.current.status).toBe("pending");
	await act(async () => {
		finish({ result });
	});
	await waitFor(() => expect(hook.result.current.status).toBe("success"));
	expect(hook.result.current.data).toEqual(result);
	expect(calls).toBe(1);
});

it("clears previous-input data while the new row revision is pending", async () => {
	setup();
	seedRows("r1");
	let gate = false;
	stubPosition(() => {
		if (!gate) return { result };
		return new Promise(() => {});
	});
	const hook = renderHook(() => useCurrentPosition(), { wrapper });
	await waitFor(() => expect(hook.result.current.status).toBe("success"));
	gate = true;
	seedRows("r2");
	hook.rerender();
	expect(hook.result.current.status).toBe("pending");
	expect(hook.result.current.data).toBeNull();
});

it("exposes errors and retries explicitly", async () => {
	setup();
	seedRows();
	let attempts = 0;
	stubPosition(() => {
		attempts += 1;
		if (attempts === 1)
			return { issues: [{ severity: "error", message: "Invalid history" }] };
		return { result };
	});
	const hook = renderHook(() => useCurrentPosition(), { wrapper });
	await waitFor(() => expect(hook.result.current.status).toBe("error"));
	expect(hook.result.current.error).toBe("Invalid history");
	act(() => hook.result.current.retry());
	await waitFor(() => expect(hook.result.current.status).toBe("success"));
});

it("does not request a disabled position", () => {
	setup();
	const calls: unknown[] = [];
	vi.stubGlobal(
		"fetch",
		vi.fn(async (...args: unknown[]) => {
			calls.push(args);
			throw new Error("unexpected fetch");
		}),
	);
	const hook = renderHook(() => useCurrentPosition({ enabled: false }), {
		wrapper,
	});
	expect(hook.result.current.status).toBe("disabled");
	expect(calls).toHaveLength(0);
});

it("requests today from row caches without observing balances or sending a model", async () => {
	setup();
	vi.useFakeTimers({ toFake: ["Date"] });
	vi.setSystemTime(new Date("2026-11-25T12:00:00Z"));
	seedRows();
	const bodies: unknown[] = [];
	vi.stubGlobal(
		"fetch",
		vi.fn(async (_url: unknown, init?: RequestInit) => {
			bodies.push(JSON.parse(String(init?.body ?? "{}")));
			const headers = new Headers({ "content-type": "application/json" });
			const resource = getUserScope().resource?.id;
			if (resource) headers.set("Waypoint-Resource", resource);
			return new Response(
				JSON.stringify({
					result: {
						asOfDate: "2026-11-25",
						netWorth: 125,
						accounts: [{ accountId: "cash", balance: 125 }],
					},
				}),
				{ headers },
			);
		}),
	);
	const hook = renderHook(() => useCurrentPosition(), { wrapper });
	await waitFor(() => expect(hook.result.current.status).toBe("success"));
	expect(bodies).toEqual([{ asOfDate: "2026-11-25" }]);
	expect(hook.result.current.data).toEqual({
		asOfDate: "2026-11-25",
		netWorth: 125,
		accounts: [{ accountId: "cash", balance: 125 }],
	});
	expect(
		serverQueryClient()
			.getQueryCache()
			.getAll()
			.some((query) => query.queryKey[2] === "balances"),
	).toBe(false);
});

it("separates identical rows by resource identity", async () => {
	setup();
	const seen: string[] = [];
	vi.stubGlobal(
		"fetch",
		vi.fn(async () => {
			seen.push(getUserScope().resource?.id ?? "");
			const headers = new Headers({ "content-type": "application/json" });
			const resource = getUserScope().resource?.id;
			if (resource) headers.set("Waypoint-Resource", resource);
			return new Response(JSON.stringify({ result }), { headers });
		}),
	);
	const selectScope = (id: string) =>
		acceptUserScope(
			{
				apiBaseUrl: canonicalApiBaseUrl(""),
				subject: null,
				resource: {
					id,
					permissions: ["user:read", "user:project"],
				},
			},
			suspendUserScope(),
		);
	selectScope("users/one");
	seedRows();
	const hook = renderHook(() => useCurrentPosition(), { wrapper });
	await waitFor(() => expect(hook.result.current.status).toBe("success"));
	selectScope("users/two");
	seedRows();
	hook.rerender();
	expect(hook.result.current.data).toBeNull();
	await waitFor(() => expect(hook.result.current.status).toBe("success"));
	expect(seen).toEqual(["users/one", "users/two"]);
});
