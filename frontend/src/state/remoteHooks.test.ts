// @vitest-environment jsdom
import {
	act,
	renderHook as renderHookRTL,
	waitFor,
} from "@testing-library/react";
import { describe, expect, it, beforeEach, afterEach, vi } from "vitest";
import {
	acceptUserScope,
	canonicalApiBaseUrl,
	getUserScope,
	suspendUserScope,
} from "../auth/resourceScope.ts";
import { ApiHttpError, type FinancialModel } from "../api/index.ts";
import { createAccount } from "../api/generated/endpoints.ts";
import { modelFixture, stubTestServer } from "../mocks/waypointServer.ts";
import { setServerModelFixture } from "../mocks/workspace.ts";
import { fixtureModel } from "../mocks/model.ts";
import { projectionResultFixture } from "../mocks/remoteProjection.ts";
import {
	renderHook,
	renderHookWith,
	useRemoteWorkspace,
	useWorkspaceQueries,
	setupRemoteHarness,
	teardownRemoteHarness,
	type ToastRecord,
} from "../mocks/remoteHooksHarness.tsx";
import { GUEST_USER_ID, GUEST_USER_SUBJECT } from "../mocks/resource.ts";
import {
	getAccountBalances,
	balancesQueryKey,
	reloadWorkspace,
	refreshAccounts,
	statusOptions,
	userResourceKey,
} from "../state/workspaceResources.ts";
import {
	activateConstructedModel,
	performSave,
} from "../state/workspaceWrites.ts";
import {
	resetServerQueryCache,
	serverQueryClient,
} from "../state/serverQuery.ts";
import { useRemoteProjection } from "../state/useRemoteProjection.ts";
let published: ToastRecord[] = [];

beforeEach(() => {
	published = setupRemoteHarness().published;
});

afterEach(teardownRemoteHarness);

