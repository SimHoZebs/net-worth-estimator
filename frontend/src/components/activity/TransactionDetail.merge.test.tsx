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

// End-to-end merge coverage through the real detail panel: the production
// merge core in TransactionDetail (claim move, then hold removal) runs
// against the mock server, whose settle-candidate endpoint is seeded from
// the test. The claimed void hold and the competing-claim case both enter
// through the same panel a user clicks.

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

describe("real detail panel merge", () => {
	it("moves a claimed vanished hold's claim to the posted charge and removes the hold", async () => {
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
		const transactions = server.model.transactions as unknown as Array<
			Record<string, unknown>
		>;
		expect(transactions.some((row) => row.id === HOLD_ID)).toBe(false);
		const posted = transactions.find((row) => row.id === POSTED_ID);
		expect(posted?.claim).toEqual(CLAIM);
	});

	it("moves a claimed pending hold's claim and removes the hold", async () => {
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
		const transactions = server.model.transactions as unknown as Array<
			Record<string, unknown>
		>;
		expect(transactions.some((row) => row.id === HOLD_ID)).toBe(false);
		const posted = transactions.find((row) => row.id === POSTED_ID);
		expect(posted?.claim).toEqual(CLAIM);
	});

	it("keeps merge disabled when the posted charge records a different occurrence", async () => {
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
		renderHoldDetail(displayHold());

		const merge = await openSuggestions();
		expect((merge as HTMLButtonElement).disabled).toBe(true);
		expect(screen.getByText(/release one claim before merging/i)).toBeTruthy();
	});
});
