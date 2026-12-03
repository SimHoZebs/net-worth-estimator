import {
	fireEvent,
	render,
	screen,
	waitFor,
	within,
} from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { PlannedPurchaseSummary } from "@/api/generated/model/plannedPurchaseSummary.ts";
import type { PlannedPurchase } from "../../domain/model.ts";

const removeSavedPurchase = vi.fn(async (_id: string) => true);

vi.mock("../../state/useSafeSpendingSummary.ts", () => ({
	useSafeSpendingSummary: () => ({
		data: summaryData,
		isPending: false,
		isError: false,
		refetch: vi.fn(),
	}),
}));

let summaryData: {
	paychecks: unknown[];
	plannedPurchases: PlannedPurchaseSummary[];
} = { paychecks: [], plannedPurchases: [] };

let savedPurchases: PlannedPurchase[] = [];

vi.mock("../../state/savedState.ts", () => ({
	useSavedAccounts: () => [],
	useSavedPurchases: () => savedPurchases,
	useSavedStartDate: () => "2026-11-26",
}));

vi.mock("../../state/useUserScope.ts", () => ({
	useUserReadOnly: () => false,
}));

vi.mock("../../state/purchaseWrites.ts", () => ({
	moveSavedPurchase: vi.fn(async () => ({ ok: true, next: null })),
	removeSavedPurchase: (id: string) => removeSavedPurchase(id),
}));

import { PlannedPurchasePanel } from "./PlannedPurchasePanel.tsx";

const purchase: PlannedPurchase = {
	id: "headphones",
	name: "Headphones",
	amount: 350,
	fromId: "card-a",
	startDate: "2026-11-26",
	enabled: true,
	readOnly: false,
	setAsidePerPaycheck: null,
};

beforeEach(() => {
	removeSavedPurchase.mockClear();
	savedPurchases = [purchase];
	summaryData = { paychecks: [], plannedPurchases: [] };
});

describe("PlannedPurchasePanel Bought it flow", () => {
	it("Bought it removes the purchase through the existing delete with explanatory copy", async () => {
		summaryData = {
			paychecks: [],
			plannedPurchases: [
				{
					purchaseId: "headphones",
					status: "placed",
					buyDate: "2026-11-30",
					paycheckDate: "2026-11-30",
					savedByHorizon: null,
					reason: null,
				},
			],
		};
		render(<PlannedPurchasePanel />);

		// open inspector
		fireEvent.click(screen.getByRole("tab", { name: "Priority" }));
		fireEvent.click(
			screen.getByRole("button", { name: "Inspect Headphones, priority 1" }),
		);

		const dialog = screen.getByRole("dialog", { name: "Headphones" });
		fireEvent.click(within(dialog).getByRole("button", { name: "Bought it" }));

		// confirmation explains it was removed because the real charge now counts
		const confirm = await screen.findByRole("alertdialog");
		expect(
			within(confirm).getByText(
				"Removes the purchase because the real charge now counts.",
			),
		).toBeTruthy();
		fireEvent.click(within(confirm).getByRole("button", { name: "Bought it" }));

		await waitFor(() =>
			expect(removeSavedPurchase).toHaveBeenCalledWith("headphones"),
		);
	});
});
