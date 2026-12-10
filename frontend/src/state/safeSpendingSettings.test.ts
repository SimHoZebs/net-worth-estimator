import { describe, expect, it } from "vitest";
import { toGeneratedSafeSpendingBody } from "@/api/contracts.ts";
import { resolveStoredIds } from "@/domain/safeSpendingSelection.ts";
import {
	defaultSafeSpendingSettings,
	sanitizeSafeSpendingSettings,
} from "./useSafeSpendingSettings.ts";

describe("sanitizeSafeSpendingSettings", () => {
	it("uses the monthly budget defaults when the calendar day is invalid", () => {
		expect(
			sanitizeSafeSpendingSettings({
				cardPayoffDay: 30.5,
			}),
		).toMatchObject({ cardPayoffDay: 30 });
		expect(sanitizeSafeSpendingSettings({ cardPayoffDay: 32 })).toMatchObject({
			cardPayoffDay: 30,
		});
		expect(sanitizeSafeSpendingSettings({ cardPayoffDay: 0 })).toMatchObject({
			cardPayoffDay: 30,
		});
	});

	it("keeps valid monthly budget settings", () => {
		expect(
			sanitizeSafeSpendingSettings({
				cardPayoffDay: 31,
			}),
		).toMatchObject({
			cardPayoffDay: 31,
		});
	});

	it("ignores retired fields the server no longer sends", () => {
		expect(
			sanitizeSafeSpendingSettings({
				cycleStartDay: 7,
				cardPayoffDay: 15,
			}),
		).toEqual({
			cardPayoffDay: 15,
			cardAccountIds: null,
			cashAccountIds: null,
			incomeScheduleIds: null,
			billScheduleIds: null,
		});
	});

	it("keeps an explicit empty income-schedule selection", () => {
		expect(
			sanitizeSafeSpendingSettings({ incomeScheduleIds: [] }),
		).toMatchObject({ incomeScheduleIds: [] });
	});

	it("deduplicates income schedules and keeps the raw stored selections", () => {
		expect(
			sanitizeSafeSpendingSettings({
				cashAccountIds: ["checking", "gone"],
				incomeScheduleIds: ["salary", "salary", "bonus"],
			}),
		).toMatchObject({
			cashAccountIds: ["checking", "gone"],
			incomeScheduleIds: ["salary", "bonus"],
		});
	});
});

describe("safe spending settings round-trip", () => {
	it("preserves cardPayoffDay through the generated body without a savings target", () => {
		const settings = sanitizeSafeSpendingSettings({
			cardPayoffDay: 15,
		});
		const body = toGeneratedSafeSpendingBody(settings);
		expect(body).toMatchObject({
			cardPayoffDay: 15,
		});
		expect(body).not.toHaveProperty("cycleStartDay");
		expect(sanitizeSafeSpendingSettings(body)).toEqual(settings);
	});

	it("falls back to defaults when the saved response omits the calendar fields", () => {
		const settings = {
			...defaultSafeSpendingSettings(),
			cardPayoffDay: 15,
		};
		const body = toGeneratedSafeSpendingBody(settings);
		const echoed = {
			cardAccountIds: body.cardAccountIds,
			incomeScheduleIds: body.incomeScheduleIds,
			cashAccountIds: body.cashAccountIds,
			billScheduleIds: body.billScheduleIds,
		};
		expect(sanitizeSafeSpendingSettings(echoed)).toEqual(
			defaultSafeSpendingSettings(),
		);
	});
});

describe("resolveStoredIds", () => {
	it("reads the server-owned automatic set when nothing is stored", () => {
		expect(resolveStoredIds(null, ["a_card", "loan"], ["a_card"])).toEqual([
			"a_card",
		]);
	});

	it("keeps a stored selection instead of reverting to the automatic set", () => {
		expect(resolveStoredIds(["loan"], ["a_card", "loan"], ["a_card"])).toEqual([
			"loan",
		]);
	});

	it("drops unknown ids without falling back to the automatic set", () => {
		expect(resolveStoredIds(["gone"], ["a_card", "loan"], ["a_card"])).toEqual(
			[],
		);
	});

	it("keeps an explicit empty list as none", () => {
		expect(resolveStoredIds([], ["a_card", "loan"], ["a_card"])).toEqual([]);
	});

	it("drops automatic ids that left the known rows", () => {
		expect(
			resolveStoredIds(null, ["checking", "savings"], ["checking", "gone"]),
		).toEqual(["checking"]);
	});
});
