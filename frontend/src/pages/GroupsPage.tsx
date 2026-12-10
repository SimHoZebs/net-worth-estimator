import { Plus, Users } from "lucide-react";
import { useId, useState } from "react";
import { createPortal } from "react-dom";
import { Button } from "@/components/ui/button.tsx";
import {
	AlertDialog,
	AlertDialogAction,
	AlertDialogCancel,
	AlertDialogContent,
	AlertDialogDescription,
	AlertDialogFooter,
	AlertDialogHeader,
	AlertDialogTitle,
} from "@/components/ui/alert-dialog.tsx";
import {
	Dialog,
	DialogBody,
	DialogContent,
	DialogFooter,
	DialogHeader,
	DialogTitle,
} from "@/components/ui/dialog.tsx";
import {
	Empty,
	EmptyContent,
	EmptyDescription,
	EmptyHeader,
	EmptyMedia,
	EmptyTitle,
} from "@/components/ui/empty.tsx";
import { Field, FieldLabel } from "@/components/ui/field.tsx";
import {
	Item,
	ItemActions,
	ItemContent,
	ItemDescription,
	ItemGroup,
	ItemTitle,
} from "@/components/ui/item.tsx";
import { Input } from "@/components/ui/input.tsx";
import { GroupSharingSection } from "./GroupSharingSection.tsx";
import {
	useCreateGroup,
	useCreateInvite,
	useDeleteGroup,
	useGroupDetail,
	useGroupInvites,
	useGroups,
	useJoinGroup,
	useLeaveGroup,
	useRemoveMember,
	useRevokeInvite,
	useUpdateMemberRole,
} from "../state/groups.ts";
import { Link, useRouter } from "@tanstack/react-router";
import { useBreadcrumbSlot } from "../workspace/breadcrumbSlot.tsx";
import { notifyError, notifySuccess } from "../state/notifications.ts";
import { SharedFeed } from "./groups/SharedFeed.tsx";
import { RetryAlert } from "@/components/ui/retry-alert.tsx";

