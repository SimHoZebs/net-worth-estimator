import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderHook, waitFor } from "@testing-library/react";
import { acceptTestResource } from "@/mocks/resource.ts";
import { ok } from "@/mocks/fetch.ts";
import { stubTestServer } from "@/mocks/waypointServer.ts";
import { summaryFixture } from "@/mocks/safeSpendingSummary.ts";
import { resetServerQueryCache, serverQueryClient } from "./serverQuery.ts";
import {
	safeSpendingSummaryOptions,
	transactionCategoryFingerprint,
	useSafeSpendingSummary,
} from "./useSafeSpendingSummary.ts";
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
				safeSpendingSummaryOptions(
					["synthetic"],
					defaultSafeSpendingSettings(),
					[],
				),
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
			[revision, revision, revision],
			defaultSafeSpendingSettings(),
			[],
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
			["synthetic"],
			defaultSafeSpendingSettings(),
			[],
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
			["revision-a"],
			defaultSafeSpendingSettings(),
			[],
		);
		expect(current.queryKey).not.toEqual(
			safeSpendingSummaryOptions(
				["revision-b"],
				defaultSafeSpendingSettings(),
				[],
			).queryKey,
		);
		serverQueryClient().setQueryData(safeSpendingSettingsKey(), {
			...defaultSafeSpendingSettings(),
			cashAccountIds: ["other-cash"],
		});
		expect(current.queryKey).not.toEqual(
			safeSpendingSummaryOptions(
				["revision-a"],
				{
					...defaultSafeSpendingSettings(),
					cashAccountIds: ["other-cash"],
				},
				[],
			).queryKey,
		);
	});

	it("ignores id-list order when keying the summary", () => {
		const left = safeSpendingSummaryOptions(
			["revision-a"],
			{
				...defaultSafeSpendingSettings(),
				incomeScheduleIds: ["b", "a"],
			},
			[],
		);
		const right = safeSpendingSummaryOptions(
			["revision-a"],
			{
				...defaultSafeSpendingSettings(),
				incomeScheduleIds: ["a", "b"],
			},
			[],
		);
		expect(left.queryKey).toEqual(right.queryKey);
	});

	it("separates summaries by transaction category edits, not row order", () => {
		const settings = defaultSafeSpendingSettings();
		const base = safeSpendingSummaryOptions(["revision-a"], settings, []);
		const recategorized = safeSpendingSummaryOptions(
			["revision-a"],
			settings,
			transactionCategoryFingerprint([
				{
					id: "t1",
					category: "TRAVEL",
					categorySource: "user",
				},
			]),
		);
		expect(base.queryKey).not.toEqual(recategorized.queryKey);
		const reordered = safeSpendingSummaryOptions(
			["revision-a"],
			settings,
			transactionCategoryFingerprint([
				{ id: "b" },
				{
					id: "a",
					category: "FOOD_AND_DRINK_GROCERIES",
					categorySource: "user",
				},
			]),
		);
		const reorderedAgain = safeSpendingSummaryOptions(
			["revision-a"],
			settings,
			transactionCategoryFingerprint([
				{
					id: "a",
					category: "FOOD_AND_DRINK_GROCERIES",
					categorySource: "user",
				},
				{ id: "b" },
			]),
		);
		expect(reordered.queryKey).toEqual(reorderedAgain.queryKey);
	});

	it.each([refreshAccounts, refreshTransactions])(
		"reloads workspace rows without eagerly invalidating the summary",
		async (refresh) => {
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
						revision: "synthetic",
					});
				if (path.startsWith("/v1/checkpoints"))
					return ok({ checkpoints: [], revision: "synthetic" });
				if (path.startsWith("/v1/schedules"))
					return ok({ schedules: [], revision: "synthetic" });
				if (path.startsWith("/v1/transactions/catalog"))
					return ok({ items: [], revision: "synthetic" });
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
			await refresh();
			await waitFor(() => expect(cache.isFetching()).toBe(0));
			// Same revisions: the row reload completes without touching the
			// summary. A revision change re-keys it for exactly one refetch.
			expect(summaryCalls).toHaveBeenCalledTimes(1);
			expect(
				cache.getQueryState(
					safeSpendingSummaryOptions(
						["synthetic", "synthetic", "synthetic"],
						defaultSafeSpendingSettings(),
						[],
					).queryKey,
				)?.isInvalidated,
			).not.toBe(true);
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
		// fingerprint, so the summary refetches exactly once for the new key.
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
		const pending = updateSettingsForScope()({ savingsTarget: 450 });
		expect(pending).not.toBeUndefined();
		expect(
			serverQueryClient().getQueryData(safeSpendingSettingsKey()),
		).toMatchObject({ savingsTarget: 450 });
		await pending;
		expect(
			serverQueryClient().getQueryData(safeSpendingSettingsKey()),
		).toMatchObject({ savingsTarget: 450 });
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
