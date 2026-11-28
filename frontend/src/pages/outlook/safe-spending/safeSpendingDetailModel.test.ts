import { describe, expect, it } from "vitest";
import {
	isSafeSpendingTransactionsTab,
	SAFE_SPENDING_DETAIL_TABS,
} from "./safeSpendingDetailModel.ts";

describe("safe spending detail model", () => {
	it("keeps Transactions first and Configure second without a ledger alias", () => {
		expect(SAFE_SPENDING_DETAIL_TABS).toEqual([
			{ id: "transactions", label: "Transactions", view: "transactions" },
			{ id: "configure", label: "Configure", view: "configure" },
		]);
		expect(isSafeSpendingTransactionsTab("transactions")).toBe(true);
		expect(isSafeSpendingTransactionsTab("configure")).toBe(false);
	});
});
