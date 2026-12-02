import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { getUserScope } from "../../auth/resourceScope.ts";
import { recordedRequests } from "../../mocks/testScope.tsx";
import { stubTestServer } from "../../mocks/waypointServer.ts";
import { fetchGroupFeed, saveSharedCopy } from "./sharedFeedApi.ts";
import { acceptTestResource } from "../../mocks/resource.ts";

beforeEach(() => acceptTestResource());
afterEach(() => vi.unstubAllGlobals());

function feedBody() {
	return {
		groupId: "g1",
		items: [],
		totals: { count: 0, totalAmount: 0, varyingCount: 0, pendingCount: 0 },
		page: { nextCursor: "", hasMore: false },
	};
}

it("passes navigation filters as query parameters", async () => {
	const server = stubTestServer();
	server.setSharedFeed("g1", feedBody());
	await expect(
		fetchGroupFeed("g1", {
			startDate: "2026-01-01",
			endDate: "2026-12-31",
			members: ["users/abc"],
			directions: ["out"],
			limit: 10,
			cursor: "cursor-value",
		}),
	).resolves.toEqual(feedBody());
	const requests = recordedRequests(server.fetcher);
	expect(requests).toHaveLength(1);
	expect(requests[0]).toMatchObject({
		url: "/v1/shared/groups/g1/feed?startDate=2026-01-01&endDate=2026-12-31&member=users%2Fabc&direction=out&limit=10&cursor=cursor-value",
		resource: getUserScope().resource?.id,
	});
});

it("omits empty filters from the feed request", async () => {
	const server = stubTestServer();
	server.setSharedFeed("g1", feedBody());
	await expect(fetchGroupFeed("g1")).resolves.toEqual(feedBody());
	const requests = recordedRequests(server.fetcher);
	expect(requests).toHaveLength(1);
	expect(requests[0]?.url).toBe("/v1/shared/groups/g1/feed");
});

it("saves a copy through the recipient copy flow", async () => {
	const server = stubTestServer();
	await expect(saveSharedCopy("user:abc123", "p1")).resolves.toMatchObject({
		id: "p1",
	});
	const [url, options] = server.fetcher.mock.calls[0] as unknown as [
		string,
		RequestInit,
	];
	expect(url).toBe("/v1/shared/copies");
	expect(options.method).toBe("POST");
	const body = JSON.parse(String(options.body)) as Record<string, string>;
	expect(body.owner).toBe("users/abc123");
	expect(body.transactionId).toBe("p1");
	expect(body.requestId).toMatch(
		/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i,
	);
});

it("mints a fresh idempotency key per saved copy", async () => {
	const server = stubTestServer();
	await saveSharedCopy("user:abc123", "p1");
	await saveSharedCopy("user:abc123", "p1");
	const keys = server.fetcher.mock.calls.map(
		(call) =>
			(
				JSON.parse(String((call[1] as RequestInit)?.body)) as Record<
					string,
					string
				>
			).requestId,
	);
	expect(keys).toHaveLength(2);
	expect(keys[0]).not.toBe(keys[1]);
});

it("reuses the caller's key for one share action", async () => {
	const server = stubTestServer();
	await saveSharedCopy(
		"user:abc123",
		"p1",
		"11111111-2222-4333-8444-555555555555",
	);
	const [, options] = server.fetcher.mock.calls[0] as unknown as [
		string,
		RequestInit,
	];
	expect(JSON.parse(String(options.body))).toEqual({
		owner: "users/abc123",
		transactionId: "p1",
		requestId: "11111111-2222-4333-8444-555555555555",
	});
});
