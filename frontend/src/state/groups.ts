import { useMutation, useQuery } from "@tanstack/react-query";
import { getUserScope } from "@/auth/resourceScope.ts";
import { useUserScope } from "./useUserScope.ts";
import {
	acceptInvite,
	createGroup,
	createInvite,
	deleteGroup,
	getGroup,
	leaveGroup,
	listGroups,
	listInvites,
	removeMember,
	revokeInvite,
	updateMemberRole,
	type GroupRole,
} from "@/pages/groupsApi.ts";
import { assertCurrentScope, scopedQueryFn } from "./scopedState.ts";
import { serverQueryClient } from "./serverQuery.ts";
import { refreshSharingViews, sharingPolicyKey } from "./sharing.ts";

/**
 * Group queries keyed by user scope and selected group. Each selected group
 * owns its detail/invite cache entries, so a late response for group A
 * resolves into A's entry and never overwrites the selected group B. The
 * page reads only the selected entry and holds no mirrored detail state.
 */

export const groupsKey = (scope = getUserScope()) =>
	["user-resources", scope.key, "groups"] as const;

export const groupDetailKey = (groupId: string, scope = getUserScope()) =>
	["user-resources", scope.key, "group-detail", groupId] as const;

export const groupInvitesKey = (groupId: string, scope = getUserScope()) =>
	["user-resources", scope.key, "group-invites", groupId] as const;

export function useGroups() {
	const scope = useUserScope();
	return useQuery(
		{
			queryKey: groupsKey(scope),
			enabled: scope.status === "ready",
			queryFn: scopedQueryFn({
				scope,
				fetch: async (signal) => listGroups(signal),
			}),
		},
		serverQueryClient(),
	);
}

export function useGroupDetail(groupId: string | null) {
	const scope = useUserScope();
	return useQuery(
		{
			queryKey: groupDetailKey(groupId ?? "none", scope),
			enabled: scope.status === "ready" && groupId != null,
			queryFn: scopedQueryFn({
				scope,
				fetch: async (signal) => getGroup(groupId as string, signal),
			}),
		},
		serverQueryClient(),
	);
}

/** Invites resolve only for owners/admins; members never fetch them. */
export function useGroupInvites(
	groupId: string | null,
	role: GroupRole | null,
) {
	const scope = useUserScope();
	const canManage = role === "owner" || role === "admin";
	return useQuery(
		{
			queryKey: groupInvitesKey(groupId ?? "none", scope),
			enabled: scope.status === "ready" && groupId != null && canManage,
			queryFn: scopedQueryFn({
				scope,
				fetch: async (signal) => listInvites(groupId as string, signal),
			}),
		},
		serverQueryClient(),
	);
}

function invalidateGroups(scope: ReturnType<typeof getUserScope>) {
	const cache = serverQueryClient();
	if (scope !== getUserScope()) return Promise.resolve();
	return cache.invalidateQueries({ queryKey: groupsKey(scope) });
}

function invalidateGroup(
	scope: ReturnType<typeof getUserScope>,
	groupId: string,
) {
	const cache = serverQueryClient();
	if (scope !== getUserScope()) return Promise.resolve();
	return cache.invalidateQueries({ queryKey: groupDetailKey(groupId, scope) });
}

function invalidateInvites(
	scope: ReturnType<typeof getUserScope>,
	groupId: string,
) {
	const cache = serverQueryClient();
	if (scope !== getUserScope()) return Promise.resolve();
	return cache.invalidateQueries({
		queryKey: groupInvitesKey(groupId, scope),
	});
}

export function useCreateGroup() {
	const scope = useUserScope();
	const cache = serverQueryClient();
	return useMutation(
		{
			mutationKey: ["group-write", scope.key, "create"],
			retry: false,
			mutationFn: async (name: string) => {
				assertCurrentScope(scope);
				const result = await createGroup(name);
				assertCurrentScope(scope);
				return result;
			},
			onSuccess: async () => {
				await invalidateGroups(scope);
			},
		},
		cache,
	);
}

export function useJoinGroup() {
	const scope = useUserScope();
	const cache = serverQueryClient();
	return useMutation(
		{
			mutationKey: ["group-write", scope.key, "join"],
			retry: false,
			mutationFn: async (code: string) => {
				assertCurrentScope(scope);
				const result = await acceptInvite(code);
				assertCurrentScope(scope);
				return result;
			},
			onSuccess: async (group) => {
				await invalidateGroups(scope);
				await refreshSharingViews(scope, group.id);
			},
		},
		cache,
	);
}

