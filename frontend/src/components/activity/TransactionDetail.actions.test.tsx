import {
	fireEvent,
	render,
	screen,
	waitFor,
	within,
} from "@testing-library/react";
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

// Click-through coverage for the detail menu actions against the mock
// server: delete, end schedule, the exclude toggle split by kind, and
// Make recurring with a user-chosen cadence.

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

function wireModel(): FinancialModel {
	return {
		...modelFixture(),
		transactions: [
			{
				id: "coffee",
				name: "Coffee",
				sourceAccountId: "cash",
				destinations: null,
				amount: amount("5"),
				postedTime: stamp("2026-10-15"),
				transactionTime: stamp("2026-10-15"),
				enabled: true,
				source: "manual",
				pending: false,
				void: false,
			},
		],
		schedules: [
			{
				id: "rent",
				name: "Rent",
				sourceAccountId: "cash",
				destinations: null,
				amount: amount("900"),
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

function displayTransaction(overrides: Partial<Transaction> = {}): Transaction {
	return {
		id: "coffee",
		name: "Coffee",
		amount: 5,
		amountKnown: true,
		fromId: "cash",
		toId: null,
		destinations: [],
		kind: "transaction",
		startDate: "2026-10-15",
		endDate: null,
		annualIncrease: 0,
		enabled: true,
		claimScheduleId: null,
		claimOccurrenceDate: null,
		postedDate: null,
		pending: false,
		void: false,
		syncOwned: false,
		category: null,
		categorySource: null,
		transactionTime: stamp("2026-10-15"),
		...overrides,
	};
}

function displaySchedule(overrides: Partial<Transaction> = {}): Transaction {
	return {
		...displayTransaction(),
		id: "rent",
		name: "Rent",
		amount: 900,
		kind: "schedule",
		...overrides,
	};
}

function renderDetail(saved: Transaction, onClose = vi.fn()) {
	return {
		onClose,
		...render(
			<ServerQueryWrapper>
				<TransactionDetail
					transaction={scheduleTransaction({
						transaction: saved,
						accounts,
						startDate: "2026-01-31",
					})}
					savedTransaction={saved}
					accounts={accounts}
					onClose={onClose}
				/>
			</ServerQueryWrapper>,
		),
	};
}

async function openMenu() {
	const trigger = await screen.findByRole("button", { name: "More options" });
	fireEvent.click(trigger);
}

type Server = ReturnType<typeof stubTestServer>;

function calls(server: Server, method: string, url: string) {
	return server.calls.filter(
		(call) => call.method === method && call.url === url,
	);
}

beforeEach(() => {
	setupQueryScope();
});

afterEach(() => {
	teardownQueryScope();
});

describe("transaction detail menu actions", () => {
	it("excludes a transaction from its account through the toggle and Save", async () => {
		const server = stubTestServer(undefined, wireModel());
		const { onClose } = renderDetail(displayTransaction());

		await openMenu();
		const toggle = await screen.findByRole("menuitemcheckbox", {
			name: /Exclude from account/,
		});
		fireEvent.click(toggle);

		const save = await screen.findByRole("button", { name: "Save changes" });
		await waitFor(() =>
			expect((save as HTMLButtonElement).disabled).toBe(false),
		);
		fireEvent.click(save);

		await waitFor(() => expect(onClose).toHaveBeenCalled());
		expect(calls(server, "POST", "/v1/transactions/coffee/amend")).toHaveLength(
			1,
		);
		expect(
			calls(server, "POST", "/v1/transactions/coffee/amend")[0]?.body,
		).toEqual({ enabled: false });
	});

	it("shows Excluded from account on a disabled transaction", async () => {
		stubTestServer(undefined, wireModel());
		renderDetail(displayTransaction({ enabled: false }));
		expect(await screen.findByText("Excluded from account")).toBeTruthy();
		await openMenu();
		expect(
			await screen.findByRole("menuitemcheckbox", {
				name: /Include in account/,
			}),
		).toBeTruthy();
	});

	it("excludes a schedule from projections through the toggle and Save", async () => {
		const server = stubTestServer(undefined, wireModel());
		const { onClose } = renderDetail(displaySchedule());

		await openMenu();
		const toggle = await screen.findByRole("menuitemcheckbox", {
			name: /Exclude from projections/,
		});
		fireEvent.click(toggle);

		const save = await screen.findByRole("button", { name: "Save changes" });
		await waitFor(() =>
			expect((save as HTMLButtonElement).disabled).toBe(false),
		);
		fireEvent.click(save);

		await waitFor(() => expect(onClose).toHaveBeenCalled());
		expect(calls(server, "POST", "/v1/schedules/rent/amend")).toHaveLength(1);
		expect(calls(server, "POST", "/v1/schedules/rent/amend")[0]?.body).toEqual({
			enabled: false,
		});
	});

	it("shows Excluded from projections on a disabled schedule", async () => {
		stubTestServer(undefined, wireModel());
		renderDetail(displaySchedule({ enabled: false }));
		expect(
			(await screen.findAllByText("Excluded from projections")).length,
		).toBeGreaterThan(0);
		expect(screen.queryByText("Excluded from account")).toBeNull();
		await openMenu();
		expect(
			await screen.findByRole("menuitemcheckbox", {
				name: /Include in projections/,
			}),
		).toBeTruthy();
	});

	it("deletes a transaction after confirmation", async () => {
		const server = stubTestServer(undefined, wireModel());
		const { onClose } = renderDetail(displayTransaction());

		await openMenu();
		fireEvent.click(
			await screen.findByRole("menuitem", { name: /Delete transaction/ }),
		);
		const dialog = await screen.findByRole("alertdialog");
		fireEvent.click(
			within(dialog).getByRole("button", { name: "Delete transaction" }),
		);

		await waitFor(() => expect(onClose).toHaveBeenCalled());
		expect(calls(server, "DELETE", "/v1/transactions/coffee")).toHaveLength(1);
	});

	it("deletes a schedule after confirmation", async () => {
		const server = stubTestServer(undefined, wireModel());
		const { onClose } = renderDetail(displaySchedule());

		await openMenu();
		fireEvent.click(
			await screen.findByRole("menuitem", { name: /Delete schedule/ }),
		);
		const dialog = await screen.findByRole("alertdialog");
		fireEvent.click(
			within(dialog).getByRole("button", { name: "Delete schedule" }),
		);

		await waitFor(() => expect(onClose).toHaveBeenCalled());
		expect(calls(server, "DELETE", "/v1/schedules/rent")).toHaveLength(1);
	});

	it("ends a schedule with a transaction on the chosen date", async () => {
		const server = stubTestServer(undefined, wireModel());
		const { onClose } = renderDetail(displaySchedule());

		await openMenu();
		fireEvent.click(
			await screen.findByRole("menuitem", {
				name: /End schedule with this transaction/,
			}),
		);
		const dialog = await screen.findByRole("alertdialog");
		const dateInput = within(dialog).getByLabelText("Transaction date");
		fireEvent.change(dateInput, { target: { value: "2026-10-20" } });
		fireEvent.click(
			within(dialog).getByRole("button", { name: "Record transaction" }),
		);

		await waitFor(() => expect(onClose).toHaveBeenCalled());
		const endCalls = calls(
			server,
			"POST",
			"/v1/schedules/rent/end-with-transaction",
		);
		expect(endCalls).toHaveLength(1);
		expect(endCalls[0]?.body).toEqual({ date: "2026-10-20" });
	});

	it("makes a transaction recurring with the chosen cadence", async () => {
		const server = stubTestServer(undefined, wireModel());
		const { onClose } = renderDetail(displayTransaction());

		await openMenu();
		fireEvent.click(
			await screen.findByRole("menuitem", { name: /Make recurring/ }),
		);
		const dialog = await screen.findByRole("alertdialog");
		// The cadence choice defaults to monthly; pick every 2 months instead.
		const interval = within(dialog).getByLabelText("Repeat every");
		fireEvent.change(interval, { target: { value: "2" } });
		fireEvent.click(
			within(dialog).getByRole("button", { name: "Create schedule" }),
		);

		await waitFor(() => expect(onClose).toHaveBeenCalled());
		const startCalls = calls(
			server,
			"POST",
			"/v1/transactions/coffee/schedule",
		);
		expect(startCalls).toHaveLength(1);
		expect(startCalls[0]?.body).toMatchObject({
			startDate: "2026-10-15",
			recurrence: { unit: "month", interval: 2, monthlyMode: "byDate" },
		});
	});

	it("blocks Make recurring while the interval text is not an integer 1–99", async () => {
		const server = stubTestServer(undefined, wireModel());
		const { onClose } = renderDetail(displayTransaction());

		await openMenu();
		fireEvent.click(
			await screen.findByRole("menuitem", { name: /Make recurring/ }),
		);
		const dialog = await screen.findByRole("alertdialog");
		const interval = within(dialog).getByLabelText("Repeat every");
		const create = within(dialog).getByRole("button", {
			name: "Create schedule",
		});

		for (const invalid of ["", "0", "100", "2.5"]) {
			fireEvent.change(interval, { target: { value: invalid } });
			expect(
				await within(dialog).findByText(
					"Enter a repeat interval from 1 to 99.",
				),
			).toBeTruthy();
			expect((create as HTMLButtonElement).disabled).toBe(true);
		}
		expect(
			calls(server, "POST", "/v1/transactions/coffee/schedule"),
		).toHaveLength(0);
		expect(onClose).not.toHaveBeenCalled();

		// A valid interval unblocks Create again.
		fireEvent.change(interval, { target: { value: "3" } });
		await waitFor(() =>
			expect((create as HTMLButtonElement).disabled).toBe(false),
		);
		expect(
			within(dialog).queryByText("Enter a repeat interval from 1 to 99."),
		).toBeNull();
	});

	it("shows the server message when a Make recurring attempt is rejected", async () => {
		const server = stubTestServer(undefined, wireModel());
		server.writeOnce(
			(method, path) =>
				method === "POST" && path === "/v1/transactions/coffee/schedule",
			{
				value: {},
				issues: [
					{
						severity: "error",
						code: "schedule.recurrence.invalid",
						message:
							"The weekly repeat days must include the first occurrence weekday.",
					},
				],
				saved: false,
				revision: "rev-1",
			},
		);
		const { onClose } = renderDetail(displayTransaction());

		await openMenu();
		fireEvent.click(
			await screen.findByRole("menuitem", { name: /Make recurring/ }),
		);
		const dialog = await screen.findByRole("alertdialog");
		fireEvent.click(
			within(dialog).getByRole("button", { name: "Create schedule" }),
		);

		expect(
			await within(dialog).findByText(
				/must include the first occurrence weekday/,
			),
		).toBeTruthy();
		expect(onClose).not.toHaveBeenCalled();
		expect(
			calls(server, "POST", "/v1/transactions/coffee/schedule"),
		).toHaveLength(1);

		// Closing and reopening the dialog clears the stale error.
		fireEvent.click(
			within(dialog).getByRole("button", { name: "Keep one-time" }),
		);
		await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
		await openMenu();
		fireEvent.click(
			await screen.findByRole("menuitem", { name: /Make recurring/ }),
		);
		const reopened = await screen.findByRole("alertdialog");
		expect(
			within(reopened).queryByText(/must include the first occurrence weekday/),
		).toBeNull();
	});
});
