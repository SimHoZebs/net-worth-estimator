import { describe, expect, it } from "vitest";
import { calendarDayMs } from "./calendarDay.ts";
import vectors from "../../../testdata/date-vectors/vectors.json";

describe("calendarDay", () => {
	it("accepts real calendar days including leap day", () => {
		expect(calendarDayMs("2024-02-29")).toBe(Date.UTC(2024, 1, 29));
	});

	it("rejects rolled-over, empty and malformed days", () => {
		for (const day of [
			"2026-02-30",
			"2025-02-29",
			"2026-04-31",
			"",
			"2026-2-1",
			"2026-13-01",
		]) {
			expect(calendarDayMs(day)).toBeNull();
		}
	});

	it("matches the shared date vectors", () => {
		for (const day of vectors.valid as string[])
			expect(calendarDayMs(day)).not.toBeNull();
		for (const day of vectors.invalid as string[])
			expect(calendarDayMs(day)).toBeNull();
	});
});