export function useLeaveGroup() {
	const scope = useUserScope();
	const cache = serverQueryClient();
	return useMutation(
		{
			mutationKey: ["group-write", scope.key, "leave"],
			retry: false,
			mutationFn: async (groupId: string) => {
				assertCurrentScope(scope);
				await leaveGroup(groupId);
				assertCurrentScope(scope);
				return groupId;
			},
			onSuccess: async (groupId) => {
				if (scope !== getUserScope()) return;
				cache.removeQueries({ queryKey: groupDetailKey(groupId, scope) });
				cache.removeQueries({ queryKey: groupInvitesKey(groupId, scope) });
				cache.removeQueries({ queryKey: sharingPolicyKey(groupId, scope) });
				await invalidateGroups(scope);
				await refreshSharingViews(scope, groupId);
			},
		},
		cache,
	);
}

export function useDeleteGroup() {
	const scope = useUserScope();
	const cache = serverQueryClient();
	return useMutation(
		{
			mutationKey: ["group-write", scope.key, "delete"],
			retry: false,
			mutationFn: async (groupId: string) => {
				assertCurrentScope(scope);
				await deleteGroup(groupId);
				assertCurrentScope(scope);
				return groupId;
			},
			onSuccess: async (groupId) => {
				if (scope !== getUserScope()) return;
				cache.removeQueries({ queryKey: groupDetailKey(groupId, scope) });
				cache.removeQueries({ queryKey: groupInvitesKey(groupId, scope) });
				cache.removeQueries({ queryKey: sharingPolicyKey(groupId, scope) });
				await invalidateGroups(scope);
				await refreshSharingViews(scope, groupId);
			},
		},
		cache,
	);
}

export function useUpdateMemberRole() {
	const scope = useUserScope();
	const cache = serverQueryClient();
	return useMutation(
		{
			mutationKey: ["group-write", scope.key, "member-role"],
			retry: false,
			mutationFn: async ({
				groupId,
				accountId,
				role,
			}: {
				groupId: string;
				accountId: string;
				role: GroupRole;
			}) => {
				assertCurrentScope(scope);
				await updateMemberRole(groupId, accountId, role);
				assertCurrentScope(scope);
				return groupId;
			},
			onSuccess: async (groupId) => {
				await invalidateGroup(scope, groupId);
				await invalidateGroups(scope);
				await refreshSharingViews(scope, groupId);
			},
		},
		cache,
	);
}

export function useRemoveMember() {
	const scope = useUserScope();
	const cache = serverQueryClient();
	return useMutation(
		{
			mutationKey: ["group-write", scope.key, "member-remove"],
			retry: false,
			mutationFn: async ({
				groupId,
				accountId,
			}: {
				groupId: string;
				accountId: string;
			}) => {
				assertCurrentScope(scope);
				await removeMember(groupId, accountId);
				assertCurrentScope(scope);
				return groupId;
			},
			onSuccess: async (groupId) => {
				await invalidateGroup(scope, groupId);
				await invalidateGroups(scope);
				await refreshSharingViews(scope, groupId);
			},
		},
		cache,
	);
}

export function useCreateInvite() {
	const scope = useUserScope();
	const cache = serverQueryClient();
	return useMutation(
		{
			mutationKey: ["group-write", scope.key, "invite-create"],
			retry: false,
			mutationFn: async (groupId: string) => {
				assertCurrentScope(scope);
				const result = await createInvite(groupId);
				assertCurrentScope(scope);
				return { groupId, ...result };
			},
			onSuccess: async ({ groupId }) => {
				await invalidateInvites(scope, groupId);
			},
		},
		cache,
	);
}

export function useRevokeInvite() {
	const scope = useUserScope();
	const cache = serverQueryClient();
	return useMutation(
		{
			mutationKey: ["group-write", scope.key, "invite-revoke"],
			retry: false,
			mutationFn: async ({
				groupId,
				inviteId,
			}: {
				groupId: string;
				inviteId: string;
			}) => {
				assertCurrentScope(scope);
				await revokeInvite(groupId, inviteId);
				assertCurrentScope(scope);
				return groupId;
			},
			onSuccess: async (groupId) => {
				await invalidateInvites(scope, groupId);
			},
		},
		cache,
	);
}
