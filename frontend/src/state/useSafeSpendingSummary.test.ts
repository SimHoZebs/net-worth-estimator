import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderHook, waitFor } from "@testing-library/react";
import { acceptTestResource } from "@/mocks/resource.ts";
import { ok } from "@/mocks/fetch.ts";
import { stubTestServer } from "@/mocks/waypointServer.ts";
import { summaryFixture } from "@/mocks/safeSpendingSummary.ts";
import { resetServerQueryCache, serverQueryClient } from "./serverQuery.ts";
import {
	safeSpendingSummaryOptions,
	useSafeSpendingSummary,
} from "./useSafeSpendingSummary.ts";
import { savedRowFingerprint } from "./projectionSource.ts";
import type { TransactionRow } from "@/api/generated/model/transactionRow.ts";
import {
	balancesQueryKey,
	refreshAccounts,
	refreshTransactions,
	userResourceKey,
} from "./workspaceResources.ts";
import {
	safeSpendingSettingsKey,
	defaultSafeSpendingSettings,
	updateSettingsForScope,
} from "./useSafeSpendingSettings.ts";

/** Shared saved-row identity for the seeded empty rows at one revision. */
function summaryModelKey(revision: string) {
	return savedRowFingerprint(
		{
			balances: { revision, content: [] },
			schedules: { revision, content: [] },
			transactions: { revision, content: [] },
		},
		{ includeEvaluations: true, skipMissingContent: true },
	);
}

beforeEach(() => {
	acceptTestResource();
	resetServerQueryCache();
});
afterEach(() => vi.unstubAllGlobals());

