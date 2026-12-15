import { act, renderHook, waitFor } from "@testing-library/react";
import type { FormEvent } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { AccountBalanceRow } from "../../api/generated/model/accountBalanceRow.ts";
import type { FinancialModel } from "../../api/contracts.ts";
import type { Account } from "../../domain/model.ts";
import { todayIso } from "../../domain/format.ts";
import { accountBalanceFixtureRow } from "../../mocks/accountBalances.ts";
import { stubTestServer } from "../../mocks/waypointServer.ts";
import {
	setupQueryScope,
	ServerQueryWrapper,
	teardownQueryScope,
} from "../../mocks/testScope.tsx";
import { serverQueryClient } from "../../state/serverQuery.ts";
import {
	balancesQueryKey,
	getAccountBalances,
	userResourceKey,
} from "../../state/workspaceResources.ts";
import { useAccountEdit } from "./useAccountEdit.ts";

const CHECKPOINT_AT = "2026-01-01T10:00:00Z";
const checkpointInstant = Date.parse(CHECKPOINT_AT) / 1000;

function account(balance = 100): Account {
	return {
		id: "cash",
		name: "Cash",
		kind: "cash",
		enabled: true,
		archived: false,
		balance,
		minBalance: 0,
		maxBalance: null,
		color: null,
		observedOn: "2026-01-01",
		balanceCheck: true,
		source: "Manual entry",
		readOnly: false,
		observedAt: checkpointInstant,
		observedBalance: 100,
		availableBalance: null,
		displayBasis: "available",
		statementClosingDay: null,
		statementClosingDaySource: null,
	};
}

function serverWith({
	transactions = [],
}: {
	transactions?: FinancialModel["transactions"];
} = {}) {
	const server = stubTestServer(undefined, undefined, [
		accountBalanceFixtureRow(account()),
	]);
	server.model.accounts = [server.model.accounts[0]!];
	server.model.accounts[0]!.name = "Cash";
	server.model.checkpoints = [
		{ AccountId: "cash", Balance: 100, observedAt: checkpointInstant },
	];
	server.model.transactions = transactions;
	server.model.schedules = [];
	return server;
}

function seedLatestRows(balance: number) {
	const row = account(balance) as unknown as AccountBalanceRow;
	serverQueryClient().setQueryData(balancesQueryKey(), {
		accounts: [row],
		asOf: todayIso(),
		revision: "test",
	});
	serverQueryClient().setQueryData(userResourceKey("terms"), {
		paymentTerms: [],
		revision: "test",
	});
}

function submit(edit: ReturnType<typeof useAccountEdit>) {
	return act(async () => {
		await edit.submit({ preventDefault: vi.fn() } as unknown as FormEvent);
	});
}

function patches(server: ReturnType<typeof stubTestServer>) {
	return server.calls.filter(
		(call) => call.method === "PATCH" && call.url === "/v1/accounts/cash",
	);
}

beforeEach(() => {
	setupQueryScope();
});

afterEach(() => {
	teardownQueryScope();
});

