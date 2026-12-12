import { useMutation, useQuery } from "@tanstack/react-query";
import {
	dismissAccountClassification,
	dismissAccountClassificationBatch,
	listAccountClassificationNotices,
	revertAccountClassification,
} from "@/api/generated/endpoints.ts";
import { UserScopeError } from "@/api/scopedRequest.ts";
import { getUserScope } from "@/auth/resourceScope.ts";
import { serverQueryClient } from "./serverQuery.ts";
import { useUserScope } from "./useUserScope.ts";
import { reloadWorkspace } from "./workspaceResources.ts";

/**
 * Automatic account classification notices, keyed by user scope like every
 * other user resource. Dismissing a notice only hides it; reverting one
 * changes the account kind, so it also reloads the workspace.
 */

export const accountClassificationNoticesKey = (scope = getUserScope()) =>
	["user-resources", scope.key, "account-classification-notices"] as const;

export function useAccountClassificationNotices() {
	const scope = useUserScope();
	return useQuery(
		{
			queryKey: accountClassificationNoticesKey(scope),
			enabled: scope.status === "ready",
			queryFn: async ({ signal }) => {
				const result = (await listAccountClassificationNotices({ signal }))
					.data;
				if (scope !== getUserScope()) throw new UserScopeError();
				return result.batches ?? [];
			},
		},
		serverQueryClient(),
	);
}

function useClassificationMutation(
	name: string,
	mutationFn: (target: string) => Promise<unknown>,
	reload: boolean,
) {
	const scope = useUserScope();
	const cache = serverQueryClient();
	return useMutation(
		{
			mutationKey: ["account-classification-write", scope.key, name],
			retry: false,
			mutationFn: async (target: string) => {
				if (scope !== getUserScope() || scope.status !== "ready")
					throw new UserScopeError();
				const result = await mutationFn(target);
				if (scope !== getUserScope()) throw new UserScopeError();
				return result;
			},
			onSuccess: async () => {
				if (scope !== getUserScope()) return;
				await cache.invalidateQueries({
					queryKey: accountClassificationNoticesKey(scope),
				});
				if (reload) await reloadWorkspace();
			},
		},
		cache,
	);
}

export function useDismissAccountClassification() {
	return useClassificationMutation(
		"dismiss",
		async (id) => (await dismissAccountClassification(id)).data,
		false,
	);
}

export function useDismissAccountClassificationBatch() {
	return useClassificationMutation(
		"dismiss-batch",
		async (syncBatchId) =>
			(await dismissAccountClassificationBatch(syncBatchId)).data,
		false,
	);
}

export function useRevertAccountClassification() {
	return useClassificationMutation(
		"revert",
		async (id) => (await revertAccountClassification(id)).data,
		true,
	);
}
