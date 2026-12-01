import { describe, expect, it } from "vitest";
import { account } from "@/mocks/safeSpendingTestBuilders.ts";
import {
	fallbackCashAccountId,
	safeSpendingCards,
	selectedCardIds,
} from "./safeSpending.ts";

describe("card account choices", () => {
	it("selects cards by declared kind, not by name or id", () => {
		expect(
			safeSpendingCards([
				account({ id: "savings", name: "Credit Card Savings", kind: "cash" }),
				account({ id: "loan", name: "Visa loan", kind: "debt" }),
				account({ id: "plain", name: " Everyday card ", kind: "credit_card" }),
			]).map(({ id }) => id),
		).toEqual(["plain"]);
	});

	it("omits archived and disabled cards", () => {
		expect(
			safeSpendingCards([
				account({ id: "active", kind: "credit_card" }),
				account({ id: "old", kind: "credit_card", archived: true }),
				account({ id: "disabled", kind: "credit_card", enabled: false }),
			]).map(({ id }) => id),
		).toEqual(["active"]);
	});

	it("distinguishes automatic tracking from explicitly tracking none", () => {
		expect(selectedCardIds(null, ["card"])).toEqual(["card"]);
		expect(selectedCardIds([], ["card"])).toEqual([]);
		expect(selectedCardIds(["stale"], ["card"])).toEqual([]);
	});
});

describe("cash account fallback", () => {
	it("prefers the first enabled cash account without a literal id rule", () => {
		expect(
			fallbackCashAccountId([
				account({ id: "early", kind: "cash", enabled: true }),
				account({ id: "checking", kind: "cash", enabled: true }),
			]),
		).toBe("early");
	});

	it("falls back to the first cash account when none is enabled", () => {
		expect(
			fallbackCashAccountId([
				account({ id: "disabled", kind: "cash", enabled: false }),
				account({ id: "checking", kind: "cash", enabled: false }),
			]),
		).toBe("disabled");
	});

	it("ignores archived cash accounts", () => {
		expect(
			fallbackCashAccountId([
				account({ id: "old", kind: "cash", enabled: true, archived: true }),
				account({ id: "live", kind: "cash", enabled: true }),
			]),
		).toBe("live");
		expect(
			fallbackCashAccountId([
				account({ id: "old", kind: "cash", enabled: true, archived: true }),
			]),
		).toBeNull();
	});
});