describe("authoritative balance editing", () => {
	it("saves the drafted total at the selected time and refreshes existing rows", async () => {
		const server = serverWith();
		seedLatestRows(100);
		const hook = renderHook(() => useAccountEdit(account(), false), {
			wrapper: ServerQueryWrapper,
		});
		act(() => hook.result.current.update({ balance: "125" }, "balance"));
		await waitFor(() => {
			expect(hook.result.current.balanceAtTime).toBe(100);
			expect(hook.result.current.saveBlocked).toBe(false);
		});
		const selected = hook.result.current.observedAt!;
		await submit(hook.result.current);
		await waitFor(() => expect(hook.result.current.saving).toBe(false));
		expect(patches(server)).toHaveLength(1);
		expect(patches(server)[0]!.body).toMatchObject({
			balance: 125,
			observedAt: Math.floor(Date.parse(`${selected}Z`) / 1000),
		});
		expect(getAccountBalances()?.accounts[0]?.balance).toBe(125);
		expect(
			server.calls.every(
				(call) =>
					call.url.startsWith("/v1/accounts/balances") ||
					call.url.startsWith("/v1/checkpoints") ||
					call.url.startsWith("/v1/transactions") ||
					call.url.startsWith("/v1/schedules") ||
					call.url === "/v1/accounts/cash",
			),
		).toBe(true);
	});

	it("replaces the balance at the same instant instead of layering another delta", async () => {
		const server = serverWith();
		seedLatestRows(100);
		const selected = "2026-02-01T12:00:00";
		const hook = renderHook(
			({ row }: { row: Account }) => useAccountEdit(row, false),
			{
				initialProps: { row: account() },
				wrapper: ServerQueryWrapper,
			},
		);
		act(() => hook.result.current.setObservedAt(selected));
		act(() => hook.result.current.update({ balance: "125" }, "balance"));
		await waitFor(() => {
			expect(hook.result.current.balanceAtTime).toBe(100);
			expect(hook.result.current.saveBlocked).toBe(false);
		});
		await submit(hook.result.current);
		await waitFor(() => expect(hook.result.current.saving).toBe(false));

		hook.rerender({ row: account(125) });
		act(() => hook.result.current.setObservedAt(selected));
		act(() => hook.result.current.update({ balance: "150" }, "balance"));
		await waitFor(() => {
			expect(hook.result.current.balanceAtTime).toBe(125);
			expect(hook.result.current.saveBlocked).toBe(false);
		});
		await submit(hook.result.current);
		await waitFor(() => expect(hook.result.current.saving).toBe(false));

		const writes = patches(server);
		expect(writes).toHaveLength(2);
		expect(writes[0]!.body).toMatchObject({ balance: 125 });
		expect(writes[1]!.body).toMatchObject({ balance: 150 });
		const at = Math.floor(Date.parse(`${selected}Z`) / 1000);
		expect(
			writes.every(
				(write) => (write.body as { observedAt: number }).observedAt === at,
			),
		).toBe(true);
		expect(
			server.model.checkpoints.filter(
				(checkpoint) =>
					checkpoint.AccountId === "cash" && checkpoint.observedAt === at,
			),
		).toEqual([{ AccountId: "cash", Balance: 150, observedAt: at }]);
	});

	it("shows a loan floor below zero in the editor", async () => {
		serverWith();
		seedLatestRows(100);
		const loan: Account = {
			...account(-5000),
			id: "loan",
			name: "Loan",
			kind: "debt",
			balance: -5000,
			minBalance: -5000,
		};
		const hook = renderHook(() => useAccountEdit(loan, false), {
			wrapper: ServerQueryWrapper,
		});
		expect(hook.result.current.draft.minBalance).toBe("-5000");
		await submit(hook.result.current);
		await waitFor(() => expect(hook.result.current.saving).toBe(false));
		expect(hook.result.current.error).toBeNull();
	});

	it("accepts editing the protected balance below zero", async () => {
		const server = serverWith();
		seedLatestRows(100);
		const hook = renderHook(() => useAccountEdit(account(), false), {
			wrapper: ServerQueryWrapper,
		});
		act(() => hook.result.current.update({ minBalance: "-5000" }, "protected"));
		await submit(hook.result.current);
		await waitFor(() => expect(hook.result.current.saving).toBe(false));
		expect(hook.result.current.error).toBeNull();
		expect(patches(server)[0]!.body).toMatchObject({ minBalance: -5000 });
	});

	it("loads and saves a backdated balance at its own exact cut", async () => {
		const server = serverWith();
		seedLatestRows(100);
		const selected = "2025-12-31T12:00:00";
		server.setBalanceRowsForCut(`${selected}Z`, [
			accountBalanceFixtureRow({
				...account(0),
				observedOn: "2025-12-31",
				observedAt: null,
				observedBalance: null,
				balanceCheck: false,
			}),
		]);
		const hook = renderHook(() => useAccountEdit(account(), false), {
			wrapper: ServerQueryWrapper,
		});
		act(() => hook.result.current.setObservedAt(selected));
		act(() => hook.result.current.update({ balance: "80" }, "balance"));
		await waitFor(() => {
			expect(hook.result.current.balanceAtTime).toBe(0);
			expect(hook.result.current.saveBlocked).toBe(false);
		});
		await submit(hook.result.current);
		await waitFor(() => expect(hook.result.current.saving).toBe(false));
		expect(patches(server)[0]!.body).toMatchObject({
			balance: 80,
			observedAt: Math.floor(Date.parse(`${selected}Z`) / 1000),
		});
		server.setBalanceRowsForCut(`${selected}Z`, [
			accountBalanceFixtureRow({ ...account(80), observedBalance: 80 }),
		]);
		const historical = await server.fetcher(
			`/v1/accounts/balances?asOf=${encodeURIComponent(`${selected}Z`)}`,
			{ method: "GET" },
		);
		const body = await historical.json();
		expect(body.accounts[0].balance).toBe(80);
		expect(getAccountBalances()?.accounts[0]?.balance).toBe(100);
	});

	it("does not write a checkpoint when the drafted balance matches the selected-time total", async () => {
		const income: FinancialModel["transactions"][number] = {
			id: "income",
			name: "Income",
			sourceAccountId: null,
			destinations: ["cash"],
			amount: { resolver: "expression", config: { expression: "100" } },
			postedTime: Date.parse("2026-01-02T12:00:00Z") / 1000,
			transactionTime: Date.parse("2026-01-02T12:00:00Z") / 1000,
			enabled: true,
			source: "user",
			pending: false,
			void: false,
		} as FinancialModel["transactions"][number];
		const server = serverWith({ transactions: [income] });
		seedLatestRows(200);
		const hook = renderHook(() => useAccountEdit(account(200), false), {
			wrapper: ServerQueryWrapper,
		});
		const selected = "2026-01-01T12:00:00";
		server.setBalanceRows([
			accountBalanceFixtureRow({
				...account(200),
				observedOn: "2026-01-03",
				observedAt: Date.parse("2026-01-03T12:00:00Z") / 1000,
				observedBalance: 200,
			}),
		]);
		server.setBalanceRowsForCut(`${selected}Z`, [
			accountBalanceFixtureRow(account(100)),
		]);
		act(() => hook.result.current.setObservedAt(selected));
		act(() => hook.result.current.update({ balance: "100" }, "balance"));
		await waitFor(() => {
			expect(hook.result.current.balanceAtTime).toBe(100);
			expect(hook.result.current.saveBlocked).toBe(false);
		});
		await submit(hook.result.current);
		await waitFor(() => expect(hook.result.current.saving).toBe(false));
		const writes = patches(server);
		expect(writes).toHaveLength(1);
		expect(writes[0]!.body).not.toHaveProperty("balance");
		expect(writes[0]!.body).not.toHaveProperty("observedAt");
		expect(getAccountBalances()?.accounts[0]?.balance).toBe(200);
	});

	it("keeps future observed times accepted by the existing write policy", async () => {
		const server = serverWith();
		seedLatestRows(100);
		const hook = renderHook(() => useAccountEdit(account(), false), {
			wrapper: ServerQueryWrapper,
		});
		const selected = new Date(Date.now() + 365 * 86_400_000)
			.toISOString()
			.slice(0, 19);
		act(() => hook.result.current.setObservedAt(selected));
		act(() => hook.result.current.update({ balance: "150" }, "balance"));
		await waitFor(() => {
			expect(hook.result.current.balanceAtTime).toBe(100);
			expect(hook.result.current.saveBlocked).toBe(false);
		});
		await submit(hook.result.current);
		await waitFor(() => expect(hook.result.current.saving).toBe(false));
		expect(hook.result.current.error).toBeNull();
		expect(patches(server)[0]!.body).toMatchObject({
			balance: 150,
			observedAt: Math.floor(Date.parse(`${selected}Z`) / 1000),
		});
		expect(getAccountBalances()?.accounts[0]?.balance).toBe(100);
	});
});

