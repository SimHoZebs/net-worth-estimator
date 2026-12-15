import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { FinancialModel } from "../../api/contracts.ts";
import { scheduleTransaction } from "../../domain/accountActivity.ts";
import type { Account, Transaction } from "../../domain/model.ts";
import { modelFixture, stubTestServer } from "../../mocks/waypointServer.ts";
import {
	setupQueryScope,
	ServerQueryWrapper,
	teardownQueryScope,
} from "../../mocks/testScope.tsx";
import { TransactionDetail } from "./TransactionDetail.tsx";

// Merge coverage through the real detail panel, limited to what the mock
// server can honestly support: the merge button's state, the single merge
// call it makes, closing on success, and the error shown when the mock
// rejects a competing claim. Whether the claim moved and the hold's keys
// were suppressed is pinned in Go handler tests against the real gate.

const HOLD_ID = "hold-1";
const POSTED_ID = "posted-1";
const CLAIM = { scheduleId: "rent", occurrenceDate: "2026-10-15" };

function stamp(day: string): number {
	return Math.floor(Date.parse(`${day}T12:00:00Z`) / 1000);
}

function amount(expression: string) {
	return {
		resolver: "expression",
		config: { expression },
		inputs: {},
	} as FinancialModel["transactions"][number]["amount"];
}

function wireModel(hold: {
	pending: boolean;
	void: boolean;
	enabled: boolean;
	postedClaim?: { scheduleId: string; occurrenceDate: string } | null;
}): FinancialModel {
	return {
		...modelFixture(),
		transactions: [
			{
				id: HOLD_ID,
				name: "Corner Store hold",
				sourceAccountId: "cash",
				destinations: null,
				amount: amount("42.10"),
				postedTime: hold.pending || hold.void ? 0 : stamp("2026-10-15"),
				transactionTime: stamp("2026-10-15"),
				enabled: hold.enabled,
				source: "banksync",
				pending: hold.pending,
				void: hold.void,
				claim: CLAIM,
			},
			{
				id: POSTED_ID,
				name: "Corner Store",
				sourceAccountId: "cash",
				destinations: null,
				amount: amount("42.10"),
				postedTime: stamp("2026-10-16"),
				transactionTime: stamp("2026-10-16"),
				enabled: true,
				source: "banksync",
				pending: false,
				void: false,
				...(hold.postedClaim ? { claim: hold.postedClaim } : {}),
			},
		],
		schedules: [
			{
				id: "rent",
				name: "Rent",
				sourceAccountId: "cash",
				destinations: null,
				amount: amount("42.10"),
				recurrence: { unit: "month", interval: 1, monthlyMode: "byDate" },
				startDate: "2026-10-15",
				endDate: null,
				annualCap: null,
				priority: 1,
				enabled: true,
			},
		],
	};
}

function displayHold(overrides: Partial<Transaction> = {}): Transaction {
	return {
		id: HOLD_ID,
		name: "Corner Store hold",
		amount: 42.1,
		amountKnown: true,
		fromId: "cash",
		toId: null,
		destinations: [],
		kind: "transaction",
		startDate: "2026-10-15",
		endDate: null,
		annualIncrease: 0,
		enabled: false,
		claimScheduleId: CLAIM.scheduleId,
		claimOccurrenceDate: CLAIM.occurrenceDate,
		postedDate: null,
		pending: false,
		void: true,
		syncOwned: true,
		category: null,
		categorySource: null,
		transactionTime: stamp("2026-10-15"),
		...overrides,
	};
}

const accounts: Account[] = [
	{
		id: "cash",
		name: "Cash",
		kind: "cash",
		enabled: true,
		archived: false,
		balance: 100,
		minBalance: 0,
		maxBalance: null,
		color: null,
		observedOn: "2026-01-31",
		balanceCheck: true,
		source: "Manual entry",
		readOnly: false,
		displayBasis: "available",
	},
];

