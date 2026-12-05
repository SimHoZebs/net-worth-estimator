import { useQueryClient } from "@tanstack/react-query";
import { useCallback, useSyncExternalStore } from "react";
import type { AnalysisStatus } from "@/api/generated/model/analysisStatus.ts";
import { useAnalyses } from "./analyses.ts";
import { useUserScope } from "./useUserScope.ts";

/** Analysis states that mean work is waiting or in progress. */
export function analysisIsActive(status: AnalysisStatus): boolean {
	return status.state === "queued" || status.state === "running";
}

/** Whether a query of one projection kind is in flight for the current
 * user, read from the shared cache without starting a request. */
function useProjectionFetching(
	kind: "deterministic-projection" | "stochastic-projection",
): boolean {
	const client = useQueryClient();
	const scope = useUserScope();
	const subscribe = useCallback(
		(notify: () => void) => client.getQueryCache().subscribe(notify),
		[client],
	);
	const snapshot = useCallback(() => {
		return (
			client.getQueryCache().findAll({
				queryKey: [kind, scope.key],
				fetchStatus: "fetching",
			}).length > 0
		);
	}, [client, kind, scope.key]);
	return useSyncExternalStore(subscribe, snapshot);
}

/**
 * Live work for the current user. Analysis status comes from the existing
 * passive `/v1/analyses` read. Projection and range work, which computes the
 * enabled evaluations, comes from the shared query cache in this browser, so
 * reading it never starts a calculation. Those queries run only while a page
 * that shows them is mounted.
 */
export function useWorkspaceActivity() {
	const analyses = useAnalyses();
	const projectionRunning = useProjectionFetching("deterministic-projection");
	const rangesRunning = useProjectionFetching("stochastic-projection");
	const statuses = analyses.data?.analyses ?? [];
	const activeAnalyses = statuses.filter(analysisIsActive).length;
	// Queued work can wait on a later trigger, so only running work spins.
	const analysisRunning = statuses.some((status) => status.state === "running");
	return {
		analyses,
		statuses,
		activeAnalyses,
		projectionRunning,
		rangesRunning,
		running: analysisRunning || projectionRunning || rangesRunning,
	};
}
