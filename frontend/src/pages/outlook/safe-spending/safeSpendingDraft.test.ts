import { describe, expect, it } from "vitest";
import type { SafeSpendingSettings } from "@/api/contracts.ts";
import {
	changedIds,
	sameIds,
	sameSafeSpendingSettings,
} from "./safeSpendingDraft.ts";

const settings: SafeSpendingSettings = {
	cycleStartDay: 20,
	paydayDay: 30,
	savingsTarget: 0,
	accountIds: null,
	spendingAccountIds: null,
	incomeScheduleIds: [],
	transactionIds: null,
};

describe("safe spending draft comparisons", () => {
	it("compares id selections without order and reports only changed ids", () => {
		expect(sameIds(["card", "cash"], ["cash", "card"])).toBe(true);
		expect(sameIds(["card"], ["cash"])).toBe(false);
		expect([...changedIds(["card", "cash"], ["cash", "loan"])]).toEqual([
			"card",
			"loan",
		]);
	});

	it("compares only the owner-selected accounts", () => {
		const saved = {
			...settings,
			accountIds: ["card", "cash"],
			spendingAccountIds: null,
		};
		expect(
			sameSafeSpendingSettings(saved, {
				...saved,
				accountIds: ["cash", "card"],
				spendingAccountIds: [],
				savingsTarget: 900,
				incomeScheduleIds: ["salary"],
			}),
		).toBe(true);
		expect(
			sameSafeSpendingSettings(settings, { ...settings, accountIds: [] }),
		).toBe(false);
		expect(
			sameSafeSpendingSettings(
				{ ...settings, spendingAccountIds: ["checking"] },
				{ ...settings, spendingAccountIds: ["savings"] },
			),
		).toBe(false);
	});
});