function renderHoldDetail(hold: Transaction, onClose = vi.fn()) {
	return {
		onClose,
		...render(
			<ServerQueryWrapper>
				<TransactionDetail
					transaction={scheduleTransaction({
						transaction: hold,
						accounts,
						startDate: "2026-01-31",
					})}
					savedTransaction={hold}
					accounts={accounts}
					onClose={onClose}
				/>
			</ServerQueryWrapper>,
		),
	};
}

async function openSuggestions() {
	const trigger = await screen.findByRole("button", {
		name: /Review 1 suggestion/,
	});
	fireEvent.click(trigger);
	return screen.findByRole("button", { name: /merge and remove hold/i });
}

beforeEach(() => {
	setupQueryScope();
});

afterEach(() => {
	teardownQueryScope();
});

function mergeCalls(server: ReturnType<typeof stubTestServer>) {
	return server.calls.filter(
		(call) =>
			call.method === "POST" &&
			call.url === `/v1/transactions/${HOLD_ID}/merge`,
	);
}

describe("real detail panel merge", () => {
	it("merges a claimed vanished hold through one server call and closes", async () => {
		const server = stubTestServer(
			undefined,
			wireModel({ pending: false, void: true, enabled: false }),
		);
		server.setSettleCandidates(HOLD_ID, [
			{
				transactionId: POSTED_ID,
				name: "Corner Store",
				amount: 42.1,
				date: "2026-10-16",
			},
		]);
		const { onClose } = renderHoldDetail(displayHold());

		const merge = await openSuggestions();
		expect((merge as HTMLButtonElement).disabled).toBe(false);
		fireEvent.click(merge);

		await waitFor(() => expect(onClose).toHaveBeenCalled());
		expect(mergeCalls(server)).toHaveLength(1);
		expect(mergeCalls(server)[0]?.body).toEqual({
			postedTransactionId: POSTED_ID,
		});
	});

	it("merges a claimed pending hold through one server call and closes", async () => {
		const server = stubTestServer(
			undefined,
			wireModel({ pending: true, void: false, enabled: true }),
		);
		server.setSettleCandidates(HOLD_ID, [
			{
				transactionId: POSTED_ID,
				name: "Corner Store",
				amount: 42.1,
				date: "2026-10-16",
			},
		]);
		const hold = displayHold({ pending: true, void: false, enabled: true });
		const { onClose } = renderHoldDetail(hold);

		const merge = await openSuggestions();
		expect((merge as HTMLButtonElement).disabled).toBe(false);
		fireEvent.click(merge);

		await waitFor(() => expect(onClose).toHaveBeenCalled());
		expect(mergeCalls(server)).toHaveLength(1);
	});

	it("shows the merge error and stays open when the posted charge records a different occurrence", async () => {
		const otherClaim = {
			scheduleId: "rent",
			occurrenceDate: "2026-10-22",
		};
		const server = stubTestServer(
			undefined,
			wireModel({
				pending: false,
				void: true,
				enabled: false,
				postedClaim: otherClaim,
			}),
		);
		server.setSettleCandidates(HOLD_ID, [
			{
				transactionId: POSTED_ID,
				name: "Corner Store",
				amount: 42.1,
				date: "2026-10-16",
				claimScheduleId: otherClaim.scheduleId,
				claimOccurrenceDate: otherClaim.occurrenceDate,
			},
		]);
		const { onClose } = renderHoldDetail(displayHold());

		const merge = await openSuggestions();
		expect((merge as HTMLButtonElement).disabled).toBe(false);
		fireEvent.click(merge);

		// The inline error shows the server's rejection reason verbatim,
		// with no retry hint retrying cannot fix.
		expect(
			await screen.findByText(/record different occurrences/i),
		).toBeTruthy();
		expect(screen.queryByText(/could not be merged\. Try again/i)).toBeNull();
		expect(onClose).not.toHaveBeenCalled();
		expect(mergeCalls(server)).toHaveLength(1);
	});
});