describe("safe spending summary query", () => {
	it("uses the scoped no-store transport with no as-of override", async () => {
		const server = stubTestServer();
		const body = { revision: "synthetic", cash: { spare: 200 } };
		const fetcher = vi.fn(async () => server.ok(body));
		vi.stubGlobal("fetch", fetcher);
		const cache = serverQueryClient();
		expect(
			await cache.fetchQuery(
				safeSpendingSummaryOptions("synthetic", defaultSafeSpendingSettings()),
			),
		).toEqual(body);
		expect(fetcher).toHaveBeenCalledWith(
			"/v1/safe-spending-summary",
			expect.objectContaining({
				cache: "no-store",
				signal: expect.any(AbortSignal),
			}),
		);
	});

	it("keeps cached summary data while the summary refetches", async () => {
		const revision = "synthetic";
		const options = safeSpendingSummaryOptions(
			summaryModelKey(revision),
			defaultSafeSpendingSettings(),
		);
		const cache = serverQueryClient();
		cache.setQueryData(balancesQueryKey(), {
			accounts: [],
			asOf: "2026-11-17",
			revision,
		});
		cache.setQueryData([...userResourceKey("transactions"), ""], {
			transactions: [],
			revision,
		});
		cache.setQueryData([...userResourceKey("rules"), ""], {
			schedules: [],
			revision,
		});
		cache.setQueryData(options.queryKey, summaryFixture());
		const server = stubTestServer();
		const deferred = { resolve: null as ((value: Response) => void) | null };
		const fetcher = vi.fn(
			() =>
				new Promise<Response>((resolve) => {
					deferred.resolve = resolve;
				}),
		);
		vi.stubGlobal("fetch", fetcher);
		const rendered = renderHook(() => useSafeSpendingSummary());
		expect(rendered.result.current.data).toEqual(summaryFixture());
		expect(rendered.result.current.isPending).toBe(false);
		const refetch = rendered.result.current.refetch();
		await waitFor(() =>
			expect(cache.isFetching({ queryKey: options.queryKey })).toBe(1),
		);
		expect(rendered.result.current.data).toEqual(summaryFixture());
		expect(rendered.result.current.isPending).toBe(false);
		deferred.resolve?.(server.ok(summaryFixture()));
		await refetch;
		expect(fetcher).toHaveBeenCalled();
	});

	it("refreshes the current-day summary at UTC midnight", async () => {
		const server = stubTestServer();
		const fetcher = vi.fn(async () => server.ok(summaryFixture()));
		vi.stubGlobal("fetch", fetcher);
		const cache = serverQueryClient();
		const options = safeSpendingSummaryOptions(
			"synthetic",
			defaultSafeSpendingSettings(),
		);
		const updatedAt = Date.parse("2026-11-17T23:59:58Z");
		cache.setQueryData(options.queryKey, summaryFixture(), { updatedAt });
		const now = vi.spyOn(Date, "now").mockReturnValue(updatedAt + 1_000);
		try {
			await cache.fetchQuery(options);
			expect(fetcher).not.toHaveBeenCalled();
			now.mockReturnValue(updatedAt + 2_000);
			await cache.fetchQuery(options);
			expect(fetcher).toHaveBeenCalledTimes(1);
			expect(options.refetchOnWindowFocus).toBe(true);
		} finally {
			now.mockRestore();
		}
	});

	it("separates summaries by model revision and selected settings", () => {
		const current = safeSpendingSummaryOptions(
			"revision-a",
			defaultSafeSpendingSettings(),
		);
		expect(current.queryKey).not.toEqual(
			safeSpendingSummaryOptions("revision-b", defaultSafeSpendingSettings())
				.queryKey,
		);
		serverQueryClient().setQueryData(safeSpendingSettingsKey(), {
			...defaultSafeSpendingSettings(),
			cashAccountIds: ["other-cash"],
		});
		expect(current.queryKey).not.toEqual(
			safeSpendingSummaryOptions("revision-a", {
				...defaultSafeSpendingSettings(),
				cashAccountIds: ["other-cash"],
			}).queryKey,
		);
	});

	it("ignores id-list order when keying the summary", () => {
		const left = safeSpendingSummaryOptions("revision-a", {
			...defaultSafeSpendingSettings(),
			incomeScheduleIds: ["b", "a"],
		});
		const right = safeSpendingSummaryOptions("revision-a", {
			...defaultSafeSpendingSettings(),
			incomeScheduleIds: ["a", "b"],
		});
		expect(left.queryKey).toEqual(right.queryKey);
	});

	it("separates the shared identity by transaction category edits, not row order or renames", () => {
		const identity = (transactions: unknown[]) =>
			savedRowFingerprint(
				{
					balances: { revision: "revision-a", content: [] },
					schedules: { revision: "revision-a", content: [] },
					transactions: { revision: "revision-a", content: transactions },
				},
				{ includeEvaluations: true, skipMissingContent: true },
			);
		const base = identity([
			{ id: "t1", category: "FOOD_AND_DRINK", categorySource: "user" },
		]);
		const recategorized = identity([
			{ id: "t1", category: "TRAVEL", categorySource: "user" },
		]);
		expect(base).not.toEqual(recategorized);
		const reordered = identity([
			{ id: "b" },
			{
				id: "a",
				category: "FOOD_AND_DRINK_GROCERIES",
				categorySource: "user",
			},
		]);
		const reorderedAgain = identity([
			{
				id: "a",
				category: "FOOD_AND_DRINK_GROCERIES",
				categorySource: "user",
			},
			{ id: "b" },
		]);
		expect(reordered).toEqual(reorderedAgain);
		const renamed = identity([
			{
				id: "a",
				name: "renamed",
				category: "FOOD_AND_DRINK_GROCERIES",
				categorySource: "user",
			},
			{ id: "b" },
		]);
		expect(renamed).toEqual(reorderedAgain);
	});

	it.each([refreshAccounts, refreshTransactions])(
		"reloads workspace rows without eagerly invalidating the summary",
		async (refresh) => {
			const summaryCalls = vi.fn();
			const balancesCalls = vi.fn();
			const checkpointsCalls = vi.fn();
			const transactionsCalls = vi.fn();
			const schedulesCalls = vi.fn();
			const fetcher = vi.fn(async (url: unknown) => {
				const path = String(url);
				if (path.endsWith("/v1/safe-spending-summary")) {
					summaryCalls();
					return ok(summaryFixture());
				}
				if (path.includes("/accounts/balances")) {
					balancesCalls();
					return ok({
						accounts: [],
						asOf: "2026-11-17",
						revision: "synthetic",
					});
				}
				if (path.startsWith("/v1/checkpoints")) {
					checkpointsCalls();
					return ok({ checkpoints: [], revision: "synthetic" });
				}
				if (path.startsWith("/v1/schedules")) {
					schedulesCalls();
					return ok({ schedules: [], revision: "synthetic" });
				}
				if (path.startsWith("/v1/transactions/catalog"))
					return ok({ items: [], revision: "synthetic" });
				if (path.startsWith("/v1/transactions")) {
					transactionsCalls();
					return ok({ transactions: [], revision: "synthetic" });
				}
				return ok({});
			});
			vi.stubGlobal("fetch", fetcher);
			const cache = serverQueryClient();
			cache.setQueryData(
				safeSpendingSettingsKey(),
				defaultSafeSpendingSettings(),
			);
			cache.setQueryData(balancesQueryKey(), {
				accounts: [],
				asOf: "2026-11-17",
				revision: "synthetic",
			});
			cache.setQueryData([...userResourceKey("transactions"), ""], {
				transactions: [],
				revision: "synthetic",
			});
			cache.setQueryData([...userResourceKey("rules"), ""], {
				schedules: [],
				revision: "synthetic",
			});
			renderHook(() => useSafeSpendingSummary());
			await waitFor(() => expect(summaryCalls).toHaveBeenCalledTimes(1));
			balancesCalls.mockClear();
			checkpointsCalls.mockClear();
			transactionsCalls.mockClear();
			schedulesCalls.mockClear();
			await refresh();
			await waitFor(() => expect(cache.isFetching()).toBe(0));
			// Same revisions: the row reload completes without touching the
			// summary. A revision change re-keys it for exactly one refetch.
			expect(summaryCalls).toHaveBeenCalledTimes(1);
			// Both helpers fetch the full revision-bearing set, because
			// every model write moves the shared revision and the summary
			// coherence gate compares it across all four lists.
			expect(balancesCalls).toHaveBeenCalledTimes(1);
			expect(transactionsCalls).toHaveBeenCalledTimes(1);
			expect(schedulesCalls).toHaveBeenCalledTimes(1);
			expect(checkpointsCalls).toHaveBeenCalledTimes(1);
			expect(
				cache.getQueryState(
					safeSpendingSummaryOptions(
						summaryModelKey("synthetic"),
						defaultSafeSpendingSettings(),
					).queryKey,
				)?.isInvalidated,
			).not.toBe(true);
		},
	);

	it.each([
		["transaction save", refreshTransactions],
		["account save", refreshAccounts],
	] as const)(
		"refetches the summary exactly once when an %s changes the revision",
		async (_label, refresh) => {
			const summaryCalls = vi.fn();
			const fetcher = vi.fn(async (url: unknown) => {
				const path = String(url);
				if (path.endsWith("/v1/safe-spending-summary")) {
					summaryCalls();
					return ok(summaryFixture());
				}
				if (path.includes("/accounts/balances"))
					return ok({
						accounts: [],
						asOf: "2026-11-17",
						revision: "revision-b",
					});
				if (path.startsWith("/v1/checkpoints"))
					return ok({ checkpoints: [], revision: "revision-b" });
				if (path.startsWith("/v1/schedules"))
					return ok({ schedules: [], revision: "revision-b" });
				if (path.startsWith("/v1/transactions/catalog"))
					return ok({ items: [], revision: "revision-b" });
				if (path.startsWith("/v1/transactions"))
					return ok({ transactions: [], revision: "revision-b" });
				return ok({});
			});
			vi.stubGlobal("fetch", fetcher);
			const cache = serverQueryClient();
			cache.setQueryData(
				safeSpendingSettingsKey(),
				defaultSafeSpendingSettings(),
			);
			cache.setQueryData(balancesQueryKey(), {
				accounts: [],
				asOf: "2026-11-17",
				revision: "revision-a",
			});
			cache.setQueryData([...userResourceKey("transactions"), ""], {
				transactions: [],
				revision: "revision-a",
			});
			cache.setQueryData([...userResourceKey("rules"), ""], {
				schedules: [],
				revision: "revision-a",
			});
			cache.setQueryData([...userResourceKey("checkpoints"), "", "", ""], {
				checkpoints: [],
				revision: "revision-a",
			});
			renderHook(() => useSafeSpendingSummary());
			await waitFor(() => expect(summaryCalls).toHaveBeenCalledTimes(1));
			// The save moves every list to the new revision. Refreshing only
			// part of the set (transactions and schedules for a transaction
			// save, balances and checkpoints for an account save) would
			// leave the other lists on the old revision, the revisions
			// would disagree, and the summary would stay pending. Both
			// refreshes fetch the full set, so the lists agree and the
			// summary refetches exactly once.
			await refresh();
			await waitFor(() => expect(summaryCalls).toHaveBeenCalledTimes(2));
			await waitFor(() => expect(cache.isFetching()).toBe(0));
			expect(summaryCalls).toHaveBeenCalledTimes(2);
			expect(
				cache.getQueryData<{ revision: string }>(balancesQueryKey())?.revision,
			).toBe("revision-b");
			expect(
				cache.getQueryData<{ revision: string }>([
					...userResourceKey("transactions"),
					"",
				])?.revision,
			).toBe("revision-b");
			expect(
				cache.getQueryData<{ revision: string }>([
					...userResourceKey("rules"),
					"",
				])?.revision,
			).toBe("revision-b");
			expect(
				cache.getQueryData<{ revision: string }>([
					...userResourceKey("checkpoints"),
					"",
					"",
					"",
				])?.revision,
			).toBe("revision-b");
		},
	);

	it("does not invalidate workspace rows when the summary revision changes", async () => {
		const server = stubTestServer();
		const summaryFetcher = vi.fn(async (url: unknown) => {
			if (String(url).endsWith("/v1/safe-spending-summary"))
				return server.ok(summaryFixture());
			return server.ok({});
		});
		vi.stubGlobal("fetch", summaryFetcher);
		const cache = serverQueryClient();
		cache.setQueryData(
			safeSpendingSettingsKey(),
			defaultSafeSpendingSettings(),
		);
		const summaryCalls = () =>
			summaryFetcher.mock.calls.filter(([url]) =>
				String(url).endsWith("/v1/safe-spending-summary"),
			).length;
		cache.setQueryData(balancesQueryKey(), {
			accounts: [],
			asOf: "2026-11-17",
			revision: "revision-a",
		});
		cache.setQueryData([...userResourceKey("transactions"), ""], {
			transactions: [],
			revision: "revision-a",
		});
		cache.setQueryData([...userResourceKey("rules"), ""], {
			schedules: [],
			revision: "revision-a",
		});
		renderHook(() => useSafeSpendingSummary());
		await waitFor(() => expect(summaryCalls()).toBe(1));
		const balancesState = () =>
			cache.getQueryState(balancesQueryKey())?.isInvalidated;
		expect(balancesState()).not.toBe(true);
		// A schedule edit moves the row revisions: once the rows agree on the
		// new revision, the summary refetches once for the new key without
		// clearing the rows it was keyed on.
		cache.setQueryData(balancesQueryKey(), {
			accounts: [],
			asOf: "2026-11-17",
			revision: "revision-b",
		});
		cache.setQueryData([...userResourceKey("transactions"), ""], {
			transactions: [],
			revision: "revision-b",
		});
		cache.setQueryData([...userResourceKey("rules"), ""], {
			schedules: [],
			revision: "revision-b",
		});
		await waitFor(() => expect(summaryCalls()).toBe(2));
		expect(balancesState()).not.toBe(true);
		expect(
			cache.getQueryState([...userResourceKey("transactions"), ""])
				?.isInvalidated,
		).not.toBe(true);
	});

	it("refetches the summary exactly once when a transaction category changes", async () => {
		const summaryCalls = vi.fn();
		const fetcher = vi.fn(async (url: unknown) => {
			const path = String(url);
			if (path.endsWith("/v1/safe-spending-summary")) {
				summaryCalls();
				return ok(summaryFixture());
			}
			if (path.includes("/accounts/balances"))
				return ok({ accounts: [], asOf: "2026-11-17", revision: "synthetic" });
			if (path.startsWith("/v1/schedules"))
				return ok({ schedules: [], revision: "synthetic" });
			if (path.startsWith("/v1/transactions"))
				return ok({ transactions: [], revision: "synthetic" });
			return ok({});
		});
		vi.stubGlobal("fetch", fetcher);
		const cache = serverQueryClient();
		cache.setQueryData(
			safeSpendingSettingsKey(),
			defaultSafeSpendingSettings(),
		);
		const row = (category: string | null, name = "x"): TransactionRow => ({
			id: "t1",
			name,
			amount: {
				resolver: "expression",
				config: { expression: "1" },
				inputs: {},
			},
			annualIncreasePercent: 0,
			destinations: null,
			enabled: true,
			endDate: null,
			sourceAccountId: null,
			startDate: "2026-11-15",
			syncOwned: false,
			category: (category ?? undefined) as TransactionRow["category"],
			categorySource: "user",
		});
		cache.setQueryData(balancesQueryKey(), {
			accounts: [],
			asOf: "2026-11-17",
			revision: "synthetic",
		});
		cache.setQueryData([...userResourceKey("transactions"), ""], {
			transactions: [row("FOOD_AND_DRINK")],
			revision: "synthetic",
		});
		cache.setQueryData([...userResourceKey("rules"), ""], {
			schedules: [],
			revision: "synthetic",
		});
		renderHook(() => useSafeSpendingSummary());
		await waitFor(() => expect(summaryCalls).toHaveBeenCalledTimes(1));
		// A re-categorized row keeps the row revision but changes the category
		// segment of the shared identity, so the summary refetches exactly
		// once for the new key.
		cache.setQueryData([...userResourceKey("transactions"), ""], {
			transactions: [row("TRAVEL")],
			revision: "synthetic",
		});
		await waitFor(() => expect(summaryCalls).toHaveBeenCalledTimes(2));
		await new Promise((resolve) => setTimeout(resolve, 50));
		expect(summaryCalls).toHaveBeenCalledTimes(2);
		// An unrelated row edit that changes neither revisions nor categories
		// does not refetch.
		cache.setQueryData([...userResourceKey("transactions"), ""], {
			transactions: [row("TRAVEL", "renamed")],
			revision: "synthetic",
		});
		await new Promise((resolve) => setTimeout(resolve, 50));
		expect(summaryCalls).toHaveBeenCalledTimes(2);
	});

	it("refetches the summary exactly once when settings save", async () => {
		const cache = serverQueryClient();
		cache.setQueryData(
			safeSpendingSettingsKey(),
			defaultSafeSpendingSettings(),
		);
		const summaryCalls = vi.fn();
		const fetcher = vi.fn(async (url: unknown, init?: RequestInit) => {
			const path = String(url);
			if (path.endsWith("/v1/safe-spending-settings")) {
				if ((init?.method ?? "GET") !== "GET") {
					const body = JSON.parse(String(init?.body ?? "{}"));
					return ok({ settings: body });
				}
				return ok({ settings: defaultSafeSpendingSettings() });
			}
			if (path.endsWith("/v1/safe-spending-summary")) {
				summaryCalls();
				return ok(summaryFixture());
			}
			return ok({});
		});
		vi.stubGlobal("fetch", fetcher);
		cache.setQueryData(balancesQueryKey(), {
			accounts: [],
			asOf: "2026-11-17",
			revision: "synthetic",
		});
		cache.setQueryData([...userResourceKey("transactions"), ""], {
			transactions: [],
			revision: "synthetic",
		});
		cache.setQueryData([...userResourceKey("rules"), ""], {
			schedules: [],
			revision: "synthetic",
		});
		renderHook(() => useSafeSpendingSummary());
		await waitFor(() => expect(summaryCalls).toHaveBeenCalledTimes(1));
		// A settings save invalidates the summary once through the settings
		// cache; the summary refetches exactly once for the new key.
		// The settings query needs one real fetch before it accepts writes.
		await waitFor(() =>
			expect(
				serverQueryClient().getQueryState(safeSpendingSettingsKey())?.status,
			).toBe("success"),
		);
		const pending = updateSettingsForScope()({ cardPayoffDay: 29 });
		expect(pending).not.toBeUndefined();
		expect(
			serverQueryClient().getQueryData(safeSpendingSettingsKey()),
		).toMatchObject({ cardPayoffDay: 29 });
		await pending;
		expect(
			serverQueryClient().getQueryData(safeSpendingSettingsKey()),
		).toMatchObject({ cardPayoffDay: 29 });
		await waitFor(() => expect(summaryCalls).toHaveBeenCalledTimes(2));
		await new Promise((resolve) => setTimeout(resolve, 50));
		expect(summaryCalls).toHaveBeenCalledTimes(2);
	});

	it.each([
		["disagreeing revisions", "revision-a", "revision-b", "revision-a"],
		["a null revision", "revision-a", null, "revision-a"],
	] as const)(
		"stays pending without fetching while row revisions are %s",
		async (
			_label,
			balancesRevision,
			transactionsRevision,
			schedulesRevision,
		) => {
			const cache = serverQueryClient();
			cache.setQueryData(
				safeSpendingSettingsKey(),
				defaultSafeSpendingSettings(),
			);
			cache.setQueryData(balancesQueryKey(), {
				accounts: [],
				asOf: "2026-11-17",
				revision: balancesRevision,
			});
			cache.setQueryData([...userResourceKey("transactions"), ""], {
				transactions: [],
				revision: transactionsRevision,
			});
			cache.setQueryData([...userResourceKey("rules"), ""], {
				schedules: [],
				revision: schedulesRevision,
			});
			const summaryCalls = vi.fn();
			vi.stubGlobal(
				"fetch",
				vi.fn(async (url: unknown) => {
					const path = String(url);
					if (path.endsWith("/v1/safe-spending-summary")) {
						summaryCalls();
						return ok(summaryFixture());
					}
					if (path.includes("/accounts/balances"))
						return ok({
							accounts: [],
							asOf: "2026-11-17",
							revision: balancesRevision,
						});
					if (path.startsWith("/v1/transactions"))
						return ok({ transactions: [], revision: transactionsRevision });
					if (path.startsWith("/v1/schedules"))
						return ok({ schedules: [], revision: schedulesRevision });
					if (path.endsWith("/v1/safe-spending-settings"))
						return ok({ settings: defaultSafeSpendingSettings() });
					return ok({});
				}),
			);
			const rendered = renderHook(() => useSafeSpendingSummary());
			// Incoherent revisions disable the summary query: no fetch
			// issues and the uncached key reports pending with no data
			// instead of a stale answer from another revision set.
			expect(rendered.result.current.data).toBeUndefined();
			expect(rendered.result.current.isPending).toBe(true);
			await new Promise((resolve) => setTimeout(resolve, 50));
			expect(summaryCalls).not.toHaveBeenCalled();
			expect(rendered.result.current.data).toBeUndefined();
			expect(rendered.result.current.isPending).toBe(true);
		},
	);
});
