import { describe, expect, it } from "vitest";
import type { PlannedPurchaseSummary } from "@/api/generated/model/plannedPurchaseSummary.ts";
import { blockedByName } from "./blockedBy.ts";

const p = (o: Partial<PlannedPurchaseSummary>): PlannedPurchaseSummary => ({
	purchaseId: "x",
	status: "unplaced",
	buyDate: null,
	paycheckDate: null,
	savedByHorizon: null,
	reason: null,
	...o,
});
const names = new Map([
	["a", "Plane ticket"],
	["b", "Korea flight tickets"],
	["c", "X"],
	["d", "Y"],
]);

describe("blockedByName (one rule for row, inspector, preview)", () => {
	it("names the first earlier blocking purchase", () => {
		const ordered = [
			p({ purchaseId: "a", reason: "beyond-ledger" }),
			p({ purchaseId: "b", reason: "set-aside-too-large" }),
			p({ purchaseId: "d", reason: "blocked" }),
		];
		expect(blockedByName(ordered[2]!, ordered, names)).toBe("Plane ticket");
	});

	it("ignores earlier `funding-account-outside-safe-spending`, `blocked`, non-unplaced", () => {
		const ordered = [
			p({ purchaseId: "a", reason: "funding-account-outside-safe-spending" }),
			p({ purchaseId: "b", reason: "blocked" }),
			p({ purchaseId: "c", status: "placed", reason: null }),
			p({ purchaseId: "d", reason: "blocked" }),
		];
		expect(blockedByName(ordered[3]!, ordered, names)).toBeNull();
	});

	it("picks the FIRST earlier blocking purchase in queue order", () => {
		const ordered = [
			p({ purchaseId: "a", reason: "unknown" }),
			p({ purchaseId: "b", reason: "cash-short" }),
			p({ purchaseId: "d", reason: "blocked" }),
		];
		expect(blockedByName(ordered[2]!, ordered, names)).toBe("Plane ticket");
	});

	it("returns null unless placement is `blocked`", () => {
		expect(
			blockedByName(p({ purchaseId: "a", reason: "beyond-ledger" }), [], names),
		).toBeNull();
		expect(
			blockedByName(p({ purchaseId: "a", status: "placed" }), [], names),
		).toBeNull();
		expect(blockedByName(null, [], names)).toBeNull();
	});
});
