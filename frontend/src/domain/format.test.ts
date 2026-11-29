import { describe, expect, it } from "vitest";
import { calendarDayMs } from "./calendarDay.ts";
import { compactMoney, isIsoDate, money, utcDate } from "./format.ts";

describe("money formatting", () => {
	it("keeps the sign outside the symbol for compact negatives", () => {
		expect(compactMoney(-50000)).toBe("-$50k");
		expect(compactMoney(-2500000)).toBe("-$2.50M");
		expect(compactMoney(-5)).toBe(money(-5));
		expect(compactMoney(50000)).toBe("$50k");
		expect(compactMoney(0)).toBe("$0");
	});
});

describe("date parsing", () => {
	it("validates through the strict calendar-day authority", () => {
		for (const day of [
			"2024-02-29",
			"2026-02-30",
			"2026-13-01",
			"2026-01-00",
			"2026-1-01",
		])
			expect(isIsoDate(day)).toBe(calendarDayMs(day) !== null);
	});

	it("keeps lenient display parsing separate from validation", () => {
		expect(utcDate("2026-02-30").toISOString().slice(0, 10)).toBe("2026-03-02");
		expect(isIsoDate("2026-02-30")).toBe(false);
	});
});
