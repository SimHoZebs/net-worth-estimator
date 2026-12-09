import { cleanup, renderHook, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { acceptTestResource } from "../mocks/resource.ts";
import { stubTestServer } from "../mocks/waypointServer.ts";
import type {
	BackendPlannedPurchase,
	FinancialModel,
} from "../api/contracts.ts";
import { resetServerQueryCache } from "./serverQuery.ts";
import {
	useSavedAccounts,
	useSavedEvaluations,
	useSavedPurchases,
	useSavedScheduleTransactions,
	useSavedSchedules,
	useSavedStartDate,
	useSavedTransactions,
} from "./savedState.ts";

function emptyModel(): FinancialModel {
	return {
		sourcePath: "models/empty",
		accounts: [],
		checkpoints: [],
		evaluations: {
			financialIndependence: [],
			netWorthThreshold: [],
			accountBalance: [],
			transactionFulfillment: [],
			cycleFulfillment: [],
		},
		transactions: [],
		schedules: [],
		plannedPurchases: [],
	};
}

beforeEach(() => {
	acceptTestResource();
	resetServerQueryCache();
	vi.unstubAllGlobals();
});

afterEach(() => {
	cleanup();
	resetServerQueryCache();
	vi.unstubAllGlobals();
});

describe("saved rows", () => {
	it("returns null while queries have no data, then saved rows", async () => {
		stubTestServer();
		const accounts = renderHook(() => useSavedAccounts());
		const transactions = renderHook(() => useSavedTransactions());
		const rules = renderHook(() => useSavedSchedules());
		const evaluations = renderHook(() => useSavedEvaluations());
		const purchases = renderHook(() => useSavedPurchases());
		const startDate = renderHook(() => useSavedStartDate());
		expect(accounts.result.current).toBeNull();
		expect(transactions.result.current).toBeNull();
		expect(rules.result.current).toBeNull();
		expect(evaluations.result.current).toBeNull();
		expect(purchases.result.current).toBeNull();
		expect(startDate.result.current).toBeNull();

		await waitFor(() => expect(accounts.result.current).not.toBeNull());
		expect(
			accounts.result.current?.map((account) => account.id).sort(),
		).toEqual(["cash", "loan"]);
		await waitFor(() => expect(transactions.result.current).not.toBeNull());
		// The narrow transaction query carries transactions only; the fixture
		// model holds a rule and no transactions.
		expect(transactions.result.current).toEqual([]);
		await waitFor(() => expect(rules.result.current).not.toBeNull());
		expect(rules.result.current?.map((rule) => rule.id)).toEqual(["salary"]);
		expect(rules.result.current?.[0]?.recurrence).toMatchObject({
			unit: "month",
			interval: 1,
		});
		await waitFor(() => expect(evaluations.result.current).not.toBeNull());
		expect(evaluations.result.current).toMatchObject([
			{
				instanceId: "target",
				kind: "netWorthThreshold",
				config: { target: 500 },
			},
		]);
		await waitFor(() => expect(purchases.result.current).not.toBeNull());
		expect(purchases.result.current).toEqual([]);
		await waitFor(() => expect(startDate.result.current).not.toBeNull());
		expect(startDate.result.current).toBe("2026-01-31");
	});

	it("maps saved schedules to display transactions once at the boundary", async () => {
		stubTestServer();
		const schedules = renderHook(() => useSavedScheduleTransactions());
		expect(schedules.result.current).toBeNull();
		await waitFor(() => expect(schedules.result.current).not.toBeNull());
		expect(schedules.result.current?.map((row) => row.id)).toEqual(["salary"]);
		expect(schedules.result.current?.[0]).toMatchObject({
			kind: "schedule",
			name: "Salary",
		});
		const first = schedules.result.current;
		schedules.rerender();
		expect(schedules.result.current).toBe(first);
	});

	it("derives the saved start date without requesting balances", async () => {
		const server = stubTestServer();
		const startDate = renderHook(() => useSavedStartDate());
		await waitFor(() => expect(startDate.result.current).toBe("2026-01-31"));
		expect(
			server.calls.filter((call) => call.url.includes("/v1/accounts/balances")),
		).toEqual([]);
	});

	it("uses the transaction timestamp when the first row has no date", async () => {
		const transactionTime = Math.floor(
			Date.parse("2026-04-12T00:00:00Z") / 1000,
		);
		const postedTime = Math.floor(Date.parse("2026-04-14T00:00:00Z") / 1000);
		stubTestServer(undefined, {
			...emptyModel(),
			transactions: [
				{
					id: "stamp-only",
					name: "Stamp only",
					sourceAccountId: null,
					destinations: null,
					amount: {
						resolver: "expression",
						config: { expression: "10" },
						inputs: {},
					},
					transactionTime,
					postedTime,
					enabled: true,
				},
			],
		});
		const startDate = renderHook(() => useSavedStartDate());
		await waitFor(() => expect(startDate.result.current).toBe("2026-04-12"));
	});

	it("keeps the same output reference across rerenders with unchanged data", async () => {
		stubTestServer();
		const accounts = renderHook(() => useSavedAccounts());
		const transactions = renderHook(() => useSavedTransactions());
		const rules = renderHook(() => useSavedSchedules());
		const evaluations = renderHook(() => useSavedEvaluations());
		const purchases = renderHook(() => useSavedPurchases());
		const startDate = renderHook(() => useSavedStartDate());
		await waitFor(() => expect(accounts.result.current).not.toBeNull());
		await waitFor(() => expect(transactions.result.current).not.toBeNull());
		await waitFor(() => expect(rules.result.current).not.toBeNull());
		await waitFor(() => expect(evaluations.result.current).not.toBeNull());
		await waitFor(() => expect(purchases.result.current).not.toBeNull());
		await waitFor(() => expect(startDate.result.current).not.toBeNull());

		const firstAccounts = accounts.result.current;
		const firstRules = rules.result.current;
		const firstTransactions = transactions.result.current;
		const firstEvaluations = evaluations.result.current;
		const firstPurchases = purchases.result.current;
		accounts.rerender();
		rules.rerender();
		transactions.rerender();
		evaluations.rerender();
		purchases.rerender();
		startDate.rerender();
		expect(accounts.result.current).toBe(firstAccounts);
		expect(rules.result.current).toBe(firstRules);
		expect(transactions.result.current).toBe(firstTransactions);
		expect(evaluations.result.current).toBe(firstEvaluations);
		expect(purchases.result.current).toBe(firstPurchases);
	});

	it("returns loaded-empty arrays for a blank model instead of null", async () => {
		stubTestServer(undefined, emptyModel());
		const accounts = renderHook(() => useSavedAccounts());
		const transactions = renderHook(() => useSavedTransactions());
		const rules = renderHook(() => useSavedSchedules());
		const evaluations = renderHook(() => useSavedEvaluations());
		const purchases = renderHook(() => useSavedPurchases());
		await waitFor(() => expect(accounts.result.current).not.toBeNull());
		await waitFor(() => expect(transactions.result.current).not.toBeNull());
		await waitFor(() => expect(rules.result.current).not.toBeNull());
		await waitFor(() => expect(evaluations.result.current).not.toBeNull());
		await waitFor(() => expect(purchases.result.current).not.toBeNull());
		expect(accounts.result.current).toEqual([]);
		expect(transactions.result.current).toEqual([]);
		expect(rules.result.current).toEqual([]);
		expect(evaluations.result.current).toEqual([]);
		expect(purchases.result.current).toEqual([]);
	});

	it("reads the purchase queue from standalone rows", async () => {
		const laptop: BackendPlannedPurchase = {
			id: "laptop",
			name: "Laptop",
			fundingAccountId: "cash",
			cost: 500,
			earliestDate: "2026-02-01",
			priority: 1,
			enabled: true,
			setAsidePerPaycheck: null,
		};
		const chair: BackendPlannedPurchase = {
			...laptop,
			id: "chair",
			name: "Chair",
			cost: 150,
			priority: 0,
		};
		const server = stubTestServer(undefined, {
			...emptyModel(),
			plannedPurchases: [laptop, chair],
		});
		const purchases = renderHook(() => useSavedPurchases());
		await waitFor(() => expect(purchases.result.current).not.toBeNull());
		// The queue's own endpoint answers; the model document is not read.
		expect(server.modelFetches()).toHaveLength(0);
		// Queue priority does not depend on model order.
		expect(purchases.result.current).toEqual([
			{
				id: "chair",
				name: "Chair",
				amount: 150,
				fromId: "cash",
				startDate: "2026-02-01",
				enabled: true,
				readOnly: false,
				setAsidePerPaycheck: null,
			},
			{
				id: "laptop",
				name: "Laptop",
				amount: 500,
				fromId: "cash",
				startDate: "2026-02-01",
				enabled: true,
				readOnly: false,
				setAsidePerPaycheck: null,
			},
		]);
	});

	it("keeps wishlist rows out of saved transactions", async () => {
		stubTestServer(undefined, {
			...emptyModel(),
			plannedPurchases: [
				{
					id: "laptop",
					name: "Laptop",
					fundingAccountId: "cash",
					cost: 500,
					earliestDate: "2026-03-01",
					enabled: true,
					priority: 0,
					setAsidePerPaycheck: null,
				},
			],
		});
		const purchases = renderHook(() => useSavedPurchases());
		const transactions = renderHook(() => useSavedTransactions());
		await waitFor(() => expect(purchases.result.current).not.toBeNull());
		await waitFor(() => expect(transactions.result.current).not.toBeNull());
		expect(transactions.result.current).toEqual([]);
		expect(purchases.result.current).toEqual([
			{
				id: "laptop",
				name: "Laptop",
				amount: 500,
				fromId: "cash",
				startDate: "2026-03-01",
				enabled: true,
				readOnly: false,
				setAsidePerPaycheck: null,
			},
		]);
	});
});
