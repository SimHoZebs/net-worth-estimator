import { render, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { PlannedPurchase } from "../../domain/model.ts";
import type { PurchaseViewItem } from "./purchase.types.ts";
import { PurchaseInspector } from "./PurchaseInspector.tsx";

function purchase(overrides: Partial<PlannedPurchase> = {}): PlannedPurchase {
	return {
		id: "laptop",
		name: "Laptop",
		amount: 500,
		fromId: "checking",
		startDate: "2026-03-01",
		enabled: true,
		readOnly: false,
		...overrides,
	};
}

function viewItem(overrides: Partial<PurchaseViewItem> = {}): PurchaseViewItem {
	return {
		purchase: purchase(),
		priority: 1,
		accountName: "Checking",
		outcome: { kind: "scheduled", date: "2026-03-10" },
		...overrides,
	};
}

describe("purchase inspector", () => {
	it("reads the earliest allowed date from the saved purchase", () => {
		render(
			<PurchaseInspector
				item={viewItem({
					purchase: purchase({ startDate: "2026-03-01" }),
					outcome: { kind: "scheduled", date: "2026-03-10" },
				})}
				onClose={vi.fn()}
			/>,
		);

		const dialog = screen.getByRole("dialog", { name: "Laptop" });
		expect(within(dialog).getByText("Earliest allowed")).toBeTruthy();
		expect(within(dialog).getByText("Mar 1, 2026")).toBeTruthy();
		expect(within(dialog).getByText("Mar 10, 2026")).toBeTruthy();
	});

	it("hides edit and remove actions when locked or server read only", () => {
		render(
			<PurchaseInspector
				item={viewItem({ purchase: purchase({ readOnly: true }) })}
				locked
				onClose={vi.fn()}
				onEdit={vi.fn()}
				onRemove={vi.fn()}
			/>,
		);

		const dialog = screen.getByRole("dialog", { name: "Laptop" });
		expect(
			within(dialog).queryByRole("button", { name: "Edit purchase" }),
		).toBeNull();
		expect(within(dialog).queryByRole("button", { name: "Remove" })).toBeNull();
	});
});
