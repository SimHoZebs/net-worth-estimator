import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { PlannedPurchaseSummary } from "@/api/generated/model/plannedPurchaseSummary.ts";
import type { PlannedPurchase } from "../../domain/model.ts";
import type { PurchaseViewItem } from "./purchase.types.ts";
import { PurchaseStatus } from "./PurchaseStatus.tsx";

const purchase = (o: Partial<PlannedPurchase> = {}): PlannedPurchase => ({
	id: "x",
	name: "X",
	amount: 100,
	fromId: null,
	startDate: "2026-12-01",
	enabled: true,
	readOnly: false,
	setAsidePerPaycheck: null,
	...o,
});
const item = (o: Partial<PurchaseViewItem> = {}): PurchaseViewItem => ({
	purchase: purchase(),
	priority: 1,
	accountName: "A",
	placement: null,
	...o,
});
const placement = (
	o: Partial<PlannedPurchaseSummary> = {},
): PlannedPurchaseSummary => ({
	purchaseId: "x",
	status: "unplaced",
	buyDate: null,
	paycheckDate: null,
	savedByHorizon: null,
	reason: null,
	...o,
});

describe("PurchaseStatus", () => {
	it("names the blocker for blocked", () => {
		render(
			<PurchaseStatus
				item={item({
					placement: placement({ reason: "blocked" }),
					blockerName: "Plane ticket",
				})}
			/>,
		);
		expect(screen.getByText("Blocked by Plane ticket")).toBeTruthy();
	});

	it("beyond-ledger second line 'The most any paycheck can take is $X' for buy-from-one-paycheck, omitted when no positive left / saving", () => {
		const paychecks = [{ left: -10 }, { left: 250.5 }, { left: 100 }];
		const { rerender } = render(
			<PurchaseStatus
				item={item({ placement: placement({ reason: "beyond-ledger" }) })}
				paychecks={paychecks}
			/>,
		);
		expect(
			screen.getByText("The most any paycheck can take is $250.50"),
		).toBeTruthy();

		// saving (set-aside) purchase: no second line
		rerender(
			<PurchaseStatus
				item={item({
					purchase: purchase({ setAsidePerPaycheck: 800 }),
					placement: placement({ reason: "beyond-ledger" }),
				})}
				paychecks={paychecks}
			/>,
		);
		expect(screen.queryByText(/The most any paycheck can take is/)).toBeNull();

		// no positive left anywhere: omitted
		rerender(
			<PurchaseStatus
				item={item({ placement: placement({ reason: "beyond-ledger" }) })}
				paychecks={[{ left: -1 }, { left: 0 }]}
			/>,
		);
		expect(screen.queryByText(/The most any paycheck can take is/)).toBeNull();
	});
});
