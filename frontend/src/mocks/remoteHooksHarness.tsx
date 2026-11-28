import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
	act,
	cleanup,
	renderHook as renderHookRTL,
	waitFor,
} from "@testing-library/react";
import {
	createElement,
	Fragment,
	StrictMode,
	useMemo,
	type ReactNode,
} from "react";
import { expect, vi } from "vitest";
import { setupToastSpy, type ToastRecord } from "./toastSpy.ts";
export { setupToastSpy, type ToastRecord };
import {
	acceptUserScope,
	canonicalApiBaseUrl,
	suspendUserScope,
} from "../auth/resourceScope.ts";
import { toast } from "../components/ui/toast.tsx";
import { ApiHttpError, type FinancialModel } from "../api/index.ts";
import {
	resetServerQueryCache,
	serverQueryClient,
} from "../state/serverQuery.ts";
import { useUserScope } from "../state/useUserScope.ts";
import { useWorkspaceSyncMonitor } from "../state/useWorkspaceSyncMonitor.ts";
import { useSavedAccounts } from "../state/savedState.ts";
import {
	presetsOptions,
	reloadWorkspace,
	statusOptions,
	useAmountPresets,
	useServerStatus,
	userResourceKey,
} from "../state/workspaceResources.ts";
import {
	importServerModel,
	useWorkspaceSaving,
	useWorkspaceWriteError,
} from "../state/workspaceWrites.ts";
import { GUEST_USER_ID, GUEST_USER_SUBJECT } from "./resource.ts";

/* Mirrors the app's startup activation so hook tests exercise the same
 * verified-scope gate without mounting the whole workspace. */
export function useWorkspaceQueries(): void {
	const enabled = useUserScope().status === "ready";
	useServerStatus({ enabled });
	useWorkspaceSyncMonitor(enabled);
}

/* Test observations read canonical saved state. Presets activate their query
 * here because production starts it when the amounts view mounts. */
export function useRemoteWorkspace() {
	useWorkspaceQueries();
	const enabled = useUserScope().status === "ready";
	const status = useServerStatus();
	const presets = useAmountPresets({ enabled });
	const mutationError = useWorkspaceWriteError();
	const saving = useWorkspaceSaving();
	const savedAccounts = useSavedAccounts();
	const model = useMemo(
		() => (status.data?.hasModel ? { accounts: savedAccounts ?? [] } : null),
		[status.data?.hasModel, savedAccounts],
	);
	const error =
		(mutationError instanceof Error ? mutationError.message : null) ??
		status.error?.message ??
		(status.data && !status.data.hasModel
			? "The server has no financial model to display."
			: null);
	return {
		serverModel: model,
		savedAccounts,
		serverPresets: presets.data ?? null,
		presetError: presets.error?.message ?? null,
		status: status.data ?? null,
		error,
		loading: status.isFetching,
		saving,
		readOnly: Boolean(
			status.data?.readOnly ||
			(mutationError instanceof ApiHttpError && mutationError.status === 403),
		),
		authRequired:
			mutationError instanceof ApiHttpError && mutationError.status === 401,
		retry: () => reloadWorkspace(),
		importServerModel: (next: FinancialModel) => importServerModel(next),
		refreshPresets: async () => {
			await serverQueryClient().invalidateQueries({
				queryKey: userResourceKey("presets"),
				refetchType: "none",
			});
			await serverQueryClient()
				.fetchQuery(presetsOptions())
				.catch(() => {});
		},
		refreshStatus: async () => {
			await serverQueryClient().fetchQuery({
				...statusOptions(),
				staleTime: 0,
			});
		},
	};
}

export interface Rendered<T> {
	result: () => T;
	settle: () => Promise<void>;
	unmount: () => void;
	rerender: () => void;
}

function Passthrough({ children }: { children: ReactNode }) {
	return createElement(Fragment, null, children);
}

export function renderHook<T>(callback: () => T): Rendered<T> {
	return renderHookWith(callback, { strictMode: false });
}

/* React's development double-mount runs mount effects, tears them down, and
 * runs them again. `strictMode` reproduces that cleanup path. */
export function renderHookWith<T>(
	callback: () => T,
	options: { strictMode: boolean },
): Rendered<T> {
	// Deterministic queries use this local cache. Scenario queries share the
	// server cache, which afterEach resets between cases.
	const client = new QueryClient({
		defaultOptions: { queries: { retry: false } },
	});
	function Wrapper({ children }: { children: ReactNode }) {
		const tree = createElement(QueryClientProvider, { client }, children);
		return options.strictMode
			? createElement(StrictMode, null, tree)
			: createElement(Passthrough, null, tree);
	}
	const rendered = renderHookRTL(callback, {
		wrapper: Wrapper,
		reactStrictMode: options.strictMode,
	});
	return {
		result: () => rendered.result.current,
		settle: async () => {
			await waitFor(() =>
				expect(
					serverQueryClient().isFetching({
						queryKey: userResourceKey("status"),
					}),
				).toBe(0),
			);
			await act(async () => {
				await new Promise((resolve) => setTimeout(resolve, 0));
			});
		},
		unmount: () => rendered.unmount(),
		rerender: () => rendered.rerender(),
	};
}

/* One verified guest scope per test, plus a fresh server query cache. */
export function setupRemoteScope(): void {
	acceptUserScope(
		{
			apiBaseUrl: canonicalApiBaseUrl(""),
			resource: {
				id: GUEST_USER_ID,
				permissions: ["user:read", "user:project"],
			},
			subject: GUEST_USER_SUBJECT,
		},
		suspendUserScope(),
	);
}

/** Toast recorder plus the verified guest scope for one remote-state test. */
export function setupRemoteHarness() {
	const spy = setupToastSpy();
	setupRemoteScope();
	return spy;
}

export function teardownRemoteHarness(): void {
	cleanup();
	vi.useRealTimers();
	vi.unstubAllGlobals();
	resetServerQueryCache();
	toast.close();
}
