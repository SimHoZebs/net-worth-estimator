import { beforeEach, describe, expect, it, vi } from "vitest";
import { switchAccountClassificationKind } from "./accountClassifications.ts";

const mocks = vi.hoisted(() => ({
	persist: vi.fn(),
	balances: undefined as Array<Record<string, unknown>> | undefined,
}));

vi.mock("./accountKind.ts", async (importOriginal) => ({
	...(await importOriginal<typeof import("./accountKind.ts")>()),
	persistSyncedAccountKind: mocks.persist,
}));

vi.mock("./workspaceResources.ts", () => ({
	getAccountBalances: () =>
		mocks.balances === undefined
			? undefined
			: {
					accounts: mocks.balances,
					asOf: "2026-01-01",
					revision: null,
				},
	useAccountBalances: () => ({
		data: undefined,
		isPending: false,
		isError: false,
	}),
	reloadWorkspace: vi.fn(),
}));

const notice = {
	accountId: "acc-1",
	accountName: "Travel Rewards Card",
	enabled: true,
	color: "#abcdef",
};

function balanceRow(balance: number) {
	return [
		{
			id: "acc-1",
			name: "Travel Rewards Card",
			balance,
			enabled: true,
			color: "#123456",
			kind: "credit_card",
		},
	];
}

beforeEach(() => {
	mocks.persist.mockReset().mockResolvedValue(true);
	mocks.balances = balanceRow(-40);
});

describe("switchAccountClassificationKind", () => {
	it("persists the picked kind through the synced-kind write, suppressing the shared toasts", async () => {
		await switchAccountClassificationKind(notice, "cash");

		expect(mocks.persist).toHaveBeenCalledWith(
			{
				id: "acc-1",
				name: "Travel Rewards Card",
				enabled: true,
				color: "#abcdef",
			},
			"cash",
			undefined,
			undefined,
			{
				suppressToast: true,
				successMessage: false,
				onRejected: expect.any(Function),
			},
		);
	});

	it("refuses debt on a positive bank balance without writing", async () => {
		mocks.balances = balanceRow(4200);

		await expect(
			switchAccountClassificationKind(notice, "debt"),
		).rejects.toThrow(/positive bank balance/);
		expect(mocks.persist).not.toHaveBeenCalled();
	});

	it("surfaces the server rejection message when the write is refused", async () => {
		const message =
			"This card still has confirmed statement allocations. Dismiss them before changing its account kind.";
		mocks.persist
			.mockReset()
			.mockImplementation(
				async (
					...args: [
						unknown,
						unknown,
						unknown,
						unknown,
						{ onRejected?: (message: string) => void },
					]
				) => {
					args[4].onRejected?.(message);
					return false;
				},
			);

		await expect(
			switchAccountClassificationKind(notice, "cash"),
		).rejects.toThrow(message);
	});

	it("falls back to a generic message when the write fails silently", async () => {
		mocks.persist.mockReset().mockResolvedValue(false);

		await expect(
			switchAccountClassificationKind(notice, "cash"),
		).rejects.toThrow("The account kind could not be changed.");
	});

	it("refuses without writing when the balance row is not loaded", async () => {
		mocks.balances = undefined;

		await expect(
			switchAccountClassificationKind(notice, "cash"),
		).rejects.toThrow(/could not be loaded/);
		expect(mocks.persist).not.toHaveBeenCalled();
	});
});
