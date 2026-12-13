import { act, renderHook, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, expect, it } from "vitest";
import {
	recordedRequests,
	setupQueryScope,
	teardownQueryScope,
	ServerQueryWrapper,
} from "../mocks/testScope.tsx";
import { stubTestServer } from "../mocks/waypointServer.ts";
import type { InboxShareItem } from "../pages/inboxApi.ts";
import {
	useAcceptInboxShare,
	useInbox,
	useInboxPendingCount,
} from "./inbox.ts";

const wrapper = ServerQueryWrapper;

function share(overrides: Partial<InboxShareItem> = {}): InboxShareItem {
	return {
		kind: "share",
		ownerUserId: "user:alice",
		transactionId: "transaction-1",
		status: "pending",
		receivedAt: 2,
		...overrides,
	};
}

beforeEach(() => {
	setupQueryScope();
});

afterEach(() => {
	teardownQueryScope();
});

it("loads the pending inbox on mount with the verified user assertion", async () => {
	const server = stubTestServer();
	server.setInboxItems([share()]);
	const hook = renderHook(() => useInbox("pending"), { wrapper });
	await waitFor(() => expect(hook.result.current.status).toBe("success"));
	expect(hook.result.current.data?.items).toEqual([share()]);
	expect(hook.result.current.data?.pendingCount).toBe(1);
	const requests = recordedRequests(server.fetcher);
	expect(requests).toHaveLength(1);
	expect(requests[0]).toMatchObject({
		url: "/v1/inbox?status=pending",
		method: "GET",
	});
});

it("reads the pending badge from the count-only endpoint", async () => {
	const server = stubTestServer();
	server.setInboxItems([
		share(),
		share({ transactionId: "transaction-2" }),
		share({ transactionId: "transaction-3", status: "accepted" }),
	]);
	const hook = renderHook(() => useInboxPendingCount(), { wrapper });
	await waitFor(() => expect(hook.result.current.status).toBe("success"));
	expect(hook.result.current.data).toBe(2);
	const requests = recordedRequests(server.fetcher);
	expect(requests).toHaveLength(1);
	expect(requests[0]).toMatchObject({
		url: "/v1/inbox?status=all&countOnly=1",
	});
});

it("accepts once and refreshes every inbox entry", async () => {
	const server = stubTestServer();
	server.setInboxItems([share()]);
	const both = renderHook(
		() => ({ list: useInbox("pending"), accept: useAcceptInboxShare() }),
		{ wrapper },
	);
	await waitFor(() => expect(both.result.current.list.status).toBe("success"));
	await act(async () => {
		await both.result.current.accept.mutateAsync({
			ownerUserId: "user:alice",
			transactionId: "transaction-1",
		});
	});
	const posts = recordedRequests(server.fetcher).filter(
		(entry) => entry.url === "/v1/inbox/shares/accept",
	);
	expect(posts).toHaveLength(1);
	await waitFor(() => expect(both.result.current.list.data?.items).toEqual([]));
});
