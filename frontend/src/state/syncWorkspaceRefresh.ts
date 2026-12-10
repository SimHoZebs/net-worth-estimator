import { getUserScope, type UserScope } from "@/auth/resourceScope.ts";
import type { ServerStatus } from "@/api/index.ts";
import {
	financialQueryFilter,
	serverQueryClient,
} from "@/state/serverQuery.ts";
import {
	getServerStatus,
	reloadWorkspace,
	userResourceKey,
} from "@/state/workspaceResources.ts";

function restoreServerStatus(
	scope: UserScope,
	snapshot: ServerStatus | undefined,
): void {
	if (scope !== getUserScope()) return;
	const cache = serverQueryClient();
	const key = userResourceKey("status", scope);
	if (snapshot === undefined) cache.removeQueries({ queryKey: key });
	else cache.setQueryData(key, snapshot);
}

// Shared refresh for sync changes: reload the workspace and, only on a
// confirmed fresh model, refresh this scope's financial calculations.
// The status query cache is the only store of the last-sync stamp: this
// refresh captures the pre-reload status snapshot up front (the entry
// cache, unless the caller that observed the change supplies the status
// from before its own poll fetch updated the cache) and restores that
// snapshot when a required-row reload fails or the stamp changes
// mid-refresh, so a failed reload never publishes the new stamp as
// applied and the next poll retries the same stamp. On a confirmed
// reload the freshly fetched status stays, which is also what keeps the
// following monitor poll from reloading a manual sync twice. Both the
// manual sync action and the scheduled monitor own their trigger; this
// helper owns only the refresh. It never starts a manual sync.
export async function refreshWorkspaceAfterSync(
	scope: UserScope = getUserScope(),
	targetLastSyncAt?: string | null,
	preReloadStatus?: ServerStatus | null,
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
	// Pre-reload snapshot: the status this refresh must restore on failure
	// or a mid-refresh stamp change. A caller-supplied snapshot (the
	// monitor's pre-poll status, or the manual sync's status from before
	// its status refetch) wins; otherwise the entry cache is the snapshot.
	// Supporting `null` lets a caller that observed an empty cache restore
	// that absence instead of the stamp the reload is about to publish.
	const snapshot =
		preReloadStatus !== undefined
			? (preReloadStatus ?? undefined)
			: getServerStatus(scope);
	const cache = serverQueryClient();
	try {
		const modelOk = await reloadWorkspace();
		if (scope !== getUserScope()) return false;
		if (!modelOk) {
			restoreServerStatus(scope, snapshot);
			return false;
		}
		const filter = financialQueryFilter(scope.key);
		await cache.invalidateQueries({ ...filter, refetchType: "none" });
		if (scope !== getUserScope()) return false;
		await cache.refetchQueries({ ...filter, type: "active", stale: true });
		if (scope !== getUserScope()) return false;
		if (
			knownTarget !== undefined &&
			getServerStatus(scope)?.lastSyncAt !== target
		) {
			// A newer stamp landed mid-refresh: restore the snapshot so the
			// next poll retries the newer stamp instead of trusting this
			// refresh for it.
			restoreServerStatus(scope, snapshot);
		}
		return true;
	} catch {
		restoreServerStatus(scope, snapshot);
		return false;
	}
}
