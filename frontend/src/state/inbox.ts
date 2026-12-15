import { useMutation, useQuery } from "@tanstack/react-query";
import { getUserScope } from "@/auth/resourceScope.ts";
import { useUserScope } from "./useUserScope.ts";
import {
	acceptInboxShare,
	declineInboxShare,
	listInbox,
	readInboxPendingCount,
	type InboxFilter,
} from "@/pages/inboxApi.ts";
import { assertCurrentScope, scopedQueryFn } from "./scopedState.ts";
import { serverQueryClient } from "./serverQuery.ts";

/**
 * Inbox queries keyed by user scope and status filter. Mutations invalidate
 * every view and the sidebar count together. Mutations never retry: every
 * inbox mutation is server-idempotent, so a retry would only return an
 * already-recorded decision.
 */

export const inboxKey = (status: InboxFilter, scope = getUserScope()) =>
	["user-resources", scope.key, "inbox", status] as const;

/** Count-only key stays under the inbox prefix so mutations invalidate it. */
export const inboxPendingKey = (scope = getUserScope()) =>
	["user-resources", scope.key, "inbox", "pending-count"] as const;

export function useInbox(status: InboxFilter) {
	const scope = useUserScope();
	return useQuery(
		{
			queryKey: inboxKey(status, scope),
			enabled: scope.status === "ready",
			queryFn: scopedQueryFn({
				scope,
				fetch: async (signal) => listInbox(status, signal),
			}),
		},
		serverQueryClient(),
	);
}

/** Every pending share contributes to the badge, whatever view is showing. */
export function useInboxPendingCount() {
	const scope = useUserScope();
	return useQuery(
		{
			queryKey: inboxPendingKey(scope),
			enabled: scope.status === "ready",
			queryFn: scopedQueryFn({
				scope,
				fetch: async (signal) => readInboxPendingCount(signal),
			}),
		},
		serverQueryClient(),
	);
}

function invalidateInbox(scope: ReturnType<typeof getUserScope>) {
	const cache = serverQueryClient();
	if (scope !== getUserScope()) return Promise.resolve();
	return cache.invalidateQueries({
		queryKey: ["user-resources", scope.key, "inbox"],
	});
}

export type InboxShareTarget = {
	ownerUserId: string;
	transactionId: string;
};

function useInboxMutation(
	name: string,
	mutationFn: (target: InboxShareTarget) => Promise<unknown>,
) {
	const scope = useUserScope();
	const cache = serverQueryClient();
	return useMutation(
		{
			mutationKey: ["inbox-write", scope.key, name],
			retry: false,
			mutationFn: async (target: InboxShareTarget) => {
				assertCurrentScope(scope);
				const result = await mutationFn(target);
				assertCurrentScope(scope);
				return result;
			},
			onSuccess: async () => {
				await invalidateInbox(scope);
			},
		},
		cache,
	);
}

export function useAcceptInboxShare() {
	return useInboxMutation("accept", ({ ownerUserId, transactionId }) =>
		acceptInboxShare(ownerUserId, transactionId),
	);
}

export function useDeclineInboxShare() {
	return useInboxMutation("decline", ({ ownerUserId, transactionId }) =>
		declineInboxShare(ownerUserId, transactionId),
	);
}
