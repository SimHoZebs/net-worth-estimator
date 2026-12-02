import { getUserScope, type UserScope } from "@/auth/resourceScope.ts";
import {
	financialQueryFilter,
	serverQueryClient,
} from "@/state/serverQuery.ts";
import {
	getServerStatus,
	reloadWorkspace,
	userResourceKey,
} from "@/state/workspaceResources.ts";

function evictServerStatus(scope: UserScope): void {
	serverQueryClient().removeQueries({
		queryKey: userResourceKey("status", scope),
	});
}

// Last sync stamp whose refresh completed, per scope. Unlike the status
// query entry (which failures evict so the next poll re-evaluates), this
// baseline survives eviction so a failed reload still retries when the
// fetched stamp equals the evicted one — notably the never-synced null
// stamp. It never drives change detection on its own; the status query does.
const appliedSyncStamps = new Map<string, string | null>();

export function getAppliedSyncStamp(
	scope: UserScope,
): string | null | undefined {
	return appliedSyncStamps.get(scope.key);
}

function setAppliedSyncStamp(
	scope: UserScope,
	lastSyncAt: string | null,
): void {
	appliedSyncStamps.set(scope.key, lastSyncAt);
}

/** Remember the currently observed stamp as the applied baseline, once per
 * scope. Later polls fall back to it when failures evicted the status entry,
 * so the pre-fetch stamp is never lost. */
export function seedAppliedSyncStamp(scope: UserScope): void {
	if (appliedSyncStamps.has(scope.key)) return;
	appliedSyncStamps.set(scope.key, getServerStatus(scope)?.lastSyncAt ?? null);
}

/** Test hook: keeps applied sync stamps from leaking between cases. */
export function resetSyncWorkspaceRefresh(): void {
	appliedSyncStamps.clear();
}

// Shared refresh for sync changes: reload the workspace and, only on a
// confirmed fresh model, refresh this scope's financial calculations. The
// applied baseline is the status query itself: callers compare the
// pre-poll stamp against the fetched stamp, and a newer stamp landing
// mid-refresh evicts the status entry so the next poll re-evaluates instead
// of trusting this refresh for the newer stamp. Both the manual sync action
// and the scheduled monitor own their trigger; this helper owns only the
// refresh. It never starts a manual sync. The reload owner reports its
// scoped model result explicitly, so a failed model GET evicts the status
// entry (and leaves financial calculations untouched) and a later poll
// retries the same stamp.
export async function refreshWorkspaceAfterSync(
	scope: UserScope = getUserScope(),
	targetLastSyncAt?: string | null,
): Promise<boolean> {
	if (scope.status !== "ready" || scope !== getUserScope()) return false;
	// The stamp this refresh applies for: captured up front so a newer stamp
	// landing mid-refresh gets its own later cycle instead of being marked
	// without its model refresh. An unknown entry stamp skips the post-check.
	const knownTarget =
		targetLastSyncAt !== undefined
			? targetLastSyncAt
			: getServerStatus(scope)?.lastSyncAt;
	const target = knownTarget ?? null;
	const cache = serverQueryClient();
	try {
		const modelOk = await reloadWorkspace();
		if (scope !== getUserScope()) return false;
		if (!modelOk) {
			if (scope === getUserScope()) evictServerStatus(scope);
			return false;
		}
		const filter = financialQueryFilter(scope.key);
		await cache.invalidateQueries({ ...filter, refetchType: "none" });
		if (scope !== getUserScope()) return false;
		await cache.refetchQueries({ ...filter, type: "active", stale: true });
		if (scope !== getUserScope()) return false;
		setAppliedSyncStamp(scope, target);
		if (
			knownTarget !== undefined &&
			getServerStatus(scope)?.lastSyncAt !== target
		) {
			if (scope === getUserScope()) evictServerStatus(scope);
		}
		return true;
	} catch {
		if (scope === getUserScope()) evictServerStatus(scope);
		return false;
	}
}