describe("remote workspace state", () => {
	it("retains the loaded financial model after a failed background reload", async () => {
		const server = stubTestServer();
		const view = renderHook(() => useRemoteWorkspace());
		await waitFor(() => expect(view.result().loading).toBe(false));
		const previous = view.result().serverModel;
		expect(previous).not.toBeNull();
		server.failStatusOnce(new Error("offline"));
		await act(async () => reloadWorkspace());
		await view.settle();
		expect(view.result().serverModel).toEqual(previous);
		expect(view.result().error).not.toBeNull();
		// A later reload recovers without losing the saved model.
		await act(async () => reloadWorkspace());
		await view.settle();
		expect(view.result().error).toBeNull();
		expect(view.result().serverModel).toEqual(previous);
		view.unmount();
	});

	// Regression: mount aborted in-flight hydration on strict-mode remount.
	it("completes hydration across a strict-mode remount", async () => {
		const server = stubTestServer(() => ({
			model: modelFixture(),
			issues: [],
		}));
		let resolveStatus!: (value: Response) => void;
		server.holdStatus(
			new Promise<Response>((resolve) => {
				resolveStatus = resolve;
			}),
		);
		const rendered = renderHookWith(() => useRemoteWorkspace(), {
			strictMode: true,
		});
		await waitFor(() => expect(server.statusFetches()).not.toHaveLength(0));
		await waitFor(() =>
			expect(
				server.calls.filter((call) => call.url.endsWith("/v1/amount-presets")),
			).not.toHaveLength(0),
		);
		resolveStatus(
			server.ok({
				readOnly: false,
				hasModel: true,
				syncConfigured: true,
				syncQuotaUsed: 0,
				syncQuotaLimit: 24,
			}),
		);
		await rendered.settle();

		expect(rendered.result().loading).toBe(false);
		expect(rendered.result().serverModel).not.toBeNull();
		expect(rendered.result().error).toBeNull();
		rendered.unmount();
	});

	it("lets Query cancel the initial load on its last observer's unmount", async () => {
		const server = stubTestServer();
		let resolveStatus!: (value: Response) => void;
		server.holdStatus(
			new Promise<Response>((resolve) => {
				resolveStatus = resolve;
			}),
		);
		const rendered = renderHookRTL(() => useWorkspaceQueries());
		await waitFor(() => expect(server.statusFetches()).not.toHaveLength(0));
		const signal = (
			server.fetcher.mock.calls.find(([url]) =>
				String(url).endsWith("/v1/status"),
			)?.[1] as RequestInit | undefined
		)?.signal as AbortSignal | undefined;
		rendered.unmount();
		expect(signal?.aborted).toBe(true);
		await act(async () => {
			resolveStatus(
				server.ok({
					readOnly: false,
					hasModel: true,
					syncConfigured: true,
					syncQuotaUsed: 0,
					syncQuotaLimit: 24,
				}),
			);
		});
		expect(getAccountBalances()).toBeUndefined();
	});

	it("uses a replacement client on an explicit Query refresh", async () => {
		const server = stubTestServer();
		const rendered = renderHookRTL(() => useWorkspaceQueries());
		await waitFor(() =>
			expect(
				serverQueryClient().getQueryData(userResourceKey("status")),
			).toBeDefined(),
		);
		expect(server.statusFetches()).toHaveLength(1);
		(server.model as FinancialModel).accounts[0]!.name = "Replacement cash";
		await act(async () => reloadWorkspace());
		expect(server.statusFetches()).toHaveLength(2);
		expect(getAccountBalances()?.accounts[0]?.name).toBe("Replacement cash");
		rendered.unmount();
	});

	it("reuses a pending load on client change and uses the new binding on retry", async () => {
		const server = stubTestServer();
		let resolveStatus!: (value: Response) => void;
		server.holdStatus(
			new Promise<Response>((resolve) => {
				resolveStatus = resolve;
			}),
		);
		const rendered = renderHookRTL(() => useWorkspaceQueries());
		const pending = serverQueryClient().fetchQuery(statusOptions());
		await waitFor(() => expect(server.statusFetches()).not.toHaveLength(0));
		const signal = (
			server.fetcher.mock.calls.find(([url]) =>
				String(url).endsWith("/v1/status"),
			)?.[1] as RequestInit | undefined
		)?.signal as AbortSignal | undefined;
		rendered.rerender();
		expect(
			serverQueryClient().getQueryState(userResourceKey("status"))?.fetchStatus,
		).toBe("fetching");
		expect(signal?.aborted).toBe(false);
		await act(async () => {
			resolveStatus(
				server.ok({
					readOnly: false,
					hasModel: true,
					syncConfigured: true,
					syncQuotaUsed: 0,
					syncQuotaLimit: 24,
				}),
			);
			await pending;
		});
		expect(
			serverQueryClient().getQueryData(userResourceKey("status")),
		).toMatchObject({
			hasModel: true,
		});
		await act(async () => reloadWorkspace());
		expect(server.statusFetches().length).toBeGreaterThanOrEqual(2);
		rendered.unmount();
	});

	it("keeps preset load errors separate from workspace recovery", async () => {
		const server = stubTestServer();
		server.failPresetsOnce(new Error("Recipes unavailable"));
		const rendered = renderHook(() => useRemoteWorkspace());
		await rendered.settle();
		expect(rendered.result().serverModel).not.toBeNull();
		expect(rendered.result().error).toBeNull();
		expect(rendered.result().presetError).not.toBeNull();
		await rendered.result().refreshPresets();
		await rendered.settle();
		expect(rendered.result().serverPresets).toEqual([]);
		expect(rendered.result().presetError).toBeNull();
		rendered.unmount();
	});

	it("saves an account row and projects the refreshed saved model", async () => {
		const server = stubTestServer();
		const view = renderHook(() => useRemoteWorkspace());
		await waitFor(() => expect(view.result().loading).toBe(false));
		const ok = await performSave({
			call: () =>
				createAccount({
					name: "Travel savings",
					kind: "cash",
					enabled: true,
					balance: 2500,
					observedAt: Date.parse("2026-02-15T23:59:59Z") / 1000,
				}),
			refresh: refreshAccounts,
			failureMessage: "The account could not be saved.",
		});
		expect(ok).toBe(true);
		await view.settle();
		const model = server.model;
		expect(model.accounts.map((account) => account.name)).toContain(
			"Travel savings",
		);
		await waitFor(() =>
			expect(
				view.result().savedAccounts?.map((account) => account.name),
			).toContain("Travel savings"),
		);
		expect(view.result().error).toBeNull();
		view.unmount();

		// Projections consume the saved model as-is; no draft overlay exists.
		// The stub echoes the resource scope like the other projection fakes
		// so the client does not retire the scope on a mismatched response.
		vi.stubGlobal(
			"fetch",
			vi.fn(async () => {
				const headers = new Headers({ "content-type": "application/json" });
				const resource = getUserScope().resource?.id;
				if (resource) headers.set("Waypoint-Resource", resource);
				return new Response(
					JSON.stringify({ result: projectionResultFixture(), issues: [] }),
					{ headers },
				);
			}),
		);
		setServerModelFixture(undefined, { model, revision: "saved-rows" });
		const projected = renderHook(() =>
			useRemoteProjection({ years: 2, ranges: false }),
		);
		await projected.settle();
		expect(projected.result().base).toMatchObject({ currentNetWorth: 60 });
		expect(projected.result().baseError).toBeNull();
		projected.unmount();
		vi.unstubAllGlobals();
	});

	it("row save rejection keeps the saved model and never reports success", async () => {
		const server = stubTestServer();
		const view = renderHook(() => useRemoteWorkspace());
		await waitFor(() => expect(view.result().loading).toBe(false));
		server.writeOnce(
			(method, path) => method === "POST" && path === "/v1/accounts",
			{
				value: null,
				issues: [{ severity: "error", message: "Name is required." }],
				saved: false,
				revision: '"rejected"',
			},
		);
		const ok = await performSave({
			call: () =>
				createAccount({
					name: "Travel savings",
					kind: "cash",
					enabled: true,
					balance: 2500,
					observedAt: Date.parse("2026-02-15T23:59:59Z") / 1000,
				}),
			refresh: refreshAccounts,
			failureMessage: "The account could not be saved.",
		});
		expect(ok).toBe(false);
		await view.settle();
		// The rejection refreshes authoritative state first, and the saved
		// rows are untouched.
		expect(
			server.calls.filter((call) => call.url.includes("/v1/accounts/balances"))
				.length,
		).toBeGreaterThanOrEqual(2);
		expect(view.result().serverModel?.accounts).toHaveLength(2);
		const items = published;
		expect(
			items.some(
				(options) =>
					options.type === "error" &&
					typeof options.description === "string" &&
					options.description.includes("Name is required."),
			),
		).toBe(true);
		expect(items.every((options) => options.type !== "success")).toBe(true);
		view.unmount();
	});

	it("a row save retired by a resource switch does not report success", async () => {
		const server = stubTestServer();
		const view = renderHook(() => useRemoteWorkspace());
		await waitFor(() => expect(view.result().loading).toBe(false));
		const release = server.holdWriteOnce(
			(method, path) => method === "POST" && path === "/v1/accounts",
		);
		const saving = performSave({
			call: () =>
				createAccount({
					name: "Travel savings",
					kind: "cash",
					enabled: true,
					balance: 2500,
					observedAt: Date.parse("2026-02-15T23:59:59Z") / 1000,
				}),
			refresh: refreshAccounts,
			failureMessage: "The account could not be saved.",
		});
		await waitFor(() =>
			expect(
				server.calls.filter(
					(call) => call.method === "POST" && call.url === "/v1/accounts",
				),
			).not.toHaveLength(0),
		);
		suspendUserScope();
		view.unmount();
		release(undefined);
		expect(await saving).toBe(false);
		expect(getAccountBalances()).toBeUndefined();
		expect(published.every((options) => options.type !== "success")).toBe(true);
	});

	it("creates rows when importing into an empty server", async () => {
		const server = stubTestServer();
		server.setStatus({
			readOnly: false,
			hasModel: false,
			syncConfigured: false,
			syncQuotaUsed: 0,
			syncQuotaLimit: 0,
		});
		const rendered = renderHook(() => useRemoteWorkspace());
		await rendered.settle();
		expect(rendered.result().serverModel).toBeNull();
		expect(
			await rendered.result().activateConstructedModel(fixtureModel()),
		).toBe(true);
		await rendered.settle();
		expect(
			server.calls.filter(
				(call) => call.method === "POST" && call.url === "/v1/model/import",
			),
		).not.toHaveLength(0);
		expect(rendered.result().serverModel).not.toBeNull();
		rendered.unmount();
	});

	it("surfaces a failed import without recording saved data", async () => {
		const server = stubTestServer(() => {
			throw new ApiHttpError({ message: "already exists", status: 409 });
		});
		server.setStatus({
			readOnly: false,
			hasModel: false,
			syncConfigured: false,
			syncQuotaUsed: 0,
			syncQuotaLimit: 0,
		});
		const rendered = renderHook(() => useRemoteWorkspace());
		await rendered.settle();
		expect(
			await rendered.result().activateConstructedModel(modelFixture()),
		).toBe(false);
		await rendered.settle();
		expect(rendered.result().serverModel).toBeNull();
		expect(rendered.result().error).not.toBeNull();
		expect(
			await rendered.result().activateConstructedModel(modelFixture()),
		).toBe(false);
		expect(
			server.calls.filter(
				(call) => call.method === "POST" && call.url === "/v1/model/import",
			),
		).toHaveLength(2);
		rendered.unmount();
	});

	it("refuses an import while the initial status query is pending", async () => {
		const server = stubTestServer();
		let finish!: (value: Response) => void;
		server.holdStatus(
			new Promise<Response>((resolve) => {
				finish = resolve;
			}),
		);
		const rendered = renderHook(() => useRemoteWorkspace());
		expect(await activateConstructedModel(modelFixture())).toBe(false);
		expect(
			server.calls.filter(
				(call) => call.method === "POST" && call.url === "/v1/model/import",
			),
		).toHaveLength(0);
		expect(
			published.some(
				(options) =>
					typeof options.description === "string" &&
					options.description.includes("before importing"),
			),
		).toBe(true);
		await act(async () =>
			finish(
				server.ok({
					readOnly: false,
					hasModel: true,
					syncConfigured: true,
					syncQuotaUsed: 0,
					syncQuotaLimit: 24,
				}),
			),
		);
		await rendered.settle();
		rendered.unmount();
	});
});

