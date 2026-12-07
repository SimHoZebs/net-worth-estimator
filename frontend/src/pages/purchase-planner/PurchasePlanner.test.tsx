import { fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { PlannedPurchaseSummary } from "@/api/generated/model/plannedPurchaseSummary.ts";
import type { SafeSpendingSummary } from "@/api/generated/model/safeSpendingSummary.ts";
import type { PlannedPurchase } from "../../domain/model.ts";
import type {
	PurchasePlannerActions,
	PurchasePlannerData,
	PurchaseViewItem,
} from "./purchase.types.ts";
import {
	PurchasePlanner,
	PURCHASES_EMPTY_MESSAGE,
} from "./PurchasePlanner.tsx";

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

function renderPlanner({
	data,
	locked,
	summary,
	...actions
}: {
	data: PurchasePlannerData;
	locked?: boolean;
	summary?: SafeSpendingSummary | null;
} & PurchasePlannerActions) {
	return render(
		<PurchasePlanner
			data={data}
			locked={locked}
			summary={summary ?? null}
			accounts={[]}
			{...actions}
		/>,
	);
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
		expect(screen.queryByText(PURCHASES_EMPTY_MESSAGE)).toBeNull();
	});

	it("renders ready empty data as the empty state", () => {
		renderPlanner({ data: { status: "ready", items: [] } });

		expect(screen.getByText(PURCHASES_EMPTY_MESSAGE)).toBeTruthy();
		expect(screen.queryByLabelText("Loading planned purchases")).toBeNull();
		expect(screen.queryByRole("tab")).toBeNull();
	});

	it("blocks mutations while locked but keeps inspection available", () => {
		const onAdd = vi.fn();
		const onMove = vi.fn();
		const saved = purchase();

		renderPlanner({
			data: { status: "ready", items: [viewItem({ purchase: saved })] },
			locked: true,
			onAdd,
			onMove,
		});

		const add = screen.getByRole("button", {
			name: /Add purchase/,
		}) as HTMLButtonElement;
		expect(add.disabled).toBe(true);
		fireEvent.click(add);
		expect(onAdd).not.toHaveBeenCalled();

		fireEvent.click(screen.getByRole("tab", { name: "Priority" }));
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
		expect(within(dialog).queryByRole("button", { name: "Edit" })).toBeNull();
		expect(within(dialog).queryByRole("button", { name: "Remove" })).toBeNull();
	});

	it("places purchases under paychecks; saving shows set-aside progress; unplaced reasons; excluded", () => {
		const items = [
			viewItem({
				purchase: purchase({ id: "head", name: "Headphones", amount: 350 }),
				placement: placement({
					purchaseId: "head",
					buyDate: "2026-11-30",
					paycheckDate: "2026-11-30",
				}),
			}),
			viewItem({
				purchase: purchase({
					id: "laptop",
					name: "Laptop",
					amount: 2400,
					setAsidePerPaycheck: 800,
				}),
				placement: placement({
					purchaseId: "laptop",
					status: "saving",
					paycheckDate: "2027-02-28",
				}),
			}),
			viewItem({
				purchase: purchase({ id: "blocked", name: "Blocked thing" }),
				placement: placement({
					purchaseId: "blocked",
					status: "unplaced",
					reason: "blocked",
				}),
			}),
			viewItem({
				purchase: purchase({ id: "outside", name: "Outside thing" }),
				placement: placement({
					purchaseId: "outside",
					status: "unplaced",
					reason: "funding-account-outside-safe-spending",
				}),
			}),
			viewItem({
				purchase: purchase({ id: "unknown", name: "Unknown thing" }),
				placement: placement({
					purchaseId: "unknown",
					status: "unplaced",
					reason: "unknown",
				}),
			}),
			viewItem({
				purchase: purchase({ id: "far", name: "Far thing" }),
				placement: placement({
					purchaseId: "far",
					status: "unplaced",
					reason: "beyond-ledger",
					savedByHorizon: 1200,
				}),
			}),
			viewItem({
				purchase: purchase({ id: "big", name: "Big set aside" }),
				placement: placement({
					purchaseId: "big",
					status: "unplaced",
					reason: "set-aside-too-large",
				}),
			}),
			viewItem({
				purchase: purchase({ id: "off", name: "Off thing", enabled: false }),
				placement: placement({ purchaseId: "off", status: "excluded" }),
			}),
		];
		const summary = {
			paychecks: [
				{
					date: "2026-11-30",
					periodEnd: "2026-12-29",
					amount: 7449.65,
					received: true,
					statements: [],
					billsTotal: 0,
					bills: [],
					savingsGoal: 0,
					left: 6999.65,
					purchases: [{ purchaseId: "head", amount: 350, kind: "buy" }],
					purchasesTotal: 350,
				},
				{
					date: "2026-12-30",
					periodEnd: "2027-01-29",
					amount: 7449.65,
					received: false,
					statements: [],
					billsTotal: 0,
					bills: [],
					savingsGoal: 0,
					left: 6649.65,
					purchases: [{ purchaseId: "laptop", amount: 800, kind: "set-aside" }],
					purchasesTotal: 800,
				},
			],
			plannedPurchases: [],
			effectiveCardAccountIds: [],
		} as unknown as SafeSpendingSummary;
		renderPlanner({ data: { status: "ready", items }, summary });

		// placed: per-purchase segment + purchase row
		expect(screen.getByText(/Saving \$800\.00 · 1 of 1/)).toBeTruthy();
		// saving rows show Saving $800.00 · N of M
		// unplaced section with TERMS labels
		const unplaced = screen.getByRole("region", { name: "Unplaced" });
		expect(
			within(unplaced).getByText("Blocked by a higher priority purchase"),
		).toBeTruthy();
		expect(
			within(unplaced).getByText("Funding account isn't in Safe Spending"),
		).toBeTruthy();
		expect(within(unplaced).getByText("Unavailable")).toBeTruthy();
		expect(
			within(unplaced).getByText(/Doesn't fit in the next 12 months/),
		).toBeTruthy();
		expect(
			within(unplaced).getByText(
				"Set-aside is larger than a paycheck can spare",
			),
		).toBeTruthy();
		// beyond-ledger with savedByHorizon
		expect(within(unplaced).getByText(/Saved \$1,200\.00 by/)).toBeTruthy();
		// excluded section
		const excluded = screen.getByRole("region", { name: "Excluded" });
		expect(within(excluded).getByText("Off thing")).toBeTruthy();
	});

	it("defaults to paycheck cards and keeps a Priority view", () => {
		renderPlanner({
			data: { status: "ready", items: [viewItem()] },
		});
		expect(screen.getByRole("tab", { name: "Paychecks" })).toBeTruthy();
		expect(screen.getByRole("tab", { name: "Priority" })).toBeTruthy();
	});
});
