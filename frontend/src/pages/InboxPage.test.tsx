import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { Transaction } from "@/api/contracts.ts";
import type { InboxShareItem } from "./inboxApi.ts";
import { InboxPage } from "./InboxPage.tsx";

const mocks = vi.hoisted(() => ({
	items: [] as InboxShareItem[],
	inboxCalls: [] as string[],
	loadError: false,
	refetch: vi.fn(),
	accept: vi.fn(),
	decline: vi.fn(),
	notifyError: vi.fn(),
	notifySuccess: vi.fn(),
	activity: {} as Record<string, unknown>,
	findings: {} as Record<string, unknown>,
	refetchAnalyses: vi.fn(),
	notices: [] as Array<Record<string, unknown>>,
	classificationDismiss: vi.fn(),
	classificationDismissBatch: vi.fn(),
	classificationSwitch: vi.fn(),
	refetchNotices: vi.fn(),
}));

vi.mock("../state/inbox.ts", () => ({
	useInbox: (status: string) => {
		mocks.inboxCalls.push(status);
		// Mirror the server list contract: the pending queue returns only
		// pending shares, while all returns every outcome.
		const items =
			status === "pending"
				? mocks.items.filter((item) => item.status === "pending")
				: mocks.items;
		return {
			data: { items },
			isError: mocks.loadError,
			isPending: false,
			refetch: mocks.refetch,
		};
	},
	useAcceptInboxShare: () => ({ mutateAsync: mocks.accept }),
	useDeclineInboxShare: () => ({ mutateAsync: mocks.decline }),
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
	useSwitchAccountClassificationKind: () => ({
		mutateAsync: mocks.classificationSwitch,
	}),
}));

// The three instants a share can be dated by stay days apart, so a test
// that sees the wrong one in the UI cannot pass by coincidence: the
// transaction happened Mar 3, posted Mar 10, and was received Mar 15.
const TRANSACTION_TIME = Date.UTC(2024, 2, 3, 12) / 1000;
const POSTED_TIME = Date.UTC(2024, 2, 10, 12) / 1000;
const FIRST_RECEIVED_AT = Date.UTC(2024, 2, 15, 12, 30) / 1000;
const SECOND_RECEIVED_AT = Date.UTC(2024, 2, 18, 12, 30) / 1000;

function literalAmount(expression: string): Transaction["amount"] {
	return {
		resolver: "expression",
		config: { expression },
		inputs: {},
	};
}

function transaction(
	id: string,
	name: string,
	overrides: Partial<Transaction> = {},
): Transaction {
	return {
		id,
		name,
		amount: literalAmount("100"),
		destinations: ["checking"],
		enabled: true,
		postedTime: POSTED_TIME,
		sourceAccountId: null,
		transactionTime: TRANSACTION_TIME,
		...overrides,
	};
}

/** The day and clock readings of an instant in the viewer's time zone,
 * as separate parts so the assertion holds however the page joins them. */
function viewerDateTimeParts(seconds: number): [string, string] {
	const instant = new Date(seconds * 1000);
	return [
		new Intl.DateTimeFormat(undefined, {
			month: "short",
			day: "numeric",
		}).format(instant),
		new Intl.DateTimeFormat(undefined, {
			hour: "numeric",
			minute: "2-digit",
		}).format(instant),
	];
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
		evidence: [],
		...extra,
	};
}

function share(
	id: string,
	name: string,
	overrides: Partial<InboxShareItem> = {},
): InboxShareItem {
	return {
		kind: "share",
		ownerUserId: "owner",
		transactionId: id,
		status: "pending",
		receivedAt: FIRST_RECEIVED_AT,
		fixedAmount: 100,
		transaction: transaction(id, name),
		...overrides,
	};
}