describe("saved-state resource scope", () => {
	it("isolates saved state per resource", async () => {
		const mount = async (id: string, accountName: string) => {
			acceptUserScope(
				{
					apiBaseUrl: canonicalApiBaseUrl(""),
					resource: {
						id,
						permissions: ["user:read", "user:project", "user:write"],
					},
					subject: id === GUEST_USER_ID ? GUEST_USER_SUBJECT : id,
				},
				suspendUserScope(),
			);
			resetServerQueryCache();
			const server = stubTestServer();
			server.model.accounts[0]!.name = accountName;
			const rendered = renderHook(() => useRemoteWorkspace());
			await waitFor(() => expect(rendered.result().loading).toBe(false));
			return { rendered, scope: getUserScope() };
		};
		const first = await mount("users/a", "A cash");
		expect(first.rendered.result().serverModel?.accounts[0]?.name).toBe(
			"A cash",
		);
		first.rendered.unmount();
		const second = await mount("users/b", "B cash");
		expect(second.rendered.result().serverModel?.accounts[0]?.name).toBe(
			"B cash",
		);
		expect(
			serverQueryClient().getQueryData(balancesQueryKey(first.scope)),
		).toBeUndefined();
		second.rendered.unmount();
		const sample = await mount(GUEST_USER_ID, "Cash");
		expect(sample.rendered.result().serverModel?.accounts[0]?.name).toBe(
			"Cash",
		);
		sample.rendered.unmount();
	});
});
