import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { acceptTestResource } from "../mocks/resource.ts";
import { recordedRequests } from "../mocks/testScope.tsx";
import { stubTestServer } from "../mocks/waypointServer.ts";
import {
	createCardTotalShare,
	excludeSharedTransaction,
	getSharingPolicy,
	grantSharedTransaction,
	listCardTotalShares,
	listSharedCardTotals,
	listSharingGrants,
	previewSharingPolicy,
	removeSharedExclusion,
	revokeCardTotalShare,
	revokeSharedTransaction,
	setSharingPolicy,
} from "./sharingApi.ts";

beforeEach(() => acceptTestResource());
afterEach(() => vi.unstubAllGlobals());

function policy() {
	return {
		ownerUserId: "user:abc",
		groupId: "g1",
		enabled: false,
		accountIds: ["checking"],
		startDate: "2026-01-01",
		version: 1,
		updatedAt: 1,
	};
}

it("resolves an absent preference to null instead of an error", async () => {
	const server = stubTestServer();
	await expect(getSharingPolicy("g1")).resolves.toBeNull();
	expect(server.fetcher).toHaveBeenCalledOnce();
});

it("saves the preference with the member's own values", async () => {
	const server = stubTestServer();
	server.setSharingPolicy(policy());
	// The save bumps the stored version, as the backend does.
	await expect(
		setSharingPolicy("g1", {
			enabled: true,
			accountIds: ["checking"],
			startDate: "2026-01-01",
		}),
	).resolves.toEqual({ ...policy(), enabled: true, version: 2 });
	const [url, init] = server.fetcher.mock.calls[0] as unknown as [
		string,
		RequestInit,
	];
	expect(url).toBe("/v1/shared/policies/g1");
	expect(init.method).toBe("PUT");
	expect(JSON.parse(String(init.body))).toEqual({
		enabled: true,
		accountIds: ["checking"],
		startDate: "2026-01-01",
	});
});

it("sends an explicitly chosen end date in saves and previews", async () => {
	const server = stubTestServer();
	server.setSharingPolicy(policy());
	await setSharingPolicy("g1", {
		enabled: true,
		accountIds: ["checking"],
		startDate: "2026-01-01",
		endDate: "2026-01-31",
	});
	expect(
		JSON.parse(
			String(
				(server.fetcher.mock.calls[0] as unknown as [string, RequestInit])[1]
					.body,
			),
		),
	).toMatchObject({
		endDate: "2026-01-31",
	});

	const preview = await previewSharingPolicy("g1", {
		accountIds: ["checking"],
		startDate: "2026-01-01",
		endDate: "2026-01-31",
	});
	expect(preview).toMatchObject({
		groupId: "g1",
		accountIds: ["checking"],
		startDate: "2026-01-01",
		endDate: "2026-01-31",
	});
	expect(
		JSON.parse(
			String(
				(server.fetcher.mock.calls[1] as unknown as [string, RequestInit])[1]
					.body,
			),
		),
	).toEqual({
		accountIds: ["checking"],
		startDate: "2026-01-01",
		endDate: "2026-01-31",
	});
});

it("previews unsaved values without persisting", async () => {
	const server = stubTestServer();
	server.setSharingPolicy(policy());
	const preview = await previewSharingPolicy("g1", {
		accountIds: ["checking"],
		startDate: "2026-01-01",
	});
	expect(preview).toMatchObject({
		groupId: "g1",
		accountIds: ["checking"],
		startDate: "2026-01-01",
	});
	const [url, init] = server.fetcher.mock.calls[0] as unknown as [
		string,
		RequestInit,
	];
	expect(url).toBe("/v1/shared/policies/g1/preview");
	expect(init.method).toBe("POST");
	expect(JSON.parse(String(init.body))).toEqual({
		accountIds: ["checking"],
		startDate: "2026-01-01",
	});
	// The preview never writes: the stored preference is untouched.
	await expect(getSharingPolicy("g1")).resolves.toEqual(policy());
});

