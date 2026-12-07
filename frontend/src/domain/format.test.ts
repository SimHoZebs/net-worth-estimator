import { describe, expect, it } from "vitest";
import { calendarDayMs } from "./calendarDay.ts";
import {
	clampMonth,
	compactMoney,
	isIsoDate,
	money,
	moneyCents,
	roundMoney,
	utcDate,
} from "./format.ts";
import vectors from "../../../testdata/date-vectors/vectors.json";

describe("money formatting", () => {
	it("keeps the sign outside the symbol for compact negatives", () => {
		expect(compactMoney(-50000)).toBe("-$50k");
		expect(compactMoney(-2500000)).toBe("-$2.50M");
		expect(compactMoney(-5)).toBe("-$5");
		expect(compactMoney(50000)).toBe("$50k");
		expect(compactMoney(0)).toBe("$0");
	});

	it("renders whole small tick values without decimals and keeps cents on fractional ones", () => {
		expect(compactMoney(500)).toBe("$500");
		expect(compactMoney(999)).toBe("$999");
		expect(compactMoney(-500)).toBe("-$500");
		expect(compactMoney(12.5)).toBe("$12.50");
		expect(compactMoney(0.5)).toBe("$0.50");
		expect(compactMoney(-0.5)).toBe("-$0.50");
	});

	it("shows cents everywhere money() renders", () => {
		expect(money(0)).toBe("$0.00");
		expect(money(42)).toBe("$42.00");
		expect(money(-5)).toBe("-$5.00");
		expect(money(1234.5)).toBe("$1,234.50");
	});

	it("rounds through the shared helper, not Intl binary rounding", () => {
		expect(money(1.005)).toBe("$1.01");
		expect(money(-1.005)).toBe("-$1.01");
		expect(money(2.675)).toBe("$2.68");
		expect(money(0.1 + 0.2)).toBe("$0.30");
	});
});

// Parity with the backend money package: same shortest-string table,
// half away from zero. Never Math.round(v * 100) / 100.
describe("roundMoney parity with backend cents", () => {
	it.each([
		[1.005, 101],
		[-1.005, -101],
		[2.675, 268],
		[-2.675, -268],
		[0.1 + 0.2, 30],
		[-(0.1 + 0.2), -30],
		[1.004, 100],
		[1.006, 101],
		[60.2, 6020],
		[42, 4200],
		[0, 0],
		[-0.004, 0],
		[0.005, 1],
		[-0.005, -1],
		[9.995, 1000],
		[999.995, 100000],
		[123456789.12, 12345678912],
		[1e13, 1000000000000000],
	])("moneyCents(%s) = %s", (value, cents) => {
		expect(moneyCents(value)).toBe(cents);
		expect(roundMoney(value)).toBe(cents / 100);
	});

	it("rejects out-of-domain amounts and normalizes negative zero", () => {
		expect(moneyCents(Number.POSITIVE_INFINITY)).toBeNull();
		expect(moneyCents(Number.NaN)).toBeNull();
		expect(moneyCents(1e13 + 1)).toBeNull();
		expect(roundMoney(Number.POSITIVE_INFINITY)).toBe(
			Number.POSITIVE_INFINITY,
		);
		expect(Object.is(roundMoney(-0.004), -0)).toBe(false);
		expect(roundMoney(-0.004)).toBe(0);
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
