import { describe, expect, it } from "vitest";
import {
	closingDayMissingText,
	reasonNoteMessages,
	SAFE_SPENDING_LABELS as labels,
	SAFE_SPENDING_REASON_MESSAGES,
} from "./safeSpendingLabels.ts";

describe("safe spending labels", () => {
	it("uses the TERMS names for settings, the savings goal, and the detail view", () => {
		expect(labels.settings).toBe("Safe spending settings");
		expect(labels.savingsGoal).toBe("Savings goal");
		expect(labels.spareCash).toBe("Spare cash");
		expect(labels.detailView).toBe("Safe spending detail view");
		expect(labels.automaticFollows).toBe(
			"Automatic follows new cards and accounts.",
		);
	});

	it("names the card behind a null left from an unknown closing day", () => {
		expect(closingDayMissingText(["card-closing-day-unknown: Card A"])).toBe(
			"Card A statement closing day unknown",
		);
		expect(
			closingDayMissingText([
				"card-closing-day-unknown: Card A",
				"card-closing-day-unknown: Card B",
			]),
		).toBe("Card A, Card B statement closing day unknown");
	});

	it("gives every reason code one single-sentence message", () => {
		expect(Object.keys(SAFE_SPENDING_REASON_MESSAGES).sort()).toEqual([
			"cash-accounts-missing",
			"cash-baseline-missing",
			"income-unavailable",
			"negative-obligation-amount",
			"obligation-amount-unavailable",
			"obligation-routing-unknown",
			"payday-unavailable",
			"posted-amount-unavailable",
			"posted-routing-unknown",
			"statement-balance-unavailable",
			"statement-estimate-unavailable",
		]);
		for (const message of Object.values(SAFE_SPENDING_REASON_MESSAGES)) {
			// One sentence: no sentence break inside the message.
			expect(message).not.toMatch(/\.\s+\S/);
			expect(message.endsWith(".")).toBe(true);
		}
		// The income fix is the income schedule itself, not Configure.
		expect(SAFE_SPENDING_REASON_MESSAGES["income-unavailable"]).toBe(
			"A selected income schedule amount cannot be read, so fix that schedule amount.",
		);
		expect(
			SAFE_SPENDING_REASON_MESSAGES["statement-estimate-unavailable"],
		).toContain("open or scheduled");
	});

	it("lists note messages from the most fundamental cause, each once", () => {
		const messages = reasonNoteMessages(
			[
				"statement-balance-unavailable",
				"income-unavailable",
				"card-closing-day-unknown: Card A",
				"posted-amount-unavailable",
				"cash-baseline-missing",
				"obligation-amount-unavailable",
				"statement-balance-unavailable",
			],
			"card",
		);
		expect(messages).toEqual([
			SAFE_SPENDING_REASON_MESSAGES["cash-baseline-missing"],
			SAFE_SPENDING_REASON_MESSAGES["posted-amount-unavailable"],
			"Card A has no statement closing day, so set a statement closing day for that card.",
			SAFE_SPENDING_REASON_MESSAGES["income-unavailable"],
			SAFE_SPENDING_REASON_MESSAGES["obligation-amount-unavailable"],
			SAFE_SPENDING_REASON_MESSAGES["statement-balance-unavailable"],
		]);
	});

	it("lists a missing next paycheck on the card but not on Planned purchases, which shows no spare or due total", () => {
		expect(reasonNoteMessages(["payday-unavailable"], "card")).toEqual([
			SAFE_SPENDING_REASON_MESSAGES["payday-unavailable"],
		]);
		expect(reasonNoteMessages(["payday-unavailable"], "details")).toEqual([
			SAFE_SPENDING_REASON_MESSAGES["payday-unavailable"],
		]);
		expect(reasonNoteMessages(["payday-unavailable"], "purchases")).toEqual([]);
		// A reason that nulls a paycheck amount still lists on Planned purchases.
		expect(reasonNoteMessages(["income-unavailable"], "purchases")).toEqual([
			SAFE_SPENDING_REASON_MESSAGES["income-unavailable"],
		]);
	});

	it("shows no note messages without a known reason", () => {
		expect(reasonNoteMessages([], "card")).toEqual([]);
		expect(reasonNoteMessages(null, "details")).toEqual([]);
		expect(reasonNoteMessages(undefined, "purchases")).toEqual([]);
		expect(reasonNoteMessages(["some-future-code"], "card")).toEqual([]);
		expect(closingDayMissingText([])).toBeUndefined();
		expect(closingDayMissingText(null)).toBeUndefined();
	});
});
