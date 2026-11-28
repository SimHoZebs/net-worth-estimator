import { describe, expect, it } from "vitest";
import type { PlannedPurchase } from "../../domain/model.ts";
import { financialModelFixture } from "../../mocks/financialModel.ts";
import { toPurchaseViewItems } from "./purchase.adapter.ts";

const account = financialModelFixture.accounts[0]!;

function purchase(overrides: Partial<PlannedPurchase> = {}): PlannedPurchase {
	return {
		id: "laptop",
		name: "Laptop",
		amount: 500,
		fromId: account.id,
		startDate: "2026-03-01",
		enabled: true,
		readOnly: false,
		...overrides,
	};
}

describe("toPurchaseViewItems", () => {
	it("keeps the saved start date as the earliest allowed date", () => {
		const saved = purchase({ startDate: "2026-03-01" });
		const [view] = toPurchaseViewItems({
			purchases: [saved],
			accounts: [account],
			schedule: {
				purchases: [
					{ purchaseId: saved.id, date: "2026-03-10", amount: saved.amount },
				],
			},
		});

		expect(view?.purchase.startDate).toBe("2026-03-01");
		expect(view).not.toHaveProperty("timing");
		expect(view?.outcome).toEqual({ kind: "scheduled", date: "2026-03-10" });
	});

	it("keeps a cached purchase pending without changing its start date", () => {
		const saved = purchase({ startDate: "2026-04-15" });
		const [view] = toPurchaseViewItems({
			purchases: [saved],
			accounts: [account],
			schedule: null,
		});

		expect(view?.purchase.startDate).toBe("2026-04-15");
		expect(view?.outcome).toEqual({ kind: "pending" });
	});
});
