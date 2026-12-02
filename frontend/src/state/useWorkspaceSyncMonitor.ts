import { useEffect, useRef, useSyncExternalStore } from "react";
import { getUserScope, subscribeUserScope } from "@/auth/resourceScope.ts";
import { serverQueryClient } from "@/state/serverQuery.ts";
import { syncLinksKey } from "@/state/syncSettings.ts";
import {
	getAppliedSyncStamp,
	refreshWorkspaceAfterSync,
	seedAppliedSyncStamp,
} from "@/state/syncWorkspaceRefresh.ts";
import {
	getServerStatus,
	statusOptions,
	workspaceIsBusy,
	userResourceKey,
} from "@/state/workspaceResources.ts";

export function useWorkspaceSyncMonitor(enabled: boolean): void {
	// Subscribe directly to the user scope so a ready-to-ready user switch
	// re-runs the effect without requiring the caller to rerender.
	const scope = useSyncExternalStore(subscribeUserScope, getUserScope);
	const scopeKey = scope.status === "ready" ? scope.key : "pending";
	// Reentrancy guard for the poll below. A ref survives effect re-runs, so
	// the in-flight check's finally clears it after a scope switch instead
	// of leaving a stale guard for the new scope.
	const checking = useRef(false);
	useEffect(() => {
		if (!enabled) return;
		const active = getUserScope();
		if (active.status !== "ready") return;
		const cache = serverQueryClient();
		// Effect-local lifecycle: cleanup on disable, unmount, or scope change
		// cancels in-flight work so it can never apply to a new scope. The
		// token is one object per run so the cleanup cancels exactly this
		// run's in-flight check.
		const lifecycle = { cancelled: false };
		const check = async () => {
			if (lifecycle.cancelled || checking.current) return;
			const current = getUserScope();
			if (current.status !== "ready" || current !== active) return;
			if (document.visibilityState === "hidden") return;
			// The applied baseline is the status query itself: compare the
			// pre-poll stamp against the fetched stamp. A manual sync's
			// explicit refresh already applied the workspace, so the later
			// poll with an already-refreshed status sees no change and does
			// not reload twice. When failures evicted the status entry, fall
			// back to the applied baseline that survives eviction, so a
			// fetched stamp equal to the evicted one (notably the
			// never-synced null stamp) still retries instead of skipping.
			seedAppliedSyncStamp(current);
			const cached = getServerStatus(current)?.lastSyncAt;
			const previous = cached ?? getAppliedSyncStamp(current) ?? null;
			// While the workspace is busy a poll retains its baseline instead
			// of consuming the change, so a later poll retries it.
			if (workspaceIsBusy()) return;
			if (cache.isFetching({ queryKey: userResourceKey("status", current) }))
				return;
			checking.current = true;
			try {
				const status = await cache
					.fetchQuery({
						...statusOptions(current),
						staleTime: 0,
					})
					.catch(() => null);
				if (
					lifecycle.cancelled ||
					!status ||
					current !== active ||
					current !== getUserScope()
				)
					return;
				// A failed poll retains Query's last good data.
				const next = status.lastSyncAt ?? null;
				if (next === previous) return;
				if (workspaceIsBusy()) {
					// The fetched stamp already sits in the shared cache, so
					// evict the status entry: the next poll must retry the
					// change instead of comparing the fresh cache against
					// itself.
					cache.removeQueries({
						queryKey: userResourceKey("status", current),
					});
					return;
				}
				const refreshed = await refreshWorkspaceAfterSync(current, next);
				if (!refreshed) return;
				// Account links resolve outside the workspace reload: without
				// this, newly provisioned bank accounts stay out of the synced
				// list (and link menus) until a manual sync or remount. Only
				// mounted observers refetch, so idle pages pay nothing.
				if (current === getUserScope()) {
					await cache.invalidateQueries({
						queryKey: syncLinksKey(current),
						refetchType: "active",
					});
				}
			} finally {
				checking.current = false;
			}
		};
		const onResume = () => void check();
		const timer = window.setInterval(onResume, 60_000);
		window.addEventListener("online", onResume);
		document.addEventListener("visibilitychange", onResume);
		return () => {
			lifecycle.cancelled = true;
			window.clearInterval(timer);
			window.removeEventListener("online", onResume);
			document.removeEventListener("visibilitychange", onResume);
		};
	}, [enabled, scopeKey]);
}
