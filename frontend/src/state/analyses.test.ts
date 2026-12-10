import { renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { getUserScope } from "@/auth/resourceScope.ts";
import { ok } from "@/mocks/fetch.ts";
import { acceptTestResource } from "@/mocks/resource.ts";
import { spendingReviewFixture } from "@/mocks/spendingReview.ts";
import {
	useConfirmTransferPair,
	useRemoveTransferLinkByLeg,
} from "./analyses.ts";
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

beforeEach(() => {
	acceptTestResource();
	resetServerQueryCache();
});

afterEach(() => {
	vi.unstubAllGlobals();
});

describe("transfer link mutations and the spending review", () => {
	it("confirming a pair invalidates the spending review", async () => {
		seedReview();
		const fetcher = vi.fn(async (url: unknown) => {
			const path = String(url);
			if (path.endsWith("/v1/analysis-findings/f1/transfer-pair"))
				return ok({ legA: "a", legB: "b" });
			return ok({});
		});
		vi.stubGlobal("fetch", fetcher);
		const { result } = renderHook(() => useConfirmTransferPair());
		await result.current.mutateAsync({
			id: "f1",
			peerTransactionId: "peer",
		});
		expect(fetcher).toHaveBeenCalledWith(
			expect.stringContaining("/v1/analysis-findings/f1/transfer-pair"),
			expect.anything(),
		);
		expect(serverQueryClient().getQueryState(reviewKey())?.isInvalidated).toBe(
			true,
		);
	});

	it("removing a link by leg invalidates the spending review", async () => {
		seedReview();
		const fetcher = vi.fn(async (url: unknown) => {
			const path = String(url);
			if (path.includes("/v1/transfer-links/by-leg/leg-1"))
				return ok({ legA: "leg-1", legB: "peer" });
			return ok({});
		});
		vi.stubGlobal("fetch", fetcher);
		const { result } = renderHook(() => useRemoveTransferLinkByLeg());
		await result.current.mutateAsync({ transactionId: "leg-1" });
		expect(fetcher).toHaveBeenCalledWith(
			expect.stringContaining("/v1/transfer-links/by-leg/leg-1"),
			expect.anything(),
		);
		expect(serverQueryClient().getQueryState(reviewKey())?.isInvalidated).toBe(
			true,
		);
	});

	it("a failed confirm leaves the spending review valid", async () => {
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
		const { result } = renderHook(() => useConfirmTransferPair());
		await expect(
			result.current.mutateAsync({ id: "f1", peerTransactionId: "peer" }),
		).rejects.toBeTruthy();
		expect(serverQueryClient().getQueryState(reviewKey())?.isInvalidated).toBe(
			false,
		);
	});
});
