import { render, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { PlannedPurchaseSummary } from "@/api/generated/model/plannedPurchaseSummary.ts";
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
		setAsidePerPaycheck: null,
		...overrides,
	};
}

function placement(
	overrides: Partial<PlannedPurchaseSummary> = {},
): PlannedPurchaseSummary {
	return {
		purchaseId: "laptop",
		status: "placed",
		buyDate: "2026-03-10",
		paycheckDate: "2026-03-10",
		savedByHorizon: null,
		reason: null,
		...overrides,
	};
}

function viewItem(overrides: Partial<PurchaseViewItem> = {}): PurchaseViewItem {
	return {
		purchase: purchase(),
		priority: 1,
		accountName: "Checking",
		placement: placement(),
		...overrides,
	};
}

describe("purchase inspector", () => {
	it("reads the earliest allowed date and buy date from the served placement", () => {
		render(
			<PurchaseInspector
				item={viewItem({
					purchase: purchase({ startDate: "2026-03-01" }),
					placement: placement({ buyDate: "2026-03-10" }),
				})}
				onClose={vi.fn()}
			/>,
		);

		const dialog = screen.getByRole("dialog", { name: "Laptop" });
		expect(within(dialog).getByText("Earliest allowed")).toBeTruthy();
		expect(within(dialog).getByText("Mar 1, 2026")).toBeTruthy();
		expect(within(dialog).getAllByText("Mar 10, 2026").length).toBeGreaterThan(
			0,
		);
	});

	it("hides edit, remove and bought-it actions when locked or server read only", () => {
		render(
			<PurchaseInspector
				item={viewItem({ purchase: purchase({ readOnly: true }) })}
				locked
				onClose={vi.fn()}
				onEdit={vi.fn()}
				onRemove={vi.fn()}
				onBought={vi.fn()}
			/>,
		);

		const dialog = screen.getByRole("dialog", { name: "Laptop" });
		expect(within(dialog).queryByRole("button", { name: "Edit" })).toBeNull();
		expect(within(dialog).queryByRole("button", { name: "Remove" })).toBeNull();
		expect(
			within(dialog).queryByRole("button", { name: "Bought it" }),
		).toBeNull();
	});

	it("offers Edit, Remove, Bought it and move up/down", () => {
		const onEdit = vi.fn();
		const onRemove = vi.fn();
		const onBought = vi.fn();
		const onMove = vi.fn();
		render(
			<PurchaseInspector
				item={viewItem()}
				onClose={vi.fn()}
				onEdit={onEdit}
				onRemove={onRemove}
				onBought={onBought}
				onMove={onMove}
				canMoveUp
				canMoveDown={false}
			/>,
		);
		const dialog = screen.getByRole("dialog", { name: "Laptop" });
		within(dialog).getByRole("button", { name: "Edit" }).click();
		within(dialog).getByRole("button", { name: "Remove" }).click();
		within(dialog).getByRole("button", { name: "Bought it" }).click();
		within(dialog).getByRole("button", { name: "Move Laptop up" }).click();
		expect(onEdit).toHaveBeenCalled();
		expect(onRemove).toHaveBeenCalled();
		expect(onBought).toHaveBeenCalled();
		expect(onMove).toHaveBeenCalledWith(-1);
		expect(
			within(dialog).getByRole("button", { name: "Move Laptop down" }),
		).toHaveProperty("disabled", true);
	});
});
