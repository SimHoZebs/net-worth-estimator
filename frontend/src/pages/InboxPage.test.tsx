import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { Transaction } from "@/api/contracts.ts";
import type { InboxShareItem } from "./inboxApi.ts";
import { InboxPage } from "./InboxPage.tsx";

const mocks = vi.hoisted(() => ({
	items: [] as InboxShareItem[],
	loadError: false,
	refetch: vi.fn(),
	accept: vi.fn(),
	decline: vi.fn(),
	dismiss: vi.fn(),
	undismiss: vi.fn(),
	markRead: vi.fn(),
	markUnread: vi.fn(),
	notifyError: vi.fn(),
	notifySuccess: vi.fn(),
}));

vi.mock("../state/inbox.ts", () => ({
	useInbox: () => ({
		data: { items: mocks.items },
		isError: mocks.loadError,
		isPending: false,
		refetch: mocks.refetch,
	}),
	useAcceptInboxShare: () => ({ mutateAsync: mocks.accept }),
	useDeclineInboxShare: () => ({ mutateAsync: mocks.decline }),
	useDismissInboxShare: () => ({ mutateAsync: mocks.dismiss }),
	useUndismissInboxShare: () => ({ mutateAsync: mocks.undismiss }),
	useMarkInboxShareRead: () => ({ mutateAsync: mocks.markRead }),
	useMarkInboxShareUnread: () => ({ mutateAsync: mocks.markUnread }),
}));
vi.mock("../state/notifications.ts", () => ({
	notifyError: mocks.notifyError,
	notifySuccess: mocks.notifySuccess,
}));

function transaction(id: string, name: string): Transaction {
	return {
		id,
		name,
		amount: {
			resolver: "expression",
			config: { expression: "100" },
			inputs: {},
		},
		destinations: ["checking"],
		enabled: true,
		postedTime: 1_700_000_000,
		sourceAccountId: null,
		transactionTime: 1_700_000_000,
	};
}

function share(id: string, name: string): InboxShareItem {
	return {
		kind: "share",
		ownerUserId: "owner",
		transactionId: id,
		status: "pending",
		unread: true,
		dismissed: false,
		receivedAt: 1,
		transaction: transaction(id, name),
	};
}

beforeEach(() => {
	mocks.items = [share("one", "First share"), share("two", "Second share")];
	mocks.loadError = false;
	for (const mock of [
		mocks.refetch,
		mocks.accept,
		mocks.decline,
		mocks.dismiss,
		mocks.undismiss,
		mocks.markRead,
		mocks.markUnread,
		mocks.notifyError,
		mocks.notifySuccess,
	])
		mock.mockReset().mockResolvedValue(undefined);
});

describe("InboxPage lifecycle", () => {
	it("disables only the item with an action in flight", async () => {
		const user = userEvent.setup();
		let finish!: () => void;
		mocks.accept.mockImplementation(
			({ transactionId }: { transactionId: string }) =>
				transactionId === "one"
					? new Promise<void>((resolve) => {
							finish = resolve;
						})
					: Promise.resolve(),
		);
		render(<InboxPage />);
		const first = screen.getByRole("article", {
			name: "Shared transaction one",
		});
		const second = screen.getByRole("article", {
			name: "Shared transaction two",
		});

		await user.click(
			within(first).getByRole("button", { name: "Accept and save a copy" }),
		);
		expect(
			(
				within(first).getByRole("button", {
					name: "Accepting…",
				}) as HTMLButtonElement
			).disabled,
		).toBe(true);
		expect(
			(
				within(first).getByRole("button", {
					name: "Decline",
				}) as HTMLButtonElement
			).disabled,
		).toBe(true);
		const secondAccept = within(second).getByRole("button", {
			name: "Accept and save a copy",
		}) as HTMLButtonElement;
		expect(secondAccept.disabled).toBe(false);
		await user.click(secondAccept);
		await waitFor(() => expect(mocks.accept).toHaveBeenCalledTimes(2));

		await act(async () => finish());
		await waitFor(() =>
			expect(
				within(first).getByRole("button", { name: "Accept and save a copy" }),
			).toBeTruthy(),
		);
	});

	it("uses the shared retry alert for inbox load failures", async () => {
		const user = userEvent.setup();
		mocks.loadError = true;
		render(<InboxPage />);

		expect(screen.getByRole("alert").textContent).toContain(
			"Inbox could not be loaded.",
		);
		await user.click(screen.getByRole("button", { name: "Retry" }));
		expect(mocks.refetch).toHaveBeenCalledOnce();
	});
});
