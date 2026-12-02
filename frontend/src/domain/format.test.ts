import { describe, expect, it } from "vitest";
import { calendarDayMs } from "./calendarDay.ts";
import {
	clampMonth,
	compactMoney,
	isIsoDate,
	money,
	utcDate,
} from "./format.ts";
import vectors from "../../../testdata/date-vectors/vectors.json";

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

	it("matches the shared date vectors", () => {
		for (const day of vectors.valid as string[]) {
			expect(isIsoDate(day)).toBe(true);
			expect(calendarDayMs(day)).not.toBeNull();
		}
		for (const day of vectors.invalid as string[]) {
			expect(isIsoDate(day)).toBe(false);
			expect(calendarDayMs(day)).toBeNull();
		}
		for (const vector of vectors.clampMonth as {
			start: string;
			months: number;
			want: string;
		}[]) {
			const year = Number(vector.start.slice(0, 4));
			const month = Number(vector.start.slice(5, 7)) - 1;
			const day = Number(vector.start.slice(8, 10));
			const target = month + vector.months;
			const targetYear = year + Math.floor(target / 12);
			const targetMonth = ((target % 12) + 12) % 12;
			expect(clampMonth({ year: targetYear, month: targetMonth, day })).toBe(
				vector.want,
			);
		}
		for (const vector of vectors.dayClose as {
			date: string;
			wantUnix: number;
		}[]) {
			const year = Number(vector.date.slice(0, 4));
			const month = Number(vector.date.slice(5, 7)) - 1;
			const day = Number(vector.date.slice(8, 10));
			expect(Date.UTC(year, month, day, 23, 59, 59) / 1000).toBe(
				vector.wantUnix,
			);
		}
	});
});