function card(
	statementClosingDay: number | null,
	statementClosingDaySource: string | null = null,
): Account {
	return {
		...account(0),
		id: "card",
		name: "Card",
		kind: "credit_card",
		statementClosingDay,
		statementClosingDaySource,
		kindSource: null,
	};
}

describe("closing day editor", () => {
	it("unknown shows empty draft and clears back to unknown", async () => {
		const server = serverWith();
		const acc = card(19);
		server.model.accounts = [
			{
				...acc,
				statementClosingDay: 19,
				statementClosingDaySource: "owner",
				kindSource: null,
			},
		];
		server.model.checkpoints = [
			{ AccountId: "card", Balance: 0, observedAt: checkpointInstant },
		];
		const { result } = renderHook(() => useAccountEdit(acc, false), {
			wrapper: ServerQueryWrapper,
		});
		// starts with stored day
		expect(result.current.draft.statementClosingDay).toBe("19");
		act(() => result.current.update({ statementClosingDay: "" }, "closingDay"));
		expect(result.current.draft.statementClosingDay).toBe("");
	});
	it("unknown stored value shows empty", () => {
		const server = serverWith();
		const acc = card(null);
		server.model.accounts = [
			{
				...acc,
				statementClosingDay: null,
				statementClosingDaySource: null,
				kindSource: null,
			},
		];
		server.model.checkpoints = [
			{ AccountId: "card", Balance: 0, observedAt: checkpointInstant },
		];
		const { result } = renderHook(() => useAccountEdit(acc, false), {
			wrapper: ServerQueryWrapper,
		});
		expect(result.current.draft.statementClosingDay).toBe("");
	});
});
