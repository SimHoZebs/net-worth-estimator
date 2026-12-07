import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { PlannedPurchaseSummary } from "@/api/generated/model/plannedPurchaseSummary.ts";
import type { PlannedPurchase } from "../../domain/model.ts";
import type { PurchaseReorder, PurchaseViewItem } from "./purchase.types.ts";
import { PurchaseRow } from "./PurchaseRow.tsx";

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

function renderRow({
	item,
	reorder,
	onInspect = vi.fn(),
	setAside,
}: {
	item: PurchaseViewItem;
	reorder?: PurchaseReorder;
	onInspect?: (purchase: PlannedPurchase) => void;
	setAside?: { amount: number; index: number; total: number };
}) {
	return render(
		<ol>
			<PurchaseRow
				item={item}
				onInspect={onInspect}
				reorder={reorder}
				setAside={setAside}
			/>
		</ol>,
	);
}

describe("purchase row reorder contract", () => {
	it("renders a static row without reorder controls", () => {
		const saved = purchase();
		const onInspect = vi.fn();
		renderRow({ item: viewItem({ purchase: saved }), onInspect });

		expect(screen.queryByRole("button", { name: /^Move / })).toBeNull();
		fireEvent.click(
			screen.getByRole("button", {
				name: `Inspect ${saved.name}, priority 1`,
			}),
		);
		expect(onInspect).toHaveBeenCalledWith(saved);
	});

	it("disables only the unavailable bound and moves in the enabled direction", () => {
		const first = purchase({ id: "first", name: "First" });
		const firstOnMove = vi.fn();
		const firstRender = renderRow({
			item: viewItem({ purchase: first }),
			reorder: { onMove: firstOnMove, canMoveUp: false, canMoveDown: true },
		});

		const firstUp = screen.getByRole("button", {
			name: "Move First up",
		}) as HTMLButtonElement;
		const firstDown = screen.getByRole("button", {
			name: "Move First down",
		}) as HTMLButtonElement;
		expect(firstUp.disabled).toBe(true);
		expect(firstDown.disabled).toBe(false);
		fireEvent.click(firstDown);
		expect(firstOnMove).toHaveBeenCalledWith(first, 1);
		firstRender.unmount();

		const last = purchase({ id: "last", name: "Last" });
		const lastOnMove = vi.fn();
		renderRow({
			item: viewItem({ purchase: last }),
			reorder: { onMove: lastOnMove, canMoveUp: true, canMoveDown: false },
		});

		const lastUp = screen.getByRole("button", {
			name: "Move Last up",
		}) as HTMLButtonElement;
		const lastDown = screen.getByRole("button", {
			name: "Move Last down",
		}) as HTMLButtonElement;
		expect(lastUp.disabled).toBe(false);
		expect(lastDown.disabled).toBe(true);
		fireEvent.click(lastUp);
		expect(lastOnMove).toHaveBeenCalledWith(last, -1);
	});

	it("disables both directions for a locked row", () => {
		const saved = purchase();
		const onMove = vi.fn();
		renderRow({
			item: viewItem({ purchase: saved }),
			reorder: {
				onMove,
				canMoveUp: true,
				canMoveDown: true,
				locked: true,
			},
		});

		const up = screen.getByRole("button", {
			name: `Move ${saved.name} up`,
		}) as HTMLButtonElement;
		const down = screen.getByRole("button", {
			name: `Move ${saved.name} down`,
		}) as HTMLButtonElement;
		expect(up.disabled).toBe(true);
		expect(down.disabled).toBe(true);
		fireEvent.click(up);
		fireEvent.click(down);
		expect(onMove).not.toHaveBeenCalled();
	});

	it("disables both directions for a server read-only purchase", () => {
		const saved = purchase({ readOnly: true });
		const onMove = vi.fn();
		renderRow({
			item: viewItem({ purchase: saved }),
			reorder: { onMove, canMoveUp: true, canMoveDown: true },
		});

		const up = screen.getByRole("button", {
			name: `Move ${saved.name} up`,
		}) as HTMLButtonElement;
		const down = screen.getByRole("button", {
			name: `Move ${saved.name} down`,
		}) as HTMLButtonElement;
		expect(up.disabled).toBe(true);
		expect(down.disabled).toBe(true);
		fireEvent.click(up);
		fireEvent.click(down);
		expect(onMove).not.toHaveBeenCalled();
	});

	it("shows Saving $X · N of M for a set-aside draw", () => {
		renderRow({
			item: viewItem({ purchase: purchase({ amount: 2400 }) }),
			setAside: { amount: 800, index: 2, total: 3 },
		});
		expect(screen.getByText("Saving $800.00 · 2 of 3")).toBeTruthy();
	});
});
