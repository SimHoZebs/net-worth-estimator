import { useMutation, useQuery } from "@tanstack/react-query";
import {
	dismissAccountClassification,
	dismissAccountClassificationBatch,
	listAccountClassificationNotices,
} from "@/api/generated/endpoints.ts";
import type { AccountClassificationNotice } from "@/api/generated/model/accountClassificationNotice.ts";
import type { AccountKind } from "@/api/contracts.ts";
import { UserScopeError } from "@/api/scopedRequest.ts";
import { getUserScope } from "@/auth/resourceScope.ts";
import { persistSyncedAccountKind, syncedKindError } from "./accountKind.ts";
import { serverQueryClient } from "./serverQuery.ts";
import { useUserScope } from "./useUserScope.ts";
import {
	getAccountBalances,
	reloadWorkspace,
	useAccountBalances,
} from "./workspaceResources.ts";

/**
 * Automatic account classification notices, keyed by user scope like every
 * other user resource. Dismissing a notice only hides it; switching its
 * kind changes the account kind. The generated revert endpoint stays
 * available server-side even though the Inbox no longer offers Undo.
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

/**
 * Switches one noticed account to the kind the owner picked in the notice
 * picker, through the same synced-kind write the account editors use: the
 * ordinary account update closes the classification as corrected and flips
 * kind provenance to the owner in the store. Refusals throw an Error
 * carrying the owner-ready message (the synced-kind balance guard, or the
 * server rejection such as live statement allocations) so the notice can
 * stay in place and show why nothing changed; the shared save toasts stay
 * suppressed because the notice owns its own confirmation.
 */
export async function switchAccountClassificationKind(
	notice: Pick<
		AccountClassificationNotice,
		"accountId" | "accountName" | "enabled" | "color"
	>,
	kind: AccountKind,
): Promise<void> {
	const row = getAccountBalances()?.accounts.find(
		(row) => row.id === notice.accountId,
	);
	if (!row)
		throw new Error(
			"The account could not be loaded yet. Try again in a moment.",
		);
	const contradiction = syncedKindError(row.balance, kind);
	if (contradiction) throw new Error(contradiction);
	let rejection: string | null = null;
	const ok = await persistSyncedAccountKind(
		{
			id: notice.accountId,
			name: row.name || notice.accountName,
			enabled: notice.enabled,
			color: notice.color ?? row.color ?? null,
		},
		kind,
		undefined,
		undefined,
		{
			suppressToast: true,
			successMessage: false,
			onRejected: (message) => {
				rejection = message;
			},
		},
	);
	if (!ok)
		throw new Error(rejection ?? "The account kind could not be changed.");
}

export function useSwitchAccountClassificationKind() {
	const scope = useUserScope();
	const cache = serverQueryClient();
	// The synced-kind write reads the balances cache for the account row
	// and its bounds. Mounting the query here loads that cache even when
	// the owner lands directly on the Inbox Activity tab.
	useAccountBalances();
	return useMutation(
		{
			mutationKey: ["account-classification-write", scope.key, "switch-kind"],
			retry: false,
			mutationFn: async ({
				notice,
				kind,
			}: {
				notice: AccountClassificationNotice;
				kind: AccountKind;
			}) => {
				if (scope !== getUserScope() || scope.status !== "ready")
					throw new UserScopeError();
				await switchAccountClassificationKind(notice, kind);
				if (scope !== getUserScope()) throw new UserScopeError();
			},
			onSuccess: async () => {
				if (scope !== getUserScope()) return;
				await cache.invalidateQueries({
					queryKey: accountClassificationNoticesKey(scope),
				});
			},
		},
		cache,
	);
}
