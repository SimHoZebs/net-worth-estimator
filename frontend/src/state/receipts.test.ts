import { renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { ReceiptDetails } from "@/api/generated/model/index.ts";
import { getUserScope } from "@/auth/resourceScope.ts";
import { ok } from "@/mocks/fetch.ts";
import { acceptTestResource } from "@/mocks/resource.ts";
import { spendingReviewFixture } from "@/mocks/spendingReview.ts";
import { useReceiptActions } from "./receipts.ts";
import { resetServerQueryCache, serverQueryClient } from "./serverQuery.ts";

function reviewKey() {
	return ["user-resources", getUserScope().key, "spending-review"] as const;
}

function seedReview() {
	serverQueryClient().setQueryData(reviewKey(), spendingReviewFixture());
	expect(serverQueryClient().getQueryState(reviewKey())?.isInvalidated).toBe(
		false,
	);
}

const details: ReceiptDetails = {
	merchant: "Market Bistro",
	date: "2026-12-05",
	currency: "USD",
	totalCents: 6000,
	subtotalCents: null,
	taxCents: null,
	tipCents: null,
	discountCents: null,
	items: [],
};

beforeEach(() => {
	acceptTestResource();
	resetServerQueryCache();
});

afterEach(() => {
	resetServerQueryCache();
	vi.unstubAllGlobals();
	vi.restoreAllMocks();
});

describe("receipt writes and the spending review", () => {
	it("a confirmed review invalidates the spending review", async () => {
		seedReview();
		const fetcher = vi.fn(async (url: unknown) => {
			const path = String(url);
			if (path.includes("/v1/receipts/r1")) {
				return ok({
					receipt: { id: "r1", transactionId: "tx1", revision: 2 },
					diagnostics: [],
				});
			}
			return ok({});
		});
		vi.stubGlobal("fetch", fetcher);
		const { result } = renderHook(() => useReceiptActions("tx1"));
		await result.current.review.mutateAsync({
			id: "r1",
			revision: 1,
			details,
			confirm: true,
		});
		expect(fetcher).toHaveBeenCalledWith(
			expect.stringContaining("/v1/receipts/r1"),
			expect.anything(),
		);
		expect(serverQueryClient().getQueryState(reviewKey())?.isInvalidated).toBe(
			true,
		);
	});

	it("a failed review leaves the spending review valid", async () => {
		seedReview();
		vi.stubGlobal(
			"fetch",
			vi.fn(
				async () =>
					new Response(JSON.stringify({ title: "nope" }), {
						status: 500,
						headers: { "content-type": "application/json" },
					}),
			),
		);
		const { result } = renderHook(() => useReceiptActions("tx1"));
		await expect(
			result.current.review.mutateAsync({
				id: "r1",
				revision: 1,
				details,
				confirm: true,
			}),
		).rejects.toBeTruthy();
		expect(serverQueryClient().getQueryState(reviewKey())?.isInvalidated).toBe(
			false,
		);
	});
});
