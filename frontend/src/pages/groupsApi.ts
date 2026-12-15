import {
	acceptInvite as acceptInviteRequest,
	createGroup as createGroupRequest,
	createInvite as createInviteRequest,
	deleteGroup as deleteGroupRequest,
	getGroup as getGroupRequest,
	leaveGroup as leaveGroupRequest,
	listGroups as listGroupsRequest,
	listInvites as listInvitesRequest,
	removeMember as removeMemberRequest,
	revokeInvite as revokeInviteRequest,
	updateMemberRole as updateMemberRoleRequest,
} from "@/api/generated/endpoints.ts";
import type {
	Group as GeneratedGroup,
	GroupInvite as GeneratedGroupInvite,
	GroupMember as GeneratedGroupMember,
	GroupRole as GeneratedGroupRole,
} from "@/api/generated/model/index.ts";

// DTOs and transport come from the generated client; these wrappers keep
// the page-facing signatures the groups screens already use.
export type GroupRole = GeneratedGroupRole;
export type UserGroup = GeneratedGroup;
export type GroupMember = GeneratedGroupMember;
export type GroupInvite = GeneratedGroupInvite;

export async function listGroups(signal?: AbortSignal): Promise<UserGroup[]> {
	const response = await listGroupsRequest({ signal });
	return response.data.groups;
}

export async function createGroup(name: string): Promise<UserGroup> {
	const response = await createGroupRequest({ name });
	return response.data.group;
}

export async function getGroup(
	id: string,
	signal?: AbortSignal,
): Promise<{ group: UserGroup; members: GroupMember[] }> {
	const response = await getGroupRequest(id, { signal });
	return response.data;
}

export async function deleteGroup(id: string): Promise<void> {
	await deleteGroupRequest(id);
}

export async function leaveGroup(id: string): Promise<void> {
	await leaveGroupRequest(id);
}

export async function listInvites(
	groupId: string,
	signal?: AbortSignal,
): Promise<GroupInvite[]> {
	const response = await listInvitesRequest(groupId, { signal });
	return response.data.invites;
}

export async function createInvite(
	groupId: string,
	maxUses = 5,
	ttlDays = 7,
): Promise<{ invite: GroupInvite; code: string }> {
	const response = await createInviteRequest(groupId, { maxUses, ttlDays });
	return response.data;
}

export async function revokeInvite(
	groupId: string,
	inviteId: string,
): Promise<void> {
	await revokeInviteRequest(groupId, inviteId);
}

export async function acceptInvite(code: string): Promise<UserGroup> {
	const response = await acceptInviteRequest({ code });
	return response.data.group;
}

export async function updateMemberRole(
	groupId: string,
	accountId: string,
	role: GroupRole,
): Promise<void> {
	await updateMemberRoleRequest(groupId, accountId, { role });
}

export async function removeMember(
	groupId: string,
	accountId: string,
): Promise<void> {
	await removeMemberRequest(groupId, accountId);
}
