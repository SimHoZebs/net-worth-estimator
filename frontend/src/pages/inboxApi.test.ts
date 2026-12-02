import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { getUserScope } from "../auth/resourceScope.ts";
import { acceptTestResource } from "../mocks/resource.ts";
import { recordedRequests } from "../mocks/testScope.tsx";
import { stubTestServer } from "../mocks/waypointServer.ts";
import { acceptInboxShare, listInbox, markInboxShareRead } from "./inboxApi.ts";

beforeEach(() => acceptTestResource());
afterEach(() => vi.unstubAllGlobals());

function pendingShare() {
	return {
		kind: "share",
		ownerUserId: "user:abc123",
		transactionId: "transaction-1",
		status: "pending",
		unread: true,
		dismissed: false,
		receivedAt: 2,
	};
}

it("asserts the verified user for inbox requests", async () => {
	const server = stubTestServer();
	expect(await listInbox()).toEqual({ items: [], unreadCount: 0 });
	const requests = recordedRequests(server.fetcher);
	expect(requests).toHaveLength(1);
	expect(requests[0]).toMatchObject({
		url: "/v1/inbox?status=pending",
		method: "GET",
		resource: getUserScope().resource?.id,
	});
});

it("passes the status filter and the show-dismissed flag", async () => {
	const server = stubTestServer();
	server.setInboxItems([pendingShare()]);
	expect(await listInbox("canceled", true)).toEqual({
		items: [],
		unreadCount: 0,
	});
	const requests = recordedRequests(server.fetcher);
	expect(requests).toHaveLength(1);
	expect(requests[0]?.url).toBe("/v1/inbox?status=canceled&showDismissed=1");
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

it("marks read with an explicit flag", async () => {
	const server = stubTestServer();
	server.setInboxItems([pendingShare()]);
	// An explicit read=false keeps the share unread; the flag itself reaches
	// the server verbatim.
	expect(
		await markInboxShareRead("user:abc123", "transaction-1", false),
	).toMatchObject({
		ownerUserId: "user:abc123",
		transactionId: "transaction-1",
		unread: true,
	});
	const options = server.fetcher.mock.calls[0] as unknown as [
		string,
		RequestInit,
	];
	expect(JSON.parse(options[1].body as string)).toEqual({
		owner: "users/abc123",
		transactionId: "transaction-1",
		read: false,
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
