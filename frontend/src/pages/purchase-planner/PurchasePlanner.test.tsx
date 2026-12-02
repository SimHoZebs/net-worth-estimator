import { fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { PlannedPurchase } from "../../domain/model.ts";
import type {
	PurchasePlannerActions,
	PurchasePlannerData,
	PurchaseViewItem,
} from "./purchase.types.ts";
import { PurchasePlanner } from "./PurchasePlanner.tsx";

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

function renderPlanner({
	data,
	locked,
	...actions
}: {
	data: PurchasePlannerData;
	locked?: boolean;
} & PurchasePlannerActions) {
	return render(<PurchasePlanner data={data} locked={locked} {...actions} />);
}

describe("purchase planner data contract", () => {
	it("renders the loading state instead of inferring readiness from empty data", () => {
		renderPlanner({
			data: { status: "loading" },
			locked: true,
			onAdd: vi.fn(),
		});

		expect(
			screen
				.getByLabelText("Loading planned purchases")
				.getAttribute("aria-busy"),
		).toBe("true");
		expect(screen.getByLabelText("Loading purchase totals")).toBeTruthy();
		expect(screen.getByLabelText("Loading purchase views")).toBeTruthy();
		expect(screen.getByLabelText("Loading purchases")).toBeTruthy();
		expect(screen.queryByText("No planned purchases")).toBeNull();
	});

	it("renders ready empty data as the empty state", () => {
		renderPlanner({
			data: { status: "ready", items: [], projectionEnd: "2026-12-31" },
		});

		expect(screen.getByText("No planned purchases")).toBeTruthy();
		expect(screen.queryByLabelText("Loading planned purchases")).toBeNull();
		expect(screen.queryByRole("tab")).toBeNull();
	});

	it("blocks mutations while locked but keeps inspection available", () => {
		const onAdd = vi.fn();
		const onEdit = vi.fn();
		const onRemove = vi.fn();
		const onMove = vi.fn();
		const saved = purchase();

		renderPlanner({
			data: {
				status: "ready",
				items: [viewItem({ purchase: saved })],
				projectionEnd: "2026-12-31",
			},
			locked: true,
			onAdd,
			onEdit,
			onRemove,
			onMove,
		});

		const add = screen.getByRole("button", {
			name: /Add purchase/,
		}) as HTMLButtonElement;
		expect(add.disabled).toBe(true);
		fireEvent.click(add);
		expect(onAdd).not.toHaveBeenCalled();

		const moveUp = screen.getByRole("button", {
			name: `Move ${saved.name} up`,
		}) as HTMLButtonElement;
		expect(moveUp.disabled).toBe(true);
		fireEvent.click(moveUp);
		expect(onMove).not.toHaveBeenCalled();

		fireEvent.click(
			screen.getByRole("button", {
				name: `Inspect ${saved.name}, priority 1`,
			}),
		);
		const dialog = screen.getByRole("dialog", { name: saved.name });
		expect(
			within(dialog).queryByRole("button", { name: "Edit purchase" }),
		).toBeNull();
		expect(within(dialog).queryByRole("button", { name: "Remove" })).toBeNull();
		expect(onEdit).not.toHaveBeenCalled();
		expect(onRemove).not.toHaveBeenCalled();
	});

	it("keeps cached rows visible while their projection dates recalculate", () => {
		const saved = purchase();

		renderPlanner({
			data: {
				status: "ready",
				items: [viewItem({ purchase: saved, outcome: { kind: "pending" } })],
				projectionEnd: "2026-12-31",
			},
			onEdit: vi.fn(),
			onRemove: vi.fn(),
		});

		expect(screen.getByText("Calculating dates…")).toBeTruthy();
		expect(screen.queryByText(/not yet dated/)).toBeNull();
		expect(screen.getByText("Calculating date")).toBeTruthy();

		fireEvent.click(
			screen.getByRole("button", {
				name: `Inspect ${saved.name}, priority 1`,
			}),
		);
		const dialog = screen.getByRole("dialog", { name: saved.name });
		expect(within(dialog).getByText("Mar 1, 2026")).toBeTruthy();
		expect(
			within(dialog).getByText(
				"The purchase projection is still being evaluated.",
			),
		).toBeTruthy();
	});

	it("uses the ready horizon for purchases without a projection date", () => {
		renderPlanner({
			data: {
				status: "ready",
				items: [viewItem({ outcome: { kind: "not-scheduled" } })],
				projectionEnd: "2026-12-31",
			},
		});

		fireEvent.click(screen.getByRole("tab", { name: "Schedule" }));
		expect(
			screen.getByText(/No date found before Dec 31, 2026\./),
		).toBeTruthy();
	});
});
