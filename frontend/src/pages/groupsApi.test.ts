import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { getUserScope } from "../auth/resourceScope.ts";
import { acceptTestResource } from "../mocks/resource.ts";
import { recordedRequests } from "../mocks/testScope.tsx";
import { stubTestServer } from "../mocks/waypointServer.ts";
import { createGroup, listGroups } from "./groupsApi.ts";

beforeEach(() => acceptTestResource());
afterEach(() => vi.unstubAllGlobals());

it("asserts the verified user for group requests", async () => {
	const server = stubTestServer();
	expect(await listGroups()).toEqual([]);
	const requests = recordedRequests(server.fetcher);
	expect(requests).toHaveLength(1);
	expect(requests[0]).toMatchObject({
		url: "/v1/groups",
		method: "GET",
		resource: getUserScope().resource?.id,
	});
});

it("leaves group mutation grants to the server", async () => {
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
	await expect(createGroup("Household")).rejects.toThrow(
		"This action is not permitted.",
	);
	expect(fetcher).toHaveBeenCalledOnce();
});
