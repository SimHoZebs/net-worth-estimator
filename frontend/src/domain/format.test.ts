import { describe, expect, it } from "vitest";
import { compactMoney, isIsoDate, money } from "./format.ts";

describe("money formatting", () => {
	it("rejects impossible calendar days", () => {
		expect(isIsoDate("2024-02-29")).toBe(true);
		expect(isIsoDate("2026-02-30")).toBe(false);
		expect(isIsoDate("2026-13-01")).toBe(false);
		expect(isIsoDate("2026-01-00")).toBe(false);
		expect(isIsoDate("2026-1-01")).toBe(false);
	});

	it("keeps the sign outside the symbol for compact negatives", () => {
		expect(compactMoney(-50000)).toBe("-$50k");
		expect(compactMoney(-2500000)).toBe("-$2.50M");
		expect(compactMoney(-5)).toBe(money(-5));
		expect(compactMoney(50000)).toBe("$50k");
		expect(compactMoney(0)).toBe("$0");
	});
});
