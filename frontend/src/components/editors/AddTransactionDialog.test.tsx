import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

const mocks = vi.hoisted(() => ({
	recordTransaction: vi.fn(),
	performSave: vi.fn(),
	accounts: [
		{
			id: "checking",
			name: "Checking",
			kind: "cash",
			enabled: true,
			color: null,
			minBalance: null,
			maxBalance: null,
			statementClosingDay: 0,
		},
	],
}));

vi.mock("@/api/generated/endpoints.ts", async (importOriginal) => ({
	...(await importOriginal<typeof import("@/api/generated/endpoints.ts")>()),
	recordTransaction: mocks.recordTransaction,
}));
vi.mock("../../state/workspaceWrites.ts", () => ({
	performSave: mocks.performSave,
}));
vi.mock("../../state/workspaceResources.ts", () => ({
	refreshTransactions: vi.fn(),
	useTransactionCatalog: () => ({ data: { items: [] } }),
}));
vi.mock("../../state/savedState.ts", () => ({
	useSavedAccounts: () => mocks.accounts,
	useSavedStartDate: () => "2026-01-01",
}));
vi.mock("../../state/scheduleOccurrences.ts", () => ({
	useClaimOccurrenceOptions: () => [],
}));

const { AddTransactionDialog } = await import("./AddTransactionDialog.tsx");

beforeEach(() => {
	vi.clearAllMocks();
});

describe("AddTransactionDialog", () => {
	it("a server rejection keeps the entered fields and surfaces the issue", async () => {
		mocks.performSave.mockImplementation(
			async ({ onRejected }: { onRejected?: (message: string) => void }) => {
				onRejected?.("Review amount (usd). (transaction.amount.invalid)");
				return false;
			},
		);
		const onSaved = vi.fn();
		const user = userEvent.setup();
		render(<AddTransactionDialog onSaved={onSaved} onClose={vi.fn()} />);

		await user.type(screen.getByLabelText("Transaction name"), "Coffee shop");
		const amount = screen.getByLabelText("Amount") as HTMLInputElement;
		await user.clear(amount);
		await user.type(amount, "12.34");
		await user.click(screen.getByRole("button", { name: "Add transaction" }));

		expect(
			await screen.findByText(
				"Review amount (usd). (transaction.amount.invalid)",
			),
		).toBeTruthy();
		// Fields are kept for retry; nothing is closed.
		expect(onSaved).not.toHaveBeenCalled();
		expect(
			(screen.getByLabelText("Transaction name") as HTMLInputElement).value,
		).toBe("Coffee shop");
		expect(amount.value).toBe("12.34");
	});
});