export function GroupsPage({
	selectedGroupId,
}: {
	selectedGroupId: string | null;
}) {
	const router = useRouter();
	const breadcrumbSlot = useBreadcrumbSlot();
	const selected = selectedGroupId;
	const goToGroups = () => void router.navigate({ to: "/groups" });
	const openGroup = (id: string) =>
		void router.navigate({ to: "/groups/$groupId", params: { groupId: id } });
	const [showCreate, setShowCreate] = useState(false);
	const [name, setName] = useState("");
	const [code, setCode] = useState("");
	const [creating, setCreating] = useState(false);
	const [joining, setJoining] = useState(false);
	const [deleteTarget, setDeleteTarget] = useState<{
		id: string;
		name: string;
	} | null>(null);
	const inviteCodeId = useId();
	const groupNameId = useId();

	// Server state lives in TanStack Query, keyed by user scope and selected
	// group. A late response for group A resolves into A's cache entry and
	// never overwrites the selected group B; deselection disables the detail
	// queries so no stale detail remains visible.
	const groupsQuery = useGroups();
	const groups = groupsQuery.data ?? null;
	const detailQuery = useGroupDetail(selected);
	const detail = selected
		? (detailQuery.data?.group ??
			groups?.find((group) => group.id === selected) ??
			null)
		: null;
	const members = detailQuery.data?.members ?? [];
	const verifiedRole = detailQuery.data?.group.role ?? null;
	const canManageInvites = verifiedRole === "owner" || verifiedRole === "admin";
	const invitesQuery = useGroupInvites(selected, verifiedRole);
	// Cached invites stay hidden once the role no longer manages them.
	const invites = canManageInvites ? (invitesQuery.data ?? []) : [];
	const detailError = detailQuery.isError ? "Group could not be loaded." : null;

	const createGroupMutation = useCreateGroup();
	const joinGroupMutation = useJoinGroup();
	const leaveGroupMutation = useLeaveGroup();
	const deleteGroupMutation = useDeleteGroup();
	const updateMemberRoleMutation = useUpdateMemberRole();
	const removeMemberMutation = useRemoveMember();
	const createInviteMutation = useCreateInvite();
	const revokeInviteMutation = useRevokeInvite();

	async function onCreate(event: React.FormEvent) {
		event.preventDefault();
		if (!name.trim()) return;
		setCreating(true);
		try {
			const group = await createGroupMutation.mutateAsync(name.trim());
			setName("");
			setShowCreate(false);
			openGroup(group.id);
			notifySuccess("groups-notice", "Group created.");
		} catch {
			notifyError("groups", "Group could not be created.");
		} finally {
			setCreating(false);
		}
	}

	async function onJoin(event: React.FormEvent) {
		event.preventDefault();
		if (!code.trim()) return;
		setJoining(true);
		try {
			const group = await joinGroupMutation.mutateAsync(code.trim());
			setCode("");
			openGroup(group.id);
			notifySuccess("groups-notice", "Joined group.");
		} catch {
			notifyError("groups", "Invite could not be accepted.");
		} finally {
			setJoining(false);
		}
	}

	async function onLeave(id: string) {
		try {
			await leaveGroupMutation.mutateAsync(id);
			goToGroups();
			notifySuccess("groups-notice", "Left group.");
		} catch {
			notifyError("groups", "Could not leave group.");
		}
	}

	async function onDelete({ id }: { id: string; name: string }) {
		if (deleteGroupMutation.isPending) return;
		try {
			await deleteGroupMutation.mutateAsync(id);
			setDeleteTarget(null);
			goToGroups();
			notifySuccess("groups-notice", "Group deleted.");
		} catch {
			notifyError("groups", "Could not delete group.");
		}
	}

	async function onPromote(groupId: string, accountId: string) {
		try {
			await updateMemberRoleMutation.mutateAsync({
				groupId,
				accountId,
				role: "admin",
			});
			notifySuccess("groups-notice", "Member is now an admin.");
		} catch {
			notifyError("groups", "Role could not be changed.");
		}
	}

	async function onRemove(groupId: string, accountId: string) {
		try {
			await removeMemberMutation.mutateAsync({ groupId, accountId });
			notifySuccess("groups-notice", "Member removed.");
		} catch {
			notifyError("groups", "Member could not be removed.");
		}
	}

	async function onRevoke(groupId: string, inviteId: string) {
		try {
			await revokeInviteMutation.mutateAsync({ groupId, inviteId });
			notifySuccess("groups-notice", "Invite revoked.");
		} catch {
			notifyError("groups", "Invite could not be revoked.");
		}
	}
	async function onInvite(groupId: string) {
		try {
			const { code: fresh } = await createInviteMutation.mutateAsync(groupId);
			try {
				await navigator.clipboard?.writeText(fresh);
			} catch {
				// Copy is best-effort; the invite already exists.
			}
			notifySuccess("groups-notice", "Invite code copied.");
		} catch {
			notifyError("groups", "Invite could not be created.");
		}
	}

	const deleting = deleteGroupMutation.isPending;
	const deleteDialog = deleteTarget ? (
		<AlertDialog
			open
			onOpenChange={(open) => {
				if (!open && !deleting) setDeleteTarget(null);
			}}
		>
			<AlertDialogContent aria-busy={deleting}>
				<AlertDialogHeader>
					<AlertDialogTitle>{`Delete ${deleteTarget.name}?`}</AlertDialogTitle>
					<AlertDialogDescription>
						This permanently deletes the group, its memberships, and invites.
						Shared transactions already copied by members stay in their records.
						This cannot be undone.
					</AlertDialogDescription>
				</AlertDialogHeader>
				<AlertDialogFooter>
					<AlertDialogCancel disabled={deleting}>Keep group</AlertDialogCancel>
					<AlertDialogAction
						variant="destructive"
						disabled={deleting}
						onClick={() => void onDelete(deleteTarget)}
					>
						{deleting ? "Deleting…" : "Delete group"}
					</AlertDialogAction>
				</AlertDialogFooter>
			</AlertDialogContent>
		</AlertDialog>
	) : null;

	if (selected) {
		const groupName = detail?.name ?? "Group";
		const breadcrumb = (
			<nav aria-label="Breadcrumb">
				<ol className="m-0 flex min-w-0 list-none flex-nowrap items-center gap-2 p-0 text-xs">
					<li className="flex-none">
						<Link
							to="/groups"
							className="text-muted-foreground hover:text-foreground hover:underline hover:underline-offset-4"
						>
							Groups
						</Link>
					</li>
					<li aria-hidden="true" className="flex-none text-muted-foreground">
						/
					</li>
					<li
						aria-current="page"
						title={groupName}
						className="min-w-0 max-w-[32ch] truncate font-medium"
					>
						{groupName}
					</li>
				</ol>
			</nav>
		);
		return (
			<section aria-label="Group details" className="grid gap-6">
				{breadcrumbSlot ? createPortal(breadcrumb, breadcrumbSlot) : null}
				{detailError ? (
					<RetryAlert
						icon
						message="Group could not be loaded."
						retryLabel="Back to groups"
						onRetry={() => goToGroups()}
					/>
				) : (
					<>
						<div>
							<h2 className="m-0 text-xl">{detail?.name ?? "Group"}</h2>
							{detail && (
								<p className="mb-0 text-sm text-muted-foreground">
									{detail.role} · {detail.memberCount} member
									{detail.memberCount === 1 ? "" : "s"}
								</p>
							)}
						</div>

						{detail && (detail.role === "owner" || detail.role === "admin") && (
							<div>
								<Button
									variant="secondary"
									size="sm"
									onClick={() => void onInvite(detail.id)}
								>
									New invite code
								</Button>
							</div>
						)}

						<ItemGroup role="list" aria-label="Members" className="gap-2">
							{members.map((member) => (
								<Item role="listitem" key={member.accountId} variant="outline">
									<ItemContent>
										<ItemTitle>
											{member.displayName || member.accountId}
										</ItemTitle>
										<ItemDescription>{member.role}</ItemDescription>
									</ItemContent>
									<ItemActions>
										{detail &&
											detail.role === "owner" &&
											member.role !== "owner" && (
												<Button
													variant="ghost"
													size="sm"
													onClick={() =>
														void onPromote(detail.id, member.accountId)
													}
												>
													Make admin
												</Button>
											)}
										{detail &&
											(detail.role === "owner" ||
												(detail.role === "admin" &&
													member.role === "member")) && (
												<Button
													variant="ghost"
													size="sm"
													onClick={() =>
														void onRemove(detail.id, member.accountId)
													}
												>
													Remove
												</Button>
											)}
									</ItemActions>
								</Item>
							))}
						</ItemGroup>

						{selected && <SharedFeed groupId={selected} />}

						{canManageInvites && invitesQuery.isError && (
							<RetryAlert
								icon
								message="Invites could not be loaded."
								retryLabel="Retry invites"
								onRetry={() => void invitesQuery.refetch()}
							/>
						)}
						{invites.length > 0 && (
							<ItemGroup role="list" className="gap-2">
								{invites.map((invite) => (
									<Item role="listitem" key={invite.id}>
										<ItemContent>
											<ItemDescription>
												Uses {invite.usedCount}/{invite.maxUses}
											</ItemDescription>
										</ItemContent>
										<ItemActions>
											<Button
												variant="ghost"
												size="sm"
												onClick={() => void onRevoke(selected, invite.id)}
											>
												Revoke
											</Button>
										</ItemActions>
									</Item>
								))}
							</ItemGroup>
						)}

						{detail && <GroupSharingSection groupId={detail.id} />}

						{detail && (
							<div className="flex gap-2">
								<Button
									variant="ghost"
									size="sm"
									onClick={() => void onLeave(detail.id)}
								>
									Leave group
								</Button>
								{detail.role === "owner" && (
									<Button
										variant="ghost"
										size="sm"
										onClick={() => setDeleteTarget(detail)}
									>
										Delete group
									</Button>
								)}
							</div>
						)}
					</>
				)}
				{deleteDialog}
			</section>
		);
	}

	return (
		<section aria-label="Groups" className="grid gap-6">
			<div className="flex items-center justify-end gap-4">
				<Button
					type="button"
					variant="default"
					onClick={() => setShowCreate(true)}
				>
					<Plus size={16} aria-hidden="true" />
					Create group
				</Button>
			</div>

			{groupsQuery.isError && (
				<RetryAlert
					icon
					message="Groups could not be loaded."
					onRetry={() => void groupsQuery.refetch()}
				/>
			)}

			<div className="grid gap-2">
				{groups === null ? (
					<p className="m-0 text-sm text-muted-foreground" role="status">
						Loading groups…
					</p>
				) : groups.length === 0 ? (
					<Empty>
						<EmptyHeader>
							<EmptyMedia variant="icon">
								<Users aria-hidden="true" />
							</EmptyMedia>
							<EmptyTitle>No groups yet</EmptyTitle>
							<EmptyDescription>
								Create a group or join with an invite code.
							</EmptyDescription>
						</EmptyHeader>
						<EmptyContent>
							<Button variant="default" onClick={() => setShowCreate(true)}>
								Create group
							</Button>
						</EmptyContent>
					</Empty>
				) : (
					<ItemGroup role="list" className="gap-2">
						{groups.map((group) => (
							<Item role="listitem" key={group.id} variant="outline">
								<ItemContent>
									<ItemTitle>{group.name}</ItemTitle>
									<ItemDescription>
										{group.role} · {group.memberCount} member
										{group.memberCount === 1 ? "" : "s"}
									</ItemDescription>
								</ItemContent>
								<ItemActions>
									<Button
										variant="ghost"
										size="sm"
										onClick={() => openGroup(group.id)}
									>
										Open
									</Button>
									<Button
										variant="ghost"
										size="sm"
										onClick={() => void onLeave(group.id)}
									>
										Leave
									</Button>
									{group.role === "owner" && (
										<Button
											variant="ghost"
											size="sm"
											onClick={() => setDeleteTarget(group)}
										>
											Delete
										</Button>
									)}
								</ItemActions>
							</Item>
						))}
					</ItemGroup>
				)}
			</div>

			<form onSubmit={onJoin} className="grid max-w-md gap-2">
				<h2 className="m-0 text-base">Join with a code</h2>
				<Field>
					<FieldLabel htmlFor={inviteCodeId}>Invite code</FieldLabel>
					<Input
						id={inviteCodeId}
						value={code}
						onChange={(event) => setCode(event.target.value)}
					/>
				</Field>
				<div>
					<Button
						type="submit"
						variant="secondary"
						disabled={joining || !code.trim()}
					>
						{joining ? "Joining…" : "Join group"}
					</Button>
				</div>
			</form>

			{showCreate && (
				<Dialog
					open
					onOpenChange={(open) => {
						if (!open) setShowCreate(false);
					}}
				>
					<DialogContent className="flex flex-col overflow-hidden">
						<DialogHeader>
							<DialogTitle>Create group</DialogTitle>
						</DialogHeader>
						<form onSubmit={onCreate} className="flex min-h-0 flex-1 flex-col">
							<DialogBody>
								<Field>
									<FieldLabel htmlFor={groupNameId}>Group name</FieldLabel>
									<Input
										id={groupNameId}
										value={name}
										maxLength={100}
										onChange={(event) => setName(event.target.value)}
									/>
								</Field>
							</DialogBody>
							<DialogFooter>
								<Button
									type="button"
									variant="secondary"
									onClick={() => setShowCreate(false)}
								>
									Cancel
								</Button>
								<Button
									type="submit"
									variant="default"
									disabled={creating || !name.trim()}
								>
									{creating ? "Creating…" : "Create group"}
								</Button>
							</DialogFooter>
						</form>
					</DialogContent>
				</Dialog>
			)}
			{deleteDialog}
		</section>
	);
}