beforeEach(() => {
	mocks.items = [
		share("one", "First share", { senderDisplayName: "Maya Chen" }),
		share("two", "Second share"),
	];
	mocks.inboxCalls = [];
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
		mocks.notifyError,
		mocks.notifySuccess,
		mocks.classificationDismiss,
		mocks.classificationDismissBatch,
		mocks.classificationSwitch,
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
					enabled: true,
					color: null,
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
					enabled: true,
					color: null,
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

describe("InboxPage share presentation", () => {
	it("heads each share with its sender and when it was received", () => {
		mocks.items = [
			share("one", "First share", { senderDisplayName: "Maya Chen" }),
			share("two", "Second share", { receivedAt: SECOND_RECEIVED_AT }),
		];
		render(<InboxPage />);

		const first = screen.getByRole("article", {
			name: "Shared transaction one",
		});
		expect(first.textContent).toContain("Shared by Maya Chen");
		expect(first.textContent).toContain("Received");
		const [receivedDay, receivedTime] = viewerDateTimeParts(FIRST_RECEIVED_AT);
		expect(first.textContent).toContain(receivedDay);
		expect(first.textContent).toContain(receivedTime);

		const second = screen.getByRole("article", {
			name: "Shared transaction two",
		});
		expect(second.textContent).toContain("Sender unavailable");
		expect(second.textContent).not.toContain("Shared by");
		expect(second.textContent).toContain("Received");
		const [secondReceivedDay, secondReceivedTime] =
			viewerDateTimeParts(SECOND_RECEIVED_AT);
		expect(second.textContent).toContain(secondReceivedDay);
		expect(second.textContent).toContain(secondReceivedTime);
	});

	it("previews each share as a canonical transaction row dated by the transaction itself", () => {
		const secondTransactionTime = Date.UTC(2024, 2, 5, 12) / 1000;
		mocks.items = [
			share("one", "First share", { senderDisplayName: "Maya Chen" }),
			share("two", "Second share", {
				receivedAt: SECOND_RECEIVED_AT,
				fixedAmount: 40,
				transaction: transaction("two", "Second share", {
					amount: literalAmount("40"),
					destinations: [],
					sourceAccountId: "source-account",
					transactionTime: secondTransactionTime,
				}),
			}),
		];
		render(<InboxPage />);

		for (const [name, day, amount] of [
			["First share", "Mar 3, 2024", "+$100.00"],
			["Second share", "Mar 5, 2024", "−$40.00"],
		] as const) {
			const row = screen.getByRole("row", { name: new RegExp(name) });
			expect(within(row).getByRole("rowheader").textContent).toContain(
				`Transaction date ${day}`,
			);
			expect(within(row).getByRole("cell").textContent).toBe(amount);
		}
	});
});

describe("InboxPage archive", () => {
	it("defaults to the pending inbox behind an Archived button, with no tabs", () => {
		render(<InboxPage />);

		expect(
			screen.getByRole("heading", { name: "Inbox", level: 2 }),
		).toBeTruthy();
		const archivedButton = screen.getByRole("button", { name: "Archived" });
		expect(archivedButton.querySelector("svg")).toBeTruthy();
		expect(screen.queryAllByRole("tab")).toHaveLength(0);
		expect(mocks.inboxCalls).toContain("pending");

		const first = screen.getByRole("article", {
			name: "Shared transaction one",
		});
		// Its canonical row is the whole preview. The inbox is pending by
		// definition, so no pending badge repeats that either.
		expect(within(first).queryByText("New")).toBeNull();
		expect(within(first).queryByText("Pending")).toBeNull();
		expect(within(first).getAllByRole("button")).toHaveLength(2);
		expect(
			within(first).getByRole("button", { name: "Accept and save a copy" }),
		).toBeTruthy();
		expect(within(first).getByRole("button", { name: "Decline" })).toBeTruthy();
	});

	it("swaps to the archive of resolved outcomes only", async () => {
		const user = userEvent.setup();
		mocks.items = [
			share("waiting", "Waiting share"),
			share("done", "Done share", {
				status: "accepted",
				copyTransactionId: "copy-1",
			}),
			share("refused", "Refused share", {
				status: "declined",
			}),
			share("withdrawn", "Withdrawn share", {
				status: "canceled",
			}),
		];
		render(<InboxPage />);
		await user.click(screen.getByRole("button", { name: "Archived" }));

		expect(
			screen.getByRole("heading", { name: "Archived", level: 2 }),
		).toBeTruthy();
		const backButton = screen.getByRole("button", { name: "Back to inbox" });
		expect(backButton.querySelector("svg")).toBeTruthy();
		expect(mocks.inboxCalls).toContain("all");
		expect(screen.queryAllByRole("tab")).toHaveLength(0);
		expect(screen.queryByText("New")).toBeNull();

		// A pending share stays in the inbox and never appears here.
		expect(
			screen.queryByRole("article", { name: "Shared transaction waiting" }),
		).toBeNull();

		// Resolved outcomes are quiet metadata, with no decision controls
		// left to offer.
		for (const [id, outcome] of [
			["done", "Accepted"],
			["refused", "Declined"],
			["withdrawn", "Canceled"],
		] as const) {
			const card = screen.getByRole("article", {
				name: `Shared transaction ${id}`,
			});
			expect(card.textContent).toContain(outcome);
			expect(card.querySelector('[data-slot="badge"]')).toBeNull();
			expect(within(card).queryByRole("button")).toBeNull();
		}
		expect(
			screen.getByRole("article", { name: "Shared transaction done" })
				.textContent,
		).toContain("Independent copy saved in your records.");

		await user.click(backButton);
		expect(
			screen.getByRole("heading", { name: "Inbox", level: 2 }),
		).toBeTruthy();
		expect(
			screen.getByRole("article", { name: "Shared transaction waiting" }),
		).toBeTruthy();
		expect(
			screen.queryByRole("article", { name: "Shared transaction done" }),
		).toBeNull();
	});

	it("shows an archived empty state when nothing has resolved", async () => {
		const user = userEvent.setup();
		mocks.items = [share("waiting", "Waiting share")];
		render(<InboxPage />);
		await user.click(screen.getByRole("button", { name: "Archived" }));

		expect(screen.getByText("Nothing archived")).toBeTruthy();
		expect(
			screen.queryByRole("article", { name: "Shared transaction waiting" }),
		).toBeNull();
	});
});

describe("InboxPage activity", () => {
	it("shows live Analysis work and what each covers", async () => {
		const user = userEvent.setup();
		render(<InboxPage />);
		await user.click(screen.getByText("Activity", { selector: "summary" }));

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

		const summary = screen.getByText("Activity", { selector: "summary" });
		const details = summary.closest("details");
		expect(details).toBeTruthy();
		expect((details as HTMLDetailsElement).open).toBe(false);
		expect(screen.getByText("Inbox could not be loaded.")).toBeTruthy();

		await user.click(summary);
		expect((details as HTMLDetailsElement).open).toBe(true);
		// The failure stays above the disclosure; opening Activity does not
		// replace the inbox list the way the old tab did.
		expect(screen.getByText("Inbox could not be loaded.")).toBeTruthy();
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
		await user.click(screen.getByText("Activity", { selector: "summary" }));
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
		await user.click(screen.getByText("Activity", { selector: "summary" }));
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
		await user.click(screen.getByText("Activity", { selector: "summary" }));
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
		await user.click(screen.getByText("Activity", { selector: "summary" }));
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
		await user.click(screen.getByText("Activity", { selector: "summary" }));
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
		await user.click(screen.getByText("Activity", { selector: "summary" }));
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
		await user.click(screen.getByText("Activity", { selector: "summary" }));
		expect(
			screen.queryByRole("heading", { name: "Account notices" }),
		).toBeNull();
	});

	it("groups classification notices and switches kind or dismisses", async () => {
		const user = userEvent.setup();
		mocks.notices = noticeBatch();
		// The real switch hook invalidates the notices query on success;
		// this seam drops the switched notice the same way.
		mocks.classificationSwitch.mockImplementation(
			async ({ notice }: { notice: { classificationId: string } }) => {
				mocks.notices = mocks.notices.map((batch) => ({
					...batch,
					notices: (batch.notices as Array<Record<string, unknown>>).filter(
						(noticeRow) =>
							noticeRow.classificationId !== notice.classificationId,
					),
				}));
			},
		);
		render(<InboxPage />);
		await user.click(screen.getByText("Activity", { selector: "summary" }));

		expect(
			screen.getByRole("heading", { name: "Account notices" }),
		).toBeTruthy();
		const first = screen.getByRole("listitem", {
			name: "Travel Rewards Card, automatically identified as a card",
		});
		expect(first.textContent).toContain("Automatically identified as a card.");
		expect(first.textContent).not.toContain("calls it a credit card");
		expect(first.querySelector("svg")).toBeTruthy();
		expect(within(first).queryByRole("button", { name: "Undo" })).toBeNull();
		const second = screen.getByRole("listitem", {
			name: "Sapphire Preferred, automatically identified as a card",
		});
		expect(second.textContent).not.toContain("card brand");

		const trigger = within(first).getByLabelText(
			"Account type for Travel Rewards Card",
		);
		expect(trigger.textContent).toContain("Credit card");
		await user.click(trigger);
		const options = await screen.findAllByRole("option");
		expect(options.map((option) => option.textContent)).toEqual([
			"Cash & savings",
			"Investments",
			"Property",
			"Credit card",
			"Debt",
		]);
		await user.click(
			await screen.findByRole("option", { name: "Cash & savings" }),
		);
		await waitFor(() =>
			expect(mocks.classificationSwitch).toHaveBeenCalledWith({
				notice: expect.objectContaining({
					classificationId: "class-1",
					accountId: "account-1",
					enabled: true,
				}),
				kind: "cash",
			}),
		);
		expect(mocks.notifySuccess).toHaveBeenCalledWith(
			"account-classification",
			"Marked as Cash & savings.",
		);
		await waitFor(() =>
			expect(
				screen.queryByRole("listitem", {
					name: "Travel Rewards Card, automatically identified as a card",
				}),
			).toBeNull(),
		);

		await user.click(within(second).getByRole("button", { name: "Dismiss" }));
		expect(mocks.classificationDismiss).toHaveBeenCalledWith("class-2");
	});

	it("keeps the notice and shows the error when a switch is refused", async () => {
		const user = userEvent.setup();
		mocks.notices = noticeBatch();
		mocks.classificationSwitch.mockRejectedValue(
			new Error("A debt account cannot hold a positive bank balance."),
		);
		render(<InboxPage />);
		await user.click(screen.getByText("Activity", { selector: "summary" }));

		const first = screen.getByRole("listitem", {
			name: "Travel Rewards Card, automatically identified as a card",
		});
		await user.click(
			within(first).getByLabelText("Account type for Travel Rewards Card"),
		);
		await user.click(await screen.findByRole("option", { name: "Debt" }));
		await waitFor(() =>
			expect(mocks.notifyError).toHaveBeenCalledWith(
				"account-classification",
				"A debt account cannot hold a positive bank balance.",
			),
		);
		expect(mocks.classificationSwitch).toHaveBeenCalledWith(
			expect.objectContaining({ kind: "debt" }),
		);
		expect(
			screen.getByRole("listitem", {
				name: "Travel Rewards Card, automatically identified as a card",
			}).textContent,
		).toContain("Credit card");
	});

	it("dismisses a whole sync batch from the group action", async () => {
		const user = userEvent.setup();
		mocks.notices = noticeBatch();
		render(<InboxPage />);
		await user.click(screen.getByText("Activity", { selector: "summary" }));

		await user.click(screen.getByRole("button", { name: "Dismiss all" }));
		expect(mocks.classificationDismissBatch).toHaveBeenCalledWith("batch-1");
		expect(mocks.notifySuccess).toHaveBeenCalledWith(
			"account-classification",
			"Notices dismissed.",
		);
	});
});