it("lists grants and shares, revokes, excludes, and removes", async () => {
	const server = stubTestServer();
	const grant = {
		ownerUserId: "user:abc",
		transactionId: "p1",
		audienceType: "group",
		audienceId: "g1",
		intent: "shared",
		createdAt: 1,
	};
	server.setSharingGrants([grant]);
	await expect(listSharingGrants()).resolves.toEqual([grant]);
	await expect(
		grantSharedTransaction("p1", "group", "g1"),
	).resolves.toMatchObject({
		transactionId: "p1",
		audienceType: "group",
		audienceId: "g1",
		intent: "shared",
	});
	await revokeSharedTransaction("p1", "group", "g1");
	await expect(
		excludeSharedTransaction("p1", "group", "g1"),
	).resolves.toMatchObject({
		transactionId: "p1",
		audienceType: "group",
		audienceId: "g1",
		intent: "excluded",
	});
	await removeSharedExclusion("p1", "group", "g1");
	expect(recordedRequests(server.fetcher).map((call) => call.method)).toEqual([
		"GET",
		"POST",
		"DELETE",
		"POST",
		"DELETE",
	]);
	// Every mutating share call carries a caller UUID idempotency key
	// alongside its preserved fields.
	const uuidPattern =
		/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
	const bodies = server.fetcher.mock.calls.slice(1).map((call) => {
		const body = JSON.parse(String((call[1] as RequestInit)?.body)) as Record<
			string,
			unknown
		>;
		expect(body.requestId).toMatch(uuidPattern);
		const { requestId: _dropped, ...rest } = body;
		return rest;
	});
	expect(bodies).toEqual([
		{ transactionId: "p1", audienceType: "group", audienceId: "g1" },
		{ transactionId: "p1", audienceType: "group", audienceId: "g1" },
		{ transactionId: "p1", audienceType: "group", audienceId: "g1" },
		{ transactionId: "p1", audienceType: "group", audienceId: "g1" },
	]);
});

it("reuses one key for one share action and mints fresh keys per action", async () => {
	const server = stubTestServer();
	const requestIds = () =>
		server.fetcher.mock.calls
			.filter(([, init]) => (init as RequestInit)?.method === "POST")
			.map(
				([, init]) =>
					(
						JSON.parse(String((init as RequestInit)?.body)) as Record<
							string,
							unknown
						>
					).requestId,
			);
	const key = "11111111-2222-4333-8444-555555555555";
	await grantSharedTransaction("p1", "group", "g1", key);
	await grantSharedTransaction("p1", "group", "g1", key);
	expect(requestIds()).toEqual([key, key]);
	// A repeated key replays the recorded outcome instead of writing again.
	await expect(listSharingGrants()).resolves.toHaveLength(1);
	await grantSharedTransaction("p1", "group", "g1");
	const ids = requestIds();
	expect(ids).toHaveLength(3);
	expect(ids[2]).toMatch(
		/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i,
	);
	expect(ids[2]).not.toBe(key);
});

it("creates, lists, and revokes card-total shares under the group routes", async () => {
	const server = stubTestServer();
	const share = await createCardTotalShare("g1", "visa");
	expect(share).toMatchObject({
		groupId: "g1",
		accountId: "visa",
	});
	expect(share.revokedAt).toBeUndefined();
	expect(await listCardTotalShares("g1")).toHaveLength(1);
	await revokeCardTotalShare("g1", share.id);
	const listed = await listCardTotalShares("g1");
	expect(listed[0]?.revokedAt).toBe(2);
	const requests = recordedRequests(server.fetcher);
	expect(requests.map((request) => `${request.method} ${request.url}`)).toEqual(
		[
			"POST /v1/groups/g1/card-total-shares",
			"GET /v1/groups/g1/card-total-shares",
			`DELETE /v1/groups/g1/card-total-shares/${share.id}`,
			"GET /v1/groups/g1/card-total-shares",
		],
	);
});

it("reads shared card totals as aggregates only", async () => {
	const server = stubTestServer();
	server.setSharedCardTotals([
		{
			ownerUserId: "user:alice",
			sourceDisplayName: "alice",
			groupId: "g1",
			accountId: "visa",
			accountName: "Visa Card",
			total: 80,
			unavailable: false,
			periodStart: "2026-12-01",
			through: "2026-12-13",
		},
	]);
	await expect(listSharedCardTotals()).resolves.toEqual([
		expect.objectContaining({ accountName: "Visa Card", total: 80 }),
	]);
	const requests = recordedRequests(server.fetcher);
	expect(requests).toHaveLength(1);
	expect(requests[0]?.url).toBe("/v1/shared/card-totals");
});
