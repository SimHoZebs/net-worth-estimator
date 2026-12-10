import { afterEach, beforeEach, expect, it, vi } from "vitest";
import type { ServerStatus } from "../api/index.ts";
import { acceptOwnerResource } from "../mocks/resource.ts";
import { stubTestServer } from "../mocks/waypointServer.ts";
import { setServerStatusFixture } from "../mocks/workspace.ts";
import { getUserScope } from "../auth/resourceScope.ts";
import { deterministicQueryKey, serverQueryClient } from "./serverQuery.ts";
import { getServerStatus } from "./workspaceResources.ts";
import { refreshWorkspaceAfterSync } from "./syncWorkspaceRefresh.ts";
import { setupQueryScope, teardownQueryScope } from "../mocks/testScope.tsx";

const status: ServerStatus = {
	readOnly: false,
	hasModel: true,
	syncConfigured: true,
	syncQuotaUsed: 5,
	syncQuotaLimit: 24,
};

beforeEach(() => {
	setupQueryScope();
});

afterEach(() => {
	teardownQueryScope();
	vi.restoreAllMocks();
});

it("refreshes the workspace and keeps the applied stamp in the status query", async () => {
	const server = stubTestServer();
	server.setStatus({ ...status, lastSyncAt: "after" });
	// The manual sync's status refresh lands first; the explicit refresh
	// that follows applies the same stamp to the workspace.
	setServerStatusFixture({ ...status, lastSyncAt: "after" });
	const key = deterministicQueryKey("model", 10);
	serverQueryClient().setQueryData(key, "result");
	expect(await refreshWorkspaceAfterSync()).toBe(true);
	expect(server.statusFetches()).toHaveLength(1);
	expect(getServerStatus(getUserScope())?.lastSyncAt).toBe("after");
	expect(serverQueryClient().getQueryState(key)?.isInvalidated).toBe(true);
});

it("applies the refresh even when the status cache already moved", async () => {
	const server = stubTestServer();
	server.setStatus({ ...status, lastSyncAt: "after" });
	// The manual sync's status refresh landed first, so the shared cache
	// already shows the new stamp while the workspace is still behind.
	setServerStatusFixture({ ...status, lastSyncAt: "after" });
	const key = deterministicQueryKey("model", 10);
	serverQueryClient().setQueryData(key, "result");
	expect(await refreshWorkspaceAfterSync()).toBe(true);
	expect(server.statusFetches()).toHaveLength(1);
	expect(getServerStatus(getUserScope())?.lastSyncAt).toBe("after");
	expect(serverQueryClient().getQueryState(key)?.isInvalidated).toBe(true);
});

it("restores the pre-reload status when the workspace reload fails so a later poll retries", async () => {
	const server = stubTestServer();
	server.setStatus({ ...status, lastSyncAt: "after" });
	// The cache still shows the pre-reload stamp while the server has moved.
	setServerStatusFixture({ ...status, lastSyncAt: "before" });
	const key = deterministicQueryKey("model", 10);
	serverQueryClient().setQueryData(key, "result");
	server.failStatusOnce(new Error("boom"));
	expect(await refreshWorkspaceAfterSync()).toBe(false);
	expect(server.statusFetches()).toHaveLength(1);
	// Financial calculations untouched...
	expect(serverQueryClient().getQueryState(key)?.isInvalidated).toBe(false);
	// ...and the status cache restored to the pre-reload snapshot, so the
	// failed reload does not publish the new stamp and the next poll
	// retries it instead of comparing the fresh cache against itself.
	expect(getServerStatus(getUserScope())?.lastSyncAt).toBe("before");
});

it("restores the pre-reload status when a newer stamp lands mid-refresh", async () => {
	const server = stubTestServer();
	server.setStatus({ ...status, lastSyncAt: "after" });
	setServerStatusFixture({ ...status, lastSyncAt: "before" });
	// A refresh that consumed "before" while the reload fetches "after"
	// must not report the newer stamp as applied: the pre-reload snapshot
	// is restored so the next poll retries the newer stamp.
	expect(await refreshWorkspaceAfterSync(getUserScope(), "before")).toBe(true);
	expect(getServerStatus(getUserScope())?.lastSyncAt).toBe("before");
});

it("ignores a stale scope after a user switch", async () => {
	const server = stubTestServer();
	const scope = getUserScope();
	acceptOwnerResource(`users/${"d".repeat(64)}`);
	await refreshWorkspaceAfterSync(scope);
	expect(server.modelFetches()).toHaveLength(0);
	expect(
		server.calls.filter((call) => call.url.endsWith("/v1/status")),
	).toHaveLength(0);
	expect(server.calls).toHaveLength(0);
});
