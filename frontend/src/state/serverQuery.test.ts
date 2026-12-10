import { afterEach, describe, expect, it, vi } from "vitest";
import {
	acceptUserScope,
	canonicalApiBaseUrl,
	suspendUserScope,
} from "../auth/resourceScope.ts";
import {
	clearResourceQueryCache,
	cancelResourceQueries,
	deterministicQueryKey,
	resetServerQueryCache,
	serverQueryClient,
	sessionQueryKey,
	stochasticQueryKey,
	currentPositionQueryKey,
	financialQueryFilter,
} from "./serverQuery.ts";

function owner(id: string) {
	acceptUserScope(
		{
			apiBaseUrl: "https://plan.example",
			resource: {
				id,
				permissions: ["user:read", "user:project"],
			},
			subject: id,
		},
		suspendUserScope(),
	);
}

afterEach(() => {
	resetServerQueryCache();
	suspendUserScope();
});

describe("resource-scoped projection cache", () => {
	it("filters calculations by resource without matching session data", () => {
		owner("users/a");
		const keys = [
			deterministicQueryKey("doc", 10),
			deterministicQueryKey("doc", 10, "", "purchases"),
			stochasticQueryKey("doc", 10, 100, 42, 0),
			currentPositionQueryKey("doc", "2026-01-01"),
		];
		const filter = financialQueryFilter(keys[0]![1] as string);
		for (const queryKey of keys)
			expect(filter.predicate({ queryKey })).toBe(true);
		expect(filter.predicate({ queryKey: ["session"] })).toBe(false);
		owner("users/b");
		for (const queryKey of [
			deterministicQueryKey("doc", 10),
			deterministicQueryKey("doc", 10, "", "purchases"),
			stochasticQueryKey("doc", 10, 100, 42, 0),
			currentPositionQueryKey("doc", "2026-01-01"),
		])
			expect(filter.predicate({ queryKey })).toBe(false);
	});
	it("keeps calculations fresh beyond a minute but supports explicit invalidation", async () => {
		owner("users/a");
		const client = serverQueryClient();
		for (const queryKey of [
			deterministicQueryKey("doc", 10),
			deterministicQueryKey("doc", 10, "", "purchases"),
			stochasticQueryKey("doc", 10, 100, 42, 0),
			currentPositionQueryKey("doc", "2026-01-01"),
		]) {
			client.setQueryData(queryKey, "cached", {
				updatedAt: Date.now() - 120_000,
			});
			const queryFn = vi.fn().mockResolvedValue("fresh");
			expect(await client.fetchQuery({ queryKey, queryFn })).toBe("cached");
			expect(queryFn).not.toHaveBeenCalled();
			await client.invalidateQueries({
				queryKey,
				exact: true,
				refetchType: "none",
			});
			expect(await client.fetchQuery({ queryKey, queryFn })).toBe("fresh");
			expect(queryFn).toHaveBeenCalledOnce();
		}
	});
	it("never reuses identical deterministic or stochastic inputs across users", () => {
		owner("users/a");
		const deterministicA = deterministicQueryKey("same-model", 10);
		const stochasticA = stochasticQueryKey("same-model", 10, 100, 42, 0);
		serverQueryClient().setQueryData(deterministicA, "private-a-result");
		serverQueryClient().setQueryData(stochasticA, "private-a-bands");
		owner("users/b");
		const deterministicB = deterministicQueryKey("same-model", 10);
		const stochasticB = stochasticQueryKey("same-model", 10, 100, 42, 0);
		expect(deterministicB).not.toEqual(deterministicA);
		expect(stochasticB).not.toEqual(stochasticA);
		expect(serverQueryClient().getQueryData(deterministicB)).toBeUndefined();
		expect(serverQueryClient().getQueryData(stochasticB)).toBeUndefined();
	});

	it("reuses results after a same-user verification", () => {
		owner("users/a");
		const before = deterministicQueryKey("same-model", 10);
		expect(deterministicQueryKey("same-model", 10)).toEqual(before);
		owner("users/a");
		expect(deterministicQueryKey("same-model", 10)).toEqual(before);
	});

	it("isolates deterministic cache entries by range", () => {
		owner("users/a");
		const full = deterministicQueryKey("same-model", 10, "..2028-01-31");
		const narrowed = deterministicQueryKey(
			"same-model",
			10,
			"2026-01-31..2026-06-30",
		);
		serverQueryClient().setQueryData(full, "full-result");
		expect(serverQueryClient().getQueryData(narrowed)).toBeUndefined();
		expect(deterministicQueryKey("same-model", 10, "..2028-01-31")).toEqual(
			full,
		);
	});

	it("isolates deterministic and stochastic calculations by evaluation scope", () => {
		owner("users/a");
		const base = deterministicQueryKey("same-model", 10);
		const purchases = deterministicQueryKey("same-model", 10, "", "purchases");
		const baseRange = stochasticQueryKey("same-model", 10, 100, 42, 0);
		const purchaseRange = stochasticQueryKey(
			"same-model",
			10,
			100,
			42,
			0,
			"purchases",
		);
		expect(purchases).not.toEqual(base);
		expect(purchaseRange).not.toEqual(baseRange);
		serverQueryClient().setQueryData(base, "saved-result");
		expect(serverQueryClient().getQueryData(purchases)).toBeUndefined();
		expect(serverQueryClient().getQueryData(purchaseRange)).toBeUndefined();
	});

	it("isolates stochastic calculations by range and projection start date", () => {
		owner("users/a");
		const base = stochasticQueryKey(
			"same-model",
			10,
			100,
			42,
			0,
			"base",
			"..2028-01-31",
			"2026-01-31",
		);
		const nextDay = stochasticQueryKey(
			"same-model",
			10,
			100,
			42,
			0,
			"base",
			"..2028-01-31",
			"2026-02-01",
		);
		const narrowed = stochasticQueryKey(
			"same-model",
			10,
			100,
			42,
			0,
			"base",
			"2026-01-31..2026-06-30",
			"2026-01-31",
		);
		serverQueryClient().setQueryData(base, "yesterday-range");
		expect(nextDay).not.toEqual(base);
		expect(narrowed).not.toEqual(base);
		expect(serverQueryClient().getQueryData(nextDay)).toBeUndefined();
		expect(serverQueryClient().getQueryData(narrowed)).toBeUndefined();
	});

	it("clears user data without retiring identity discovery", async () => {
		owner("users/a");
		const client = serverQueryClient();
		const discovery = sessionQueryKey(canonicalApiBaseUrl(""));
		client.setQueryData(discovery, "session-body");
		client.setQueryData(deterministicQueryKey("doc", 10), "private-result");
		await clearResourceQueryCache();
		expect(
			client.getQueryData(deterministicQueryKey("doc", 10)),
		).toBeUndefined();
		expect(client.getQueryData(discovery)).toBe("session-body");
	});

	it("aborts old fetches, removes data, and ignores late non-cooperative results", async () => {
		owner("users/a");
		const client = serverQueryClient();
		const key = deterministicQueryKey("same-model", 10);
		let signal: AbortSignal | undefined;
		let finish: (value: string) => void = () => {};
		const pending = client
			.fetchQuery({
				queryKey: key,
				queryFn: ({ signal: requestSignal }) => {
					signal = requestSignal;
					return new Promise<string>((resolve) => {
						finish = resolve;
					});
				},
			})
			.catch(() => null);
		await clearResourceQueryCache();
		expect(signal?.aborted).toBe(true);
		expect(client.getQueryCache().getAll()).toHaveLength(0);
		finish("late-private-a-result");
		await pending;
		expect(client.getQueryData(key)).toBeUndefined();
		expect(client.getQueryCache().getAll()).toHaveLength(0);
	});

	it("clears resource queries on a suspend-only publish but keeps discovery", () => {
		owner("users/a");
		const client = serverQueryClient();
		const discovery = sessionQueryKey(canonicalApiBaseUrl(""));
		client.setQueryData(discovery, "session-body");
		client.setQueryData(deterministicQueryKey("doc", 10), "private-result");
		// No boundary clear runs here: the publish subscriber alone must
		// evict resource-owned queries synchronously.
		suspendUserScope();
		expect(
			client.getQueryData(deterministicQueryKey("doc", 10)),
		).toBeUndefined();
		expect(client.getQueryData(discovery)).toBe("session-body");
	});

	it("cancels verification-era work without losing completed same-user results", async () => {
		owner("users/a");
		const client = serverQueryClient();
		const key = deterministicQueryKey("same-model", 10);
		client.setQueryData(key, "completed-result");
		let finish: (value: string) => void = () => {};
		let signal: AbortSignal | undefined;
		const pending = client
			.fetchQuery({
				queryKey: key,
				staleTime: 0,
				queryFn: ({ signal: requestSignal }) => {
					signal = requestSignal;
					return new Promise<string>((resolve) => {
						finish = resolve;
					});
				},
			})
			.catch(() => null);
		await cancelResourceQueries();
		// No scope is republished here: the session boundary's same-owner
		// recheck keeps the ready scope and never publishes, which is what
		// preserves completed results. A publish (suspend or a new owner)
		// is the single owner's cue to clear instead.
		finish("late-result");
		await pending;
		expect(signal?.aborted).toBe(true);
		expect(deterministicQueryKey("same-model", 10)).toEqual(key);
		expect(client.getQueryData(key)).toBe("completed-result");
	});
});
