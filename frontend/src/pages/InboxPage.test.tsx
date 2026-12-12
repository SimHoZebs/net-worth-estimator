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
	activity: {} as Record<string, unknown>,
	findings: {} as Record<string, unknown>,
	refetchAnalyses: vi.fn(),
	notices: [] as Array<Record<string, unknown>>,
	classificationDismiss: vi.fn(),
	classificationDismissBatch: vi.fn(),
	classificationRevert: vi.fn(),
	refetchNotices: vi.fn(),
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
vi.mock("../state/analyses.ts", () => ({
	useAnalysisFindings: () => mocks.findings,
}));
vi.mock("../state/workspaceResources.ts", () => ({
	useTransactionCatalog: () => ({
		data: {
			items: [
				{ id: "klarna-id", name: "Klarna pay in 4" },
				{ id: "grocer-id", name: "Corner grocer" },
			],
		},
	}),
}));
vi.mock("../state/activity.ts", () => ({
	analysisIsActive: (status: { state: string }) =>
		status.state === "queued" || status.state === "running",
	useWorkspaceActivity: () => mocks.activity,
}));
vi.mock("../state/notifications.ts", () => ({
	notifyError: mocks.notifyError,
	notifySuccess: mocks.notifySuccess,
}));
vi.mock("../state/accountClassifications.ts", () => ({
	useAccountClassificationNotices: () => ({
		data: mocks.notices,
		isPending: false,
		isError: false,
		refetch: mocks.refetchNotices,
	}),
	useDismissAccountClassification: () => ({
		mutateAsync: mocks.classificationDismiss,
	}),
	useDismissAccountClassificationBatch: () => ({
		mutateAsync: mocks.classificationDismissBatch,
	}),
	useRevertAccountClassification: () => ({
		mutateAsync: mocks.classificationRevert,
	}),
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

function run(type: string, state: string, revision: number, problem: string) {
	return {
		id: `${type}-run`,
		type,
		version: "v1",
		inputRevision: revision,
		state,
		startedAt: 1_700_000_000,
		completedAt: state === "running" ? 0 : 1_700_000_060,
		problem,
	};
}

function finding(
	transactionId: string,
	analysisType: string,
	extra: Record<string, unknown> = {},
) {
	return {
		transactionId,
		analysisType,
		kind: analysisType,
		provider: "",
		status: "active",
		stale: false,
		dismissed: false,
		strength: "strong",
		...extra,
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
	mocks.findings = {
		data: {
			nextCursor: "",
			findings: [
				finding("klarna-id", "bnpl", { provider: "klarna" }),
				finding("grocer-id", "recurring"),
			],
		},
		isPending: false,
		isError: false,
		refetch: vi.fn(),
	};
	mocks.activity = {
		analyses: {
			isError: false,
			isPending: false,
			refetch: mocks.refetchAnalyses,
		},
		statuses: [
			{
				type: "bnpl",
				state: "running",
				currentRevision: 7,
				version: "v1",
				run: run("bnpl", "running", 7, ""),
			},
			{
				type: "transfer",
				state: "failed",
				currentRevision: 7,
				version: "v1",
				run: run("transfer", "failed", 6, "detector timed out"),
			},
			{ type: "recurring", state: "queued", currentRevision: 7, version: "v1" },
			{
				type: "card-kind",
				state: "succeeded",
				currentRevision: 7,
				version: "v1",
				run: run("card-kind", "succeeded", 7, ""),
			},
		],
		activeAnalyses: 2,
		projectionRunning: true,
		rangesRunning: true,
		running: true,
	};
	mocks.notices = [];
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
		mocks.classificationDismiss,
		mocks.classificationDismissBatch,
		mocks.classificationRevert,
		mocks.refetchNotices,
	])
		mock.mockReset().mockResolvedValue(undefined);
});

function noticeBatch() {
	return [
		{
			syncBatchId: "batch-1",
			decidedAt: 1_700_000_000,
			notices: [
				{
					classificationId: "class-1",
					accountId: "account-1",
					accountName: "Travel Rewards Card",
					accountKind: "credit_card",
					toKind: "credit_card",
					signals: ["account-kind.explicit-card-phrase"],
					reasons: ["The account name calls it a credit card."],
					decidedAt: 1_700_000_000,
					syncBatchId: "batch-1",
				},
				{
					classificationId: "class-2",
					accountId: "account-2",
					accountName: "Sapphire Preferred",
					accountKind: "credit_card",
					toKind: "credit_card",
					signals: ["account-kind.card-brand-keyword"],
					reasons: [
						"The account name mentions a card brand such as Visa or Mastercard.",
					],
					decidedAt: 1_700_000_000,
					syncBatchId: "batch-1",
				},
			],
		},
	];
}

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

describe("InboxPage activity", () => {
	it("shows live Analysis work and what each covers", async () => {
		const user = userEvent.setup();
		render(<InboxPage />);
		await user.click(screen.getByRole("tab", { name: "Activity" }));

		const analyses = screen.getByRole("list", { name: "Analysis status" });
		const bnpl = within(analyses).getByRole("listitem", {
			name: "Buy now, pay later Analysis, Running",
		});
		expect(bnpl.textContent).toContain("All saved evidence at revision 7");
		const transfer = within(analyses).getByRole("listitem", {
			name: "Transfers Analysis, Failed",
		});
		expect(transfer.textContent).toContain(
			"detector timed out. Automatic retry pending. Account sync is unaffected.",
		);
		expect(
			within(analyses).getByRole("listitem", {
				name: "Recurring activity Analysis, Queued",
			}).textContent,
		).toContain("Waiting to read all saved evidence at revision 7");

		expect(
			screen.getByRole("heading", { name: "Evaluations" }).nextElementSibling
				?.textContent,
		).toContain("while a page that shows them is open");
		expect(screen.queryByText("Show hidden items")).toBeNull();
	});

	it("keeps Activity reachable when the share list fails to load", async () => {
		const user = userEvent.setup();
		mocks.loadError = true;
		render(<InboxPage />);
		await user.click(screen.getByRole("tab", { name: "Activity" }));

		expect(screen.queryByText("Inbox could not be loaded.")).toBeNull();
		expect(screen.getByRole("list", { name: "Analysis status" })).toBeTruthy();
	});

	it("gives an Analysis status failure its own retry", async () => {
		const user = userEvent.setup();
		mocks.activity = {
			...mocks.activity,
			analyses: {
				isError: true,
				isPending: false,
				refetch: mocks.refetchAnalyses,
			},
		};
		render(<InboxPage />);
		await user.click(screen.getByRole("tab", { name: "Activity" }));
		await user.click(
			screen.getByRole("button", { name: "Retry analysis status" }),
		);
		expect(mocks.refetchAnalyses).toHaveBeenCalledOnce();
	});

	it("lists the changes each Analysis reads and what it concluded", async () => {
		const user = userEvent.setup();
		const changes = {
			afterRevision: 4,
			throughRevision: 7,
			total: 3,
			items: [
				{ transactionId: "klarna-id", revision: 7, kind: "added" },
				{ transactionId: "grocer-id", revision: 6, kind: "amount-corrected" },
			],
		};
		const statuses = mocks.activity.statuses as Array<Record<string, unknown>>;
		mocks.activity = {
			...mocks.activity,
			statuses: [
				{
					type: "bnpl",
					state: "succeeded",
					currentRevision: 7,
					version: "v1",
					run: run("bnpl", "succeeded", 7, ""),
					changes,
				},
				{
					...statuses[1],
					changes: { ...changes, total: 1, items: [changes.items[0]] },
				},
			],
		};
		render(<InboxPage />);
		await user.click(screen.getByRole("tab", { name: "Activity" }));
		const bnpl = screen.getByRole("listitem", {
			name: "Buy now, pay later Analysis, Up to date",
		});
		expect(within(bnpl).queryByRole("list")).toBeNull();
		await user.click(within(bnpl).getByText("3 changed transactions"));

		const list = within(bnpl).getByRole("list", {
			name: "Buy now, pay later changes",
		});
		expect(bnpl.textContent).toContain(
			"Changes after revision 4 through revision 7 · newest 2 of 3",
		);
		const [klarna, grocer] = within(list).getAllByRole("listitem");
		expect(klarna?.textContent).toContain("Klarna pay in 4 · New");
		expect(klarna?.textContent).toContain("Likely BNPL · Klarna");
		// Another type's finding is not this Analysis's conclusion.
		expect(grocer?.textContent).toContain("Corner grocer · Amount corrected");
		expect(grocer?.textContent).toContain("Nothing found");

		const transfer = screen.getByRole("listitem", {
			name: "Transfers Analysis, Failed",
		});
		await user.click(within(transfer).getByText("1 changed transaction"));
		expect(transfer.textContent).toContain("Not concluded");
	});

	it("says when it cannot vouch that nothing was found", async () => {
		const user = userEvent.setup();
		const changes = {
			afterRevision: 4,
			throughRevision: 7,
			total: 2,
			items: [
				{ transactionId: "klarna-id", revision: 7, kind: "added" },
				{ transactionId: "grocer-id", revision: 6, kind: "added" },
			],
		};
		mocks.activity = {
			...mocks.activity,
			statuses: [
				{
					type: "bnpl",
					state: "succeeded",
					currentRevision: 7,
					version: "v1",
					run: run("bnpl", "succeeded", 7, ""),
					changes,
				},
			],
		};
		mocks.findings = {
			...mocks.findings,
			data: {
				nextCursor: "more",
				findings: [
					finding("klarna-id", "bnpl", { provider: "klarna" }),
					finding("klarna-id", "bnpl", {
						kind: "bnpl",
						provider: "affirm",
						dismissed: true,
					}),
				],
			},
		};
		render(<InboxPage />);
		await user.click(screen.getByRole("tab", { name: "Activity" }));
		await user.click(screen.getByText("2 changed transactions"));
		const [klarna, grocer] = within(
			screen.getByRole("list", { name: "Buy now, pay later changes" }),
		).getAllByRole("listitem");
		expect(klarna?.textContent).toContain(
			"Likely BNPL · Klarna, Likely BNPL · Affirm (hidden)",
		);
		expect(grocer?.textContent).toContain("Conclusion unavailable");
		expect(grocer?.textContent).not.toContain("Nothing found");
	});

	it("shows loading instead of nothing found while conclusions load", async () => {
		const user = userEvent.setup();
		mocks.activity = {
			...mocks.activity,
			statuses: [
				{
					type: "bnpl",
					state: "succeeded",
					currentRevision: 7,
					version: "v1",
					run: run("bnpl", "succeeded", 7, ""),
					changes: {
						afterRevision: 6,
						throughRevision: 7,
						total: 1,
						items: [{ transactionId: "grocer-id", revision: 7, kind: "added" }],
					},
				},
			],
		};
		mocks.findings = {
			data: undefined,
			isPending: true,
			isError: false,
			refetch: vi.fn(),
		};
		render(<InboxPage />);
		await user.click(screen.getByRole("tab", { name: "Activity" }));
		await user.click(screen.getByText("1 changed transaction"));
		expect(screen.getByText("Loading…")).toBeTruthy();
		expect(screen.queryByText("Nothing found")).toBeNull();
	});

	it("never shows retained findings after a failed conclusions read", async () => {
		const user = userEvent.setup();
		mocks.activity = {
			...mocks.activity,
			statuses: [
				{
					type: "bnpl",
					state: "succeeded",
					currentRevision: 7,
					version: "v1",
					run: run("bnpl", "succeeded", 7, ""),
					changes: {
						afterRevision: 6,
						throughRevision: 7,
						total: 1,
						items: [{ transactionId: "klarna-id", revision: 7, kind: "added" }],
					},
				},
			],
		};
		mocks.findings = { ...mocks.findings, isError: true };
		render(<InboxPage />);
		await user.click(screen.getByRole("tab", { name: "Activity" }));
		await user.click(screen.getByText("1 changed transaction"));
		expect(screen.getByText("Conclusion unavailable")).toBeTruthy();
		expect(screen.queryByText(/Likely BNPL/)).toBeNull();
	});

	it("shows current findings of a failed retry instead of not concluded", async () => {
		const user = userEvent.setup();
		mocks.activity = {
			...mocks.activity,
			statuses: [
				{
					type: "bnpl",
					state: "failed",
					currentRevision: 7,
					version: "v1",
					run: run("bnpl", "failed", 7, ""),
					changes: {
						afterRevision: 6,
						throughRevision: 7,
						total: 2,
						items: [
							{ transactionId: "klarna-id", revision: 7, kind: "added" },
							{ transactionId: "grocer-id", revision: 7, kind: "added" },
						],
					},
				},
			],
		};
		render(<InboxPage />);
		await user.click(screen.getByRole("tab", { name: "Activity" }));
		await user.click(screen.getByText("2 changed transactions"));
		const [klarna, grocer] = within(
			screen.getByRole("list", { name: "Buy now, pay later changes" }),
		).getAllByRole("listitem");
		expect(klarna?.textContent).toContain("Likely BNPL · Klarna");
		expect(grocer?.textContent).toContain("Not concluded");
	});

	it("hides the account notices section entirely when empty", async () => {
		const user = userEvent.setup();
		render(<InboxPage />);
		await user.click(screen.getByRole("tab", { name: "Activity" }));
		expect(
			screen.queryByRole("heading", { name: "Account notices" }),
		).toBeNull();
	});

	it("groups classification notices and runs Undo and Dismiss", async () => {
		const user = userEvent.setup();
		mocks.notices = noticeBatch();
		render(<InboxPage />);
		await user.click(screen.getByRole("tab", { name: "Activity" }));

		expect(
			screen.getByRole("heading", { name: "Account notices" }),
		).toBeTruthy();
		const first = screen.getByRole("listitem", {
			name: "Travel Rewards Card, classified as a credit card automatically",
		});
		expect(first.textContent).toContain(
			"The account name calls it a credit card.",
		);
		const second = screen.getByRole("listitem", {
			name: "Sapphire Preferred, classified as a credit card automatically",
		});
		expect(second.textContent).toContain("card brand");

		await user.click(within(first).getByRole("button", { name: "Undo" }));
		expect(mocks.classificationRevert).toHaveBeenCalledWith("class-1");
		expect(mocks.notifySuccess).toHaveBeenCalledWith(
			"account-classification",
			expect.stringContaining("Classification undone"),
		);

		await user.click(within(second).getByRole("button", { name: "Dismiss" }));
		expect(mocks.classificationDismiss).toHaveBeenCalledWith("class-2");
	});

	it("dismisses a whole sync batch from the group action", async () => {
		const user = userEvent.setup();
		mocks.notices = noticeBatch();
		render(<InboxPage />);
		await user.click(screen.getByRole("tab", { name: "Activity" }));

		await user.click(screen.getByRole("button", { name: "Dismiss all" }));
		expect(mocks.classificationDismissBatch).toHaveBeenCalledWith("batch-1");
		expect(mocks.notifySuccess).toHaveBeenCalledWith(
			"account-classification",
			"Notices dismissed.",
		);
	});
});
