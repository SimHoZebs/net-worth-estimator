import { describe, expect, it } from "vitest";
import { groupConsecutiveBy } from "./transactionGroups.ts";

describe("groupConsecutiveBy", () => {
	it("starts a new group when the key changes, keeping list order", () => {
		const groups = groupConsecutiveBy(
			[
				{ id: "a", date: "2026-11-20" },
				{ id: "b", date: "2026-11-20" },
				{ id: "c", date: "2026-11-19" },
			],
			(item) => item.date,
		);
		expect(groups.map((group) => group.key)).toEqual([
			"2026-11-20",
			"2026-11-19",
		]);
		expect(groups[0]?.items.map((item) => item.id)).toEqual(["a", "b"]);
		expect(groups[1]?.items.map((item) => item.id)).toEqual(["c"]);
	});

	it("repeats the header when a key reappears after an interruption", () => {
		const groups = groupConsecutiveBy(
			["date:2026-11-20", "cadence:Monthly", "date:2026-11-20"],
			(key) => key,
		);
		expect(groups.map((group) => group.key)).toEqual([
			"date:2026-11-20",
			"cadence:Monthly",
			"date:2026-11-20",
		]);
	});
});
