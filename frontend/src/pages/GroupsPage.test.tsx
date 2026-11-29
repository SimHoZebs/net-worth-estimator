import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { AnchorHTMLAttributes, PropsWithChildren } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { GroupMember, UserGroup } from "./groupsApi.ts";
import { GroupsPage } from "./GroupsPage.tsx";

const group: UserGroup = {
	id: "group",
	name: "Household",
	role: "owner",
	memberCount: 2,
	createdAt: 1,
};

const mocks = vi.hoisted(() => ({
	groups: [] as UserGroup[],
	detail: null as { group: UserGroup; members: GroupMember[] } | null,
	deleting: false,
	remove: vi.fn(),
	navigate: vi.fn(),
	notifyError: vi.fn(),
	notifySuccess: vi.fn(),
}));

vi.mock("../state/groups.ts", () => ({
	useGroups: () => ({ data: mocks.groups, isError: false, refetch: vi.fn() }),
	useGroupDetail: () => ({
		data: mocks.detail,
		isError: false,
		refetch: vi.fn(),
	}),
	useGroupInvites: () => ({ data: [], isError: false, refetch: vi.fn() }),
	useDeleteGroup: () => ({
		mutateAsync: mocks.remove,
		isPending: mocks.deleting,
	}),
	useCreateGroup: () => ({ mutateAsync: vi.fn() }),
	useJoinGroup: () => ({ mutateAsync: vi.fn() }),
	useLeaveGroup: () => ({ mutateAsync: vi.fn() }),
	useUpdateMemberRole: () => ({ mutateAsync: vi.fn() }),
	useRemoveMember: () => ({ mutateAsync: vi.fn() }),
	useCreateInvite: () => ({ mutateAsync: vi.fn() }),
	useRevokeInvite: () => ({ mutateAsync: vi.fn() }),
}));
vi.mock("@tanstack/react-router", () => ({
	useRouter: () => ({ navigate: mocks.navigate }),
	Link: ({
		to,
		children,
		...props
	}: PropsWithChildren<AnchorHTMLAttributes<HTMLAnchorElement>> & {
		to: string;
	}) => (
		<a href={to} {...props}>
			{children}
		</a>
	),
}));
vi.mock("../workspace/breadcrumbSlot.tsx", () => ({
	useBreadcrumbSlot: () => null,
}));
vi.mock("./groups/SharedFeed.tsx", () => ({ SharedFeed: () => null }));
vi.mock("./GroupSharingSection.tsx", () => ({
	GroupSharingSection: () => null,
}));
vi.mock("../state/notifications.ts", () => ({
	notifyError: mocks.notifyError,
	notifySuccess: mocks.notifySuccess,
}));

beforeEach(() => {
	mocks.groups = [group];
	mocks.detail = { group, members: [] };
	mocks.deleting = false;
	mocks.remove.mockReset().mockResolvedValue(undefined);
	mocks.navigate.mockReset();
	mocks.notifyError.mockReset();
	mocks.notifySuccess.mockReset();
});

describe("group deletion", () => {
	it("confirms from the list before deleting and supports cancellation", async () => {
		const user = userEvent.setup();
		render(<GroupsPage selectedGroupId={null} />);

		await user.click(screen.getByRole("button", { name: "Delete" }));
		expect(mocks.remove).not.toHaveBeenCalled();
		const dialog = await screen.findByRole("alertdialog", {
			name: "Delete Household?",
		});
		expect(dialog.textContent).toContain("its memberships, and invites");
		expect(dialog.textContent).toContain("This cannot be undone.");
		await user.click(screen.getByRole("button", { name: "Keep group" }));
		await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
		expect(mocks.remove).not.toHaveBeenCalled();
	});

	it("uses the same confirmation from detail and deletes once", async () => {
		const user = userEvent.setup();
		render(<GroupsPage selectedGroupId="group" />);

		await user.click(screen.getByRole("button", { name: "Delete group" }));
		const dialog = await screen.findByRole("alertdialog", {
			name: "Delete Household?",
		});
		await user.click(
			within(dialog).getByRole("button", { name: "Delete group" }),
		);

		await waitFor(() =>
			expect(mocks.remove).toHaveBeenCalledExactlyOnceWith("group"),
		);
		expect(mocks.navigate).toHaveBeenCalledWith({ to: "/groups" });
	});

	it("keeps the confirmation open when deletion fails", async () => {
		const user = userEvent.setup();
		mocks.remove.mockRejectedValue(new Error("Offline"));
		render(<GroupsPage selectedGroupId={null} />);

		await user.click(screen.getByRole("button", { name: "Delete" }));
		await user.click(screen.getByRole("button", { name: "Delete group" }));

		await waitFor(() =>
			expect(mocks.notifyError).toHaveBeenCalledWith(
				"groups",
				"Could not delete group.",
			),
		);
		expect(screen.getByRole("alertdialog")).toBeTruthy();
		expect(mocks.navigate).not.toHaveBeenCalled();
	});
});
