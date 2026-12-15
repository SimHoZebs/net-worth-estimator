// @vitest-environment jsdom
import { renderHook, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import {
	acceptUserScope,
	canonicalApiBaseUrl,
	getUserScope,
	suspendUserScope,
} from "../auth/resourceScope.ts";
import { ApiHttpError } from "../api/http.ts";
import { stubTestServer } from "../mocks/waypointServer.ts";
import { toast } from "../components/ui/toast.tsx";
import { resetServerQueryCache, serverQueryClient } from "./serverQuery.ts";
import { useUserReadOnly } from "./useUserScope.ts";
import {
	reloadWorkspace,
	userResourceKey,
	workspaceIsBusy,
} from "./workspaceResources.ts";
import {
	performSave,
	useWorkspaceSaving,
	useWorkspaceWriteError,
} from "./workspaceWrites.ts";

function owner() {
	acceptUserScope(
		{
			apiBaseUrl: canonicalApiBaseUrl(""),
			resource: {
				id: "users/a",
				permissions: ["user:read", "user:write"],
			},
			subject: "users/a",
		},
		suspendUserScope(),
	);
}

function published() {
	return addToast.mock.calls.map(([options]) => options);
}

const addToast = vi.spyOn(toast, "add");
const closeToast = vi.spyOn(toast, "close");

beforeEach(() => {
	owner();
	addToast.mockClear();
	closeToast.mockClear();
	toast.close();
	resetServerQueryCache();
	vi.unstubAllGlobals();
});

afterEach(() => {
	toast.close();
	resetServerQueryCache();
	suspendUserScope();
	vi.unstubAllGlobals();
});

it("runs the call, refreshes, and confirms with the shared success notice", async () => {
	stubTestServer();
	const call = vi.fn(async () => ({
		data: { saved: true, issues: [] },
	}));
	const refresh = vi.fn(async () => {});
	expect(await performSave({ call, refresh, failureMessage: "Nope." })).toBe(
		true,
	);
	expect(call).toHaveBeenCalledTimes(1);
	expect(refresh).toHaveBeenCalledTimes(1);
	expect(published()).toContainEqual(
		expect.objectContaining({
			type: "success",
			id: "workspace-notice",
			description: "Changes saved.",
		}),
	);
});

it("reloads authoritative state on a rejection, then reports it", async () => {
	stubTestServer();
	const call = vi.fn(async () => ({
		data: {
			saved: false,
			issues: [{ severity: "error", message: "Choose an account." }],
		},
	}));
	const refresh = vi.fn(async () => {});
	expect(await performSave({ call, refresh, failureMessage: "Nope." })).toBe(
		false,
	);
	expect(refresh).toHaveBeenCalledTimes(1);
	expect(published()).toContainEqual(
		expect.objectContaining({
			type: "error",
			description: "Choose an account.",
		}),
	);
	expect(published()).not.toContainEqual(
		expect.objectContaining({ type: "success" }),
	);
});

it("surfaces the server issue code alongside its message", async () => {
	stubTestServer();
	const onRejected = vi.fn();
	const result = await performSave({
		call: async () => ({
			data: {
				saved: false,
				issues: [
					{
						code: "schedule.recurrence.weekdays.invalid",
						severity: "error",
						message:
							"The repeat days must include the first occurrence weekday.",
					},
				],
			},
		}),
		refresh: vi.fn(async () => {}),
		failureMessage: "Nope.",
		onRejected,
		suppressToast: true,
	});
	expect(result).toBe(false);
	expect(onRejected).toHaveBeenCalledWith(
		"The repeat days must include the first occurrence weekday. (schedule.recurrence.weekdays.invalid)",
	);
	expect(published()).not.toContainEqual(
		expect.objectContaining({ type: "success" }),
	);
});

it("reloads authoritative state on a transport failure, then reports it", async () => {
	stubTestServer();
	const refresh = vi.fn(async () => {});
	expect(
		await performSave({
			call: async () => {
				throw new Error("boom");
			},
			refresh,
			failureMessage: "Nope.",
		}),
	).toBe(false);
	expect(refresh).toHaveBeenCalledTimes(1);
	expect(published()).toContainEqual(
		expect.objectContaining({ type: "error", description: "boom" }),
	);
});

it("uses the recovery refresh when a rejection needs authoritative state", async () => {
	stubTestServer();
	const refresh = vi.fn(async () => {});
	const recover = vi.fn(async () => {});
	const result = await performSave({
		call: async () => ({
			data: {
				saved: false,
				issues: [{ severity: "error", message: "Choose an account." }],
			},
		}),
		refresh,
		recover,
		failureMessage: "Nope.",
	});
	expect(result).toBe(false);
	expect(recover).toHaveBeenCalledOnce();
	expect(refresh).not.toHaveBeenCalled();
});

it("uses the recovery refresh when a transport failure needs authoritative state", async () => {
	stubTestServer();
	const refresh = vi.fn(async () => {});
	const recover = vi.fn(async () => {});
	const result = await performSave({
		call: async () => {
			throw new Error("boom");
		},
		refresh,
		recover,
		failureMessage: "Nope.",
	});
	expect(result).toBe(false);
	expect(recover).toHaveBeenCalledOnce();
	expect(refresh).not.toHaveBeenCalled();
});

it("refuses saves before the workspace is ready", async () => {
	stubTestServer();
	suspendUserScope();
	const call = vi.fn(async () => ({ data: { saved: true } }));
	const refresh = vi.fn(async () => {});
	expect(await performSave({ call, refresh, failureMessage: "Nope." })).toBe(
		false,
	);
	expect(call).not.toHaveBeenCalled();
	expect(refresh).not.toHaveBeenCalled();
});

it("stays silent without refresh when the resource switches during the call", async () => {
	stubTestServer();
	const refresh = vi.fn(async () => {});
	const result = await performSave({
		call: async () => {
			suspendUserScope();
			return { data: { saved: true, issues: [] } };
		},
		refresh,
		failureMessage: "Nope.",
	});
	expect(result).toBe(false);
	expect(refresh).not.toHaveBeenCalled();
	expect(published()).toEqual([]);
});

it("marks a destructive write persisted before a failed refresh", async () => {
	stubTestServer();
	const onPersisted = vi.fn();
	const result = await performSave({
		call: async () => ({ data: { saved: true, issues: [] } }),
		refresh: async () => {
			expect(onPersisted).toHaveBeenCalledTimes(1);
			throw new Error("reload failed");
		},
		failureMessage: "Nope.",
		onPersisted,
	});
	expect(result).toBe(false);
	expect(onPersisted).toHaveBeenCalledTimes(1);
});

it("does not mark a rejected destructive write persisted", async () => {
	stubTestServer();
	const onPersisted = vi.fn();
	const result = await performSave({
		call: async () => ({
			data: {
				saved: false,
				issues: [{ severity: "error", message: "Still syncing." }],
			},
		}),
		refresh: vi.fn(async () => {}),
		failureMessage: "Nope.",
		onPersisted,
	});
	expect(result).toBe(false);
	expect(onPersisted).not.toHaveBeenCalled();
});

it("reports a saved-but-unconfirmed state when the reload fails", async () => {
	stubTestServer();
	const refresh = vi.fn(async () => {
		throw new Error("reload failed");
	});
	const result = await performSave({
		call: async () => ({ data: { saved: true, issues: [] } }),
		refresh,
		failureMessage: "Nope.",
	});
	expect(result).toBe(false);
	expect(published()).toContainEqual(
		expect.objectContaining({
			type: "error",
			description:
				"The change was saved, but the latest server data could not be reloaded. Retry the server request.",
		}),
	);
	expect(published()).not.toContainEqual(
		expect.objectContaining({ type: "success" }),
	);
});

it("stays silent without success when the resource switches during refresh", async () => {
	stubTestServer();
	const refresh = vi.fn(async () => {
		suspendUserScope();
	});
	const result = await performSave({
		call: async () => ({ data: { saved: true, issues: [] } }),
		refresh,
		failureMessage: "Nope.",
	});
	expect(result).toBe(false);
	expect(published()).toEqual([]);
});

it("runs one save at a time and exposes the active save to observers", async () => {
	stubTestServer();
	let release!: () => void;
	const gate = new Promise<void>((resolve) => {
		release = resolve;
	});
	const call = vi.fn(async () => {
		await gate;
		return { data: { saved: true, issues: [] } };
	});
	const refresh = vi.fn(async () => {});
	const saving = renderHook(() => useWorkspaceSaving());
	const first = performSave({ call, refresh, failureMessage: "Nope." });
	const second = performSave({ call, refresh, failureMessage: "Nope." });
	await expect(second).resolves.toBe(false);
	expect(call).toHaveBeenCalledTimes(1);
	expect(workspaceIsBusy()).toBe(true);
	await waitFor(() => expect(saving.result.current).toBe(true));
	release();
	await expect(first).resolves.toBe(true);
	expect(refresh).toHaveBeenCalledTimes(1);
	expect(workspaceIsBusy()).toBe(false);
	await waitFor(() => expect(saving.result.current).toBe(false));
});

it("records a 403 write error as read-only until reload", async () => {
	stubTestServer();
	const scope = getUserScope();
	serverQueryClient().setQueryData(userResourceKey("status", scope), {
		readOnly: false,
	});
	const readOnly = renderHook(() => useUserReadOnly());
	const writeError = renderHook(() => useWorkspaceWriteError());
	expect(readOnly.result.current).toBe(false);
	const result = await performSave({
		call: async () => {
			throw new ApiHttpError({ status: 403, message: "Forbidden" });
		},
		refresh: vi.fn(async () => {}),
		failureMessage: "Nope.",
	});
	expect(result).toBe(false);
	await waitFor(() =>
		expect(writeError.result.current).toMatchObject({ status: 403 }),
	);
	await waitFor(() => expect(readOnly.result.current).toBe(true));
	await reloadWorkspace();
	await waitFor(() => expect(writeError.result.current).toBeNull());
	await waitFor(() => expect(readOnly.result.current).toBe(false));
});
