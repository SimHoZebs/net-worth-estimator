import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { acceptTestResource } from "@/mocks/resource.ts";
import { stubTestServer } from "@/mocks/waypointServer.ts";
import { spendingReviewFixture } from "@/mocks/spendingReview.ts";
import { resetServerQueryCache, serverQueryClient } from "./serverQuery.ts";
import { spendingReviewOptions } from "./useSpendingReview.ts";
import { savedRowFingerprint } from "./projectionSource.ts";
import { defaultSafeSpendingSettings } from "./useSafeSpendingSettings.ts";

beforeEach(() => {
	acceptTestResource();
	resetServerQueryCache();
});
afterEach(() => vi.unstubAllGlobals());

describe("spending review query", () => {
	it("uses the scoped no-store transport with no anchor override", async () => {
		const server = stubTestServer();
		const body = spendingReviewFixture({ revision: "synthetic" });
		const fetcher = vi.fn(async () => server.ok(body));
		vi.stubGlobal("fetch", fetcher);
		const cache = serverQueryClient();
		expect(
			await cache.fetchQuery(
				spendingReviewOptions("synthetic", defaultSafeSpendingSettings()),
			),
		).toEqual(body);
		expect(fetcher).toHaveBeenCalledWith(
			"/v1/spending-review",
			expect.objectContaining({
				cache: "no-store",
				signal: expect.any(AbortSignal),
			}),
		);
	});

	it("separates reviews by revision, settings, and category edits", () => {
		const settings = defaultSafeSpendingSettings();
		const base = spendingReviewOptions("revision-a", settings);
		// Previous data stays during a category refetch so the open sheet
		// and its transaction detail do not unmount mid-save.
		expect(typeof base.placeholderData).toBe("function");
		expect(base.queryKey).not.toEqual(
			spendingReviewOptions("revision-b", settings).queryKey,
		);
		expect(base.queryKey).not.toEqual(
			spendingReviewOptions("revision-a", {
				...settings,
				cashAccountIds: ["other-cash"],
			}).queryKey,
		);
		// A recategorized row changes only the category segment of the
		// shared identity, so the review refetches once and the row moves
		// between categories.
		const identity = (category: string) =>
			savedRowFingerprint(
				{
					transactions: {
						revision: "revision-a",
						content: [{ id: "t1", category, categorySource: "user" }],
					},
				},
				{ includeEvaluations: true, skipMissingContent: true },
			);
		expect(
			spendingReviewOptions(identity("FOOD_AND_DRINK_GROCERIES"), settings)
				.queryKey,
		).not.toEqual(spendingReviewOptions(identity("TRAVEL"), settings).queryKey);
	});
});
