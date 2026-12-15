import { describe, expect, it } from "vitest";
import {
	defaultOccurrencesThrough,
	occurrenceThrough,
} from "./scheduleOccurrences.ts";

describe("occurrence through", () => {
	it("defaults to three calendar months after today, month-clamped", () => {
		expect(defaultOccurrencesThrough("2026-01-15")).toBe("2026-04-15");
		expect(defaultOccurrencesThrough("2026-01-31")).toBe("2026-04-30");
		expect(defaultOccurrencesThrough("2026-11-15")).toBe("2027-02-15");
	});

	it("passes the transaction date when it is four months ahead", () => {
		expect(occurrenceThrough("2026-05-15", "2026-01-15")).toBe("2026-05-15");
	});

	it("omits through inside the default horizon", () => {
		expect(occurrenceThrough("2026-04-15", "2026-01-15")).toBeUndefined();
		expect(occurrenceThrough("2026-02-01", "2026-01-15")).toBeUndefined();
		expect(occurrenceThrough("2026-04-30", "2026-01-31")).toBeUndefined();
		expect(occurrenceThrough("2026-05-01", "2026-01-31")).toBe("2026-05-01");
	});

	it("omits through for an unparsable happened day", () => {
		expect(occurrenceThrough("not-a-date", "2026-01-15")).toBeUndefined();
	});
});
