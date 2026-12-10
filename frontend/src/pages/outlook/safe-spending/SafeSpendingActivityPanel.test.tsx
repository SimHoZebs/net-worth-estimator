import { fireEvent, render, screen, within } from "@testing-library/react";
import { useState, type ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { TransferLink } from "@/api/generated/model/transferLink.ts";
import type { SpendingActivity } from "@/api/generated/model/spendingActivity.ts";
import type { Account, Transaction } from "@/domain/model.ts";
import type { TransactionOrder } from "@/domain/transactionSort.ts";
import { financialModelFixture } from "@/mocks/financialModel.ts";
import { transaction } from "@/mocks/safeSpendingTestBuilders.ts";
import { summaryFixture } from "@/mocks/safeSpendingSummary.ts";
import { spendingActivity, spendingRow } from "@/mocks/spendingReview.ts";
import { SafeSpendingActivityPanel } from "./SafeSpendingActivityPanel.tsx";
import { toSafeSpendingActivity } from "./safeSpendingActivity.ts";

const queryState = vi.hoisted(() => ({
	links: [] as TransferLink[],
	analysisBatches: [] as string[][],
}));

vi.mock("@/state/analyses.ts", () => ({
	useTransferLinks: () => ({ data: { links: queryState.links } }),
}));
vi.mock("@/state/savedState.ts", () => ({
	useSavedAccounts: () => [],
	useSavedTransactions: () => [],
}));
vi.mock("../../../components/analysis/TransactionAnalysis.tsx", () => ({
	TransactionAnalysisProvider: ({
		transactionIds,
		children,
	}: {
		transactionIds: string[];
		children: ReactNode;
	}) => {
		queryState.analysisBatches.push(transactionIds);
		return children;
	},
	useTransactionBNPL: (transactionId: string) =>
		transactionId === "analyzed"
			? { review: { decision: "confirmed" } }
			: undefined,
}));
vi.mock("../../../components/activity/TransactionDetail.tsx", () => ({
	TransactionDetail: ({
		transaction,
		onClose,
	}: {
		transaction: { name: string };
		onClose: () => void;
	}) => (
		<div role="dialog" aria-label={transaction.name}>
			<button type="button" onClick={onClose}>
				Close detail
			</button>
		</div>
	),
}));

const checking: Account = financialModelFixture.accounts[0]!;
const card: Account = {
	...financialModelFixture.accounts[5]!,
	id: "card",
	name: "Test card",
	kind: "credit_card",
	maxBalance: null,
};
const accounts = [checking, card];
const summary = summaryFixture({
	periodStart: "2026-10-30",
	cashAsOf: "2026-11-30",
});

function Panel({
	rows,
	serverActivity,
	onOrder,
}: {
	rows: Transaction[];
	serverActivity: SpendingActivity;
	onOrder: (order: TransactionOrder) => void;
}) {
	const [order, setOrder] = useState<TransactionOrder>("newest");
	const activity = toSafeSpendingActivity({
		activity: serverActivity,
		savedTransactions: rows,
		accounts,
		order,
	});
	return (
		<SafeSpendingActivityPanel
			activity={activity}
			summary={summary}
			accounts={accounts}
			transactions={rows}
			readOnly={false}
			transactionOrder={order}
			onTransactionOrderChange={(next) => {
				setOrder(next);
				onOrder(next);
			}}
		/>
	);
}

function renderPanel(rows: Transaction[], serverActivity: SpendingActivity) {
	const onOrder = vi.fn();
	return {
		...render(
			<Panel rows={rows} serverActivity={serverActivity} onOrder={onOrder} />,
		),
		onOrder,
	};
}

beforeEach(() => {
	queryState.links = [];
	queryState.analysisBatches = [];
});

describe("safe spending transactions panel", () => {
	it("shows spent and per-card totals, sorted spending, and the recorded transfer section", () => {
		const { onOrder } = renderPanel(
			[
				transaction("older-card", {
					amount: 50,
					startDate: "2026-11-05",
				}),
				transaction("newer-cash", {
					fromId: checking.id,
					amount: 25,
					startDate: "2026-11-15",
				}),
				transaction("payment", {
					fromId: checking.id,
					toId: card.id,
					destinations: [card.id],
					amount: 80,
					startDate: "2026-11-19",
				}),
			],
			spendingActivity({
				spending: [
					spendingRow("newer-cash", {
						date: "2026-11-15",
						sortDate: "2026-11-15T00:00:00Z",
						amount: 25,
						spendingAmount: 25,
						sourceAccountId: checking.id,
					}),
					spendingRow("older-card", {
						date: "2026-11-05",
						sortDate: "2026-11-05T00:00:00Z",
						amount: 50,
						spendingAmount: 50,
					}),
				],
				byCard: [{ id: card.id, name: "Test card", amount: 50 }],
				total: 75,
				cashPayments: [
					spendingRow("payment", {
						date: "2026-11-19",
						sortDate: "2026-11-19T00:00:00Z",
						flow: "transfer",
						amount: 80,
						spendingAmount: 0,
						sourceAccountId: checking.id,
						destinations: [card.id],
					}),
				],
				cashPaymentsTotal: 80,
				count: 3,
			}),
		);
		expect(screen.getByText("Spent")).toBeTruthy();
		expect(screen.getByText("$75.00")).toBeTruthy();
		expect(screen.getByText("Test card")).toBeTruthy();
		expect(screen.getByText("$50.00")).toBeTruthy();
		expect(
			screen.getByRole("heading", { name: "Spending on open statements" }),
		).toBeTruthy();
		const spendingHeader = screen.getByRole("heading", {
			name: "Spending on open statements",
		}).parentElement!.parentElement!;
		expect(
			within(spendingHeader).getByRole("button", {
				name: /^Sort transactions: Newest first/,
			}),
		).toBeTruthy();
		expect(
			screen.getByRole("heading", { name: "Cash payments this period" }),
		).toBeTruthy();
		expect(screen.getByText("Recorded amounts · Oct 30 – Nov 30")).toBeTruthy();
		expect(screen.getByText("$80.00")).toBeTruthy();
		const spendingTable = screen.getByRole("table", {
			name: "Spending on open statements, grouped by date, newest first",
		});
		expect(
			within(spendingTable)
				.getAllByRole("row")
				.filter((row) => within(row).queryByRole("button", { name: /^View / }))
				.map((row) => row.textContent),
		).toEqual([
			expect.stringContaining("newer-cash"),
			expect.stringContaining("older-card"),
		]);
		fireEvent.click(
			screen.getByRole("button", { name: /^Sort transactions: Newest first/ }),
		);
		expect(onOrder).toHaveBeenCalledWith("oldest");
		const oldestTable = screen.getByRole("table", {
			name: "Spending on open statements, grouped by date, oldest first",
		});
		expect(
			within(oldestTable)
				.getAllByRole("row")
				.filter((row) => within(row).queryByRole("button", { name: /^View / }))
				.map((row) => row.textContent),
		).toEqual([
			expect.stringContaining("older-card"),
			expect.stringContaining("newer-cash"),
		]);
	});

	it("renders the exact empty state and a proven zero summary", () => {
		renderPanel(
			[],
			spendingActivity({
				byCard: [{ id: card.id, name: "Test card", amount: 0 }],
			}),
		);
		expect(
			screen.getByText("No spending on open statements yet."),
		).toBeTruthy();
		expect(screen.getAllByText("$0.00")).toHaveLength(2);
		expect(
			screen.queryByRole("heading", { name: "Cash payments this period" }),
		).toBeNull();
	});

	it("caps the cash subtitle at cashAsOf", () => {
		const capped = summaryFixture({
			periodStart: "2026-10-30",
			cashAsOf: "2026-11-17",
		});
		const rows = [
			transaction("payment", {
				fromId: checking.id,
				toId: card.id,
				destinations: [card.id],
				amount: 80,
				startDate: "2026-11-15",
			}),
		];
		const activity = toSafeSpendingActivity({
			activity: spendingActivity({
				cashPayments: [
					spendingRow("payment", {
						date: "2026-11-15",
						sortDate: "2026-11-15T00:00:00Z",
						flow: "transfer",
						amount: 80,
						spendingAmount: 0,
						sourceAccountId: checking.id,
						destinations: [card.id],
					}),
				],
				cashPaymentsTotal: 80,
				count: 1,
			}),
			savedTransactions: rows,
			accounts,
			order: "newest",
		});
		render(
			<SafeSpendingActivityPanel
				activity={activity}
				summary={capped}
				accounts={accounts}
				transactions={rows}
				readOnly={false}
				transactionOrder="newest"
				onTransactionOrderChange={() => {}}
			/>,
		);
		expect(screen.getByText("Recorded amounts · Oct 30 – Nov 17")).toBeTruthy();
	});

	it("keeps shared badges, signed amounts, transfer peers, batch analysis, and row click-through", () => {
		const rows = [
			transaction("pending", {
				name: "Pending charge",
				amount: 12.34,
				pending: true,
				enabled: false,
				syncOwned: true,
				claimScheduleId: null,
				claimOccurrenceDate: null,
				receiptIds: ["receipt-1", "receipt-2"],
			}),
			transaction("analyzed", {
				name: "Analyzed charge",
				amount: 40,
				receiptIds: ["receipt-3"],
				recognizedBusinessKey: "spotify",
			}),
			transaction("refund", {
				name: "Card refund",
				fromId: null,
				toId: card.id,
				destinations: [card.id],
				amount: 5,
				category: "FOOD_AND_DRINK_DINING_OUT",
			}),
			transaction("payment", {
				name: "Recorded card payment",
				fromId: checking.id,
				amount: 90,
			}),
			transaction("card-leg", {
				name: "Card payment leg",
				fromId: null,
				toId: card.id,
				destinations: [card.id],
				amount: 90,
			}),
		];
		queryState.links = [
			{
				legA: "payment",
				legB: "card-leg",
				actor: "owner",
				createdAt: 1,
				findingId: "finding",
			},
		];
		renderPanel(
			rows,
			spendingActivity({
				spending: [
					spendingRow("pending", {
						name: "Pending charge",
						amount: 12.34,
						spendingAmount: 12.34,
						pending: true,
					}),
					spendingRow("analyzed", {
						name: "Analyzed charge",
						amount: 40,
						spendingAmount: 40,
					}),
					spendingRow("refund", {
						name: "Card refund",
						direction: "in",
						flow: "income",
						amount: 5,
						spendingAmount: -5,
						sourceAccountId: null,
						destinations: [card.id],
					}),
				],
				byCard: [{ id: card.id, name: "Test card", amount: 47.34 }],
				total: 47.34,
				cashPayments: [
					spendingRow("payment", {
						name: "Recorded card payment",
						flow: "transfer",
						amount: 90,
						spendingAmount: 0,
						sourceAccountId: checking.id,
					}),
				],
				cashPaymentsTotal: 90,
				count: 4,
			}),
		);
		expect(screen.getByText("Pending", { exact: true })).toBeTruthy();
		expect(screen.getByText("2 receipts")).toBeTruthy();
		expect(screen.getByText("BNPL")).toBeTruthy();
		const analyzed = screen.getByRole("button", {
			name: /^View Analyzed charge /,
		});
		expect(
			analyzed.closest("tr")?.querySelector("img")?.getAttribute("src"),
		).toBe("/v1/assets/business-logos/spotify");
		expect(screen.getByText("−$12.34")).toBeTruthy();
		expect(screen.getByText("+$5.00")).toBeTruthy();
		// The pending-disabled unclaimed hold is evidence: $12.34 + $40.00
		// analyzed − $5.00 refund reaches both the Spent and per-card totals.
		expect(screen.getAllByText("$47.34")).toHaveLength(2);
		const payment = screen.getByRole("button", {
			name: /^View Recorded card payment /,
		});
		expect(
			within(payment.closest("tr") as HTMLElement).getByText("To Test card"),
		).toBeTruthy();
		expect(queryState.analysisBatches.at(-1)).toEqual([
			"analyzed",
			"pending",
			"refund",
			"payment",
		]);
		fireEvent.click(payment);
		const detail = screen.getByRole("dialog", {
			name: "Recorded card payment",
		});
		expect(detail).toBeTruthy();
		fireEvent.click(
			within(detail).getByRole("button", { name: "Close detail" }),
		);
		expect(screen.queryByRole("dialog")).toBeNull();
		expect(payment).toBeTruthy();
	});
});
