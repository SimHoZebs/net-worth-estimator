import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { getUserScope } from "../auth/resourceScope.ts";
import { acceptTestResource } from "../mocks/resource.ts";
import { recordedRequests } from "../mocks/testScope.tsx";
import { stubTestServer } from "../mocks/waypointServer.ts";
import {
	acceptInboxShare,
	declineInboxShare,
	listInbox,
	readInboxPendingCount,
} from "./inboxApi.ts";

beforeEach(() => acceptTestResource());
afterEach(() => vi.unstubAllGlobals());

function pendingShare() {
	return {
		kind: "share",
		ownerUserId: "user:abc123",
		transactionId: "transaction-1",
		status: "pending",
		receivedAt: 2,
	};
}

it("asserts the verified user for inbox requests", async () => {
	const server = stubTestServer();
	expect(await listInbox()).toEqual({ items: [], pendingCount: 0 });
	const requests = recordedRequests(server.fetcher);
	expect(requests).toHaveLength(1);
	expect(requests[0]).toMatchObject({
		url: "/v1/inbox?status=pending",
		method: "GET",
		resource: getUserScope().resource?.id,
	});
});

it("passes the status filter while the pending count spans filters", async () => {
	const server = stubTestServer();
	server.setInboxItems([pendingShare()]);
	expect(await listInbox("canceled")).toEqual({
		items: [],
		pendingCount: 1,
	});
	const requests = recordedRequests(server.fetcher);
	expect(requests).toHaveLength(1);
	expect(requests[0]?.url).toBe("/v1/inbox?status=canceled");
});

it("reads the pending count from the count-only endpoint", async () => {
	const server = stubTestServer();
	server.setInboxItems([
		pendingShare(),
		{ ...pendingShare(), transactionId: "transaction-2" },
		{ ...pendingShare(), transactionId: "transaction-3", status: "accepted" },
	]);
	expect(await readInboxPendingCount()).toBe(2);
	const requests = recordedRequests(server.fetcher);
	expect(requests).toHaveLength(1);
	expect(requests[0]?.url).toBe("/v1/inbox?status=all&countOnly=1");
});

it("accepts with the user-resource owner form", async () => {
	const server = stubTestServer();
	server.setInboxItems([pendingShare()]);
	expect(await acceptInboxShare("user:abc123", "transaction-1")).toMatchObject({
		ownerUserId: "user:abc123",
		transactionId: "transaction-1",
		status: "accepted",
	});
	const options = server.fetcher.mock.calls[0] as unknown as [
		string,
		RequestInit,
	];
	expect(options[0]).toBe("/v1/inbox/shares/accept");
	expect(JSON.parse(options[1].body as string)).toEqual({
		owner: "users/abc123",
		transactionId: "transaction-1",
	});
});

it("declines with the user-resource owner form", async () => {
	const server = stubTestServer();
	server.setInboxItems([pendingShare()]);
	expect(await declineInboxShare("user:abc123", "transaction-1")).toMatchObject(
		{
			ownerUserId: "user:abc123",
			transactionId: "transaction-1",
			status: "declined",
		},
	);
	const options = server.fetcher.mock.calls[0] as unknown as [
		string,
		RequestInit,
	];
	expect(options[0]).toBe("/v1/inbox/shares/decline");
	expect(JSON.parse(options[1].body as string)).toEqual({
		owner: "users/abc123",
		transactionId: "transaction-1",
	});
});

it("leaves inbox mutation grants to the server", async () => {
	const fetcher = vi.fn(
		async () =>
			new Response(
				JSON.stringify({
					status: 403,
					detail: "This action is not permitted.",
				}),
				{
					status: 403,
					headers: {
						"Content-Type": "application/problem+json",
						"Waypoint-Resource": getUserScope().resource!.id,
					},
				},
			),
	);
	vi.stubGlobal("fetch", fetcher);
	await expect(
		acceptInboxShare("user:abc123", "transaction-1"),
	).rejects.toThrow("This action is not permitted.");
	expect(fetcher).toHaveBeenCalledOnce();
});
