import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { Transaction } from "../../domain/model.ts";
import { financialModelFixture } from "../../mocks/financialModel.ts";
import { TransactionCategory } from "./TransactionCategory.tsx";

const mocks = vi.hoisted(() => ({
	rows: null as Transaction[] | null,
	categorizeTransaction: vi.fn(),
	performSave: vi.fn(),
}));

vi.mock("../../state/savedState.ts", () => ({
	useSavedTransactions: () => mocks.rows,
}));
vi.mock("@/api/generated/endpoints.ts", async (importOriginal) => ({
	...(await importOriginal<typeof import("@/api/generated/endpoints.ts")>()),
	categorizeTransaction: mocks.categorizeTransaction,
}));
vi.mock("../../state/workspaceResources.ts", async (importOriginal) => ({
	...(await importOriginal<
		typeof import("../../state/workspaceResources.ts")
	>()),
	refreshTransactions: vi.fn(),
}));
vi.mock("../../state/workspaceWrites.ts", async (importOriginal) => ({
	...(await importOriginal<typeof import("../../state/workspaceWrites.ts")>()),
	performSave: mocks.performSave,
}));

function savedRow(overrides: Partial<Transaction> = {}): Transaction {
	return {
		...financialModelFixture.transactions[0]!,
		id: "saved",
		kind: "transaction",
		category: "FOOD_AND_DRINK",
		categorySource: "bank",
		...overrides,
	};
}

function renderCategory() {
	return render(<TransactionCategory transactionId="saved" />);
}

beforeEach(() => {
	mocks.rows = null;
	mocks.categorizeTransaction.mockReset();
	mocks.categorizeTransaction.mockResolvedValue(undefined);
	mocks.performSave.mockReset();
	mocks.performSave.mockImplementation(async ({ call }) => {
		await call();
		return true;
	});
});

describe("transaction category canonical metadata", () => {
	it("shows an explicit disabled loading state before canonical rows arrive", () => {
		renderCategory();
		const trigger = screen.getByRole("combobox", {
			name: /Category Loading category/,
		}) as HTMLButtonElement;
		expect(trigger.disabled).toBe(true);
		expect(trigger.textContent).toContain("Loading category…");
		expect(trigger.textContent).not.toContain("Not categorized");
		expect(trigger.getAttribute("aria-busy")).toBe("true");
	});

	it("uses the saved row's category and source without stale prop values", async () => {
		const user = userEvent.setup();
		const { rerender } = renderCategory();
		mocks.rows = [savedRow()];
		rerender(<TransactionCategory transactionId="saved" />);
		expect(screen.getByText("Food & drink")).toBeTruthy();
		expect(screen.getByText("From your bank")).toBeTruthy();

		fireEvent.click(screen.getByRole("combobox", { name: /Category/ }));
		await user.click(await screen.findByRole("option", { name: "Travel" }));
		await waitFor(() =>
			expect(mocks.categorizeTransaction).toHaveBeenCalledWith("saved", {
				category: "TRAVEL",
			}),
		);

		mocks.rows = [savedRow({ category: "TRAVEL", categorySource: "user" })];
		rerender(<TransactionCategory transactionId="saved" />);
		expect(screen.getByText("Travel")).toBeTruthy();
		expect(screen.getByText("Set by you")).toBeTruthy();
		fireEvent.click(screen.getByRole("button", { name: "Use automatic" }));
		await waitFor(() =>
			expect(mocks.categorizeTransaction).toHaveBeenLastCalledWith("saved", {
				category: null,
			}),
		);
	});

	it("states when the canonical row is missing after loading", () => {
		mocks.rows = [];
		renderCategory();
		const trigger = screen.getByRole("combobox", {
			name: /Category Category unavailable/,
		}) as HTMLButtonElement;
		expect(trigger.disabled).toBe(true);
		expect(trigger.textContent).toContain("Category unavailable");
		expect(screen.queryByRole("button", { name: "Use automatic" })).toBeNull();
	});
});
