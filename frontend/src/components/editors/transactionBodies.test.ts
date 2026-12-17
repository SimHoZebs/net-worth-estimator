import { describe, expect, it } from "vitest";
import type { Transaction } from "../../domain/model.ts";
import type { Recurrence } from "../../domain/recurrence.ts";
import {
	claimUpdate,
	claimedAverageFallbackOf,
	combineDayTime,
	detailTransactionValues,
	detailScheduleValues,
	transactionBody,
	transactionUpdate,
	scheduleUpdate,
	timeOfDay,
} from "./transactionBodies.ts";

const baselineTransaction: Transaction = {
	id: "renovation",
	name: "Home renovation",
	amount: 48000,
	amountKnown: true,
	fromId: "checking",
	toId: "savings",
	destinations: ["savings"],
	kind: "transaction",
	startDate: "2028-06-15",
	endDate: null,
	annualIncrease: 0,
	enabled: true,
	claimScheduleId: null,
	claimOccurrenceDate: null,
	postedDate: "2028-06-15",
	void: false,
	transactionTime: 1842637212,
};

const baselineSchedule: Transaction = {
	id: "invest",
	name: "Monthly investing",
	amount: 1800,
	amountKnown: true,
	fromId: "checking",
	toId: "brokerage",
	destinations: ["brokerage"],
	kind: "schedule",
	startDate: "2026-10-03",
	endDate: "2028-10-03",
	annualIncrease: 2.5,
	enabled: true,
	claimScheduleId: null,
	claimOccurrenceDate: null,
	postedDate: null,
	void: false,
};

function transactionValues(
	overrides: Partial<Parameters<typeof transactionUpdate>[0]["values"]> = {},
): Parameters<typeof transactionUpdate>[0]["values"] {
	return {
		name: baselineTransaction.name,
		amount: baselineTransaction.amount,
		fromId: baselineTransaction.fromId,
		toId: baselineTransaction.toId,
		startDate: baselineTransaction.startDate,
		postedDate: baselineTransaction.postedDate,
		enabled: baselineTransaction.enabled,
		claimScheduleId: null,
		claimOccurrenceDate: null,
		transactionTime: baselineTransaction.transactionTime,
		...overrides,
	};
}

function monthlyRecurrence(): Recurrence {
	return { unit: "month", interval: 1, monthlyMode: "byDate" };
}

function scheduleValues(
	overrides: Partial<Parameters<typeof scheduleUpdate>[0]["values"]> = {},
): Parameters<typeof scheduleUpdate>[0]["values"] {
	return {
		name: baselineSchedule.name,
		amount: baselineSchedule.amount,
		annualIncrease: baselineSchedule.annualIncrease,
		amountResolution: null,
		fromId: baselineSchedule.fromId,
		toId: baselineSchedule.toId,
		recurrence: monthlyRecurrence(),
		startDate: baselineSchedule.startDate,
		endDate: baselineSchedule.endDate,
		enabled: baselineSchedule.enabled,
		...overrides,
	};
}

describe("multi-destination edits", () => {
	it("replaces only the primary destination and keeps the remaining routes", () => {
		const baseline = {
			...baselineTransaction,
			toId: "savings",
			destinations: ["savings", "brokerage"],
		};
		const patch = transactionUpdate({
			baseline,
			values: transactionValues({ toId: "checking" }),
		});
		expect(patch.destinations).toEqual(["checking", "brokerage"]);
	});

	it("does not send a destination patch when the form draft is unchanged", () => {
		const baseline = {
			...baselineTransaction,
			toId: "savings",
			destinations: ["savings", "brokerage"],
		};
		const patch = transactionUpdate({
			baseline,
			values: transactionValues(),
		});
		expect(patch.destinations).toBeUndefined();
	});
});

describe("transaction patches", () => {
	it("states only the edited member on a rename", () => {
		const patch = transactionUpdate({
			baseline: baselineTransaction,
			values: transactionValues({ name: "Home renovation revised" }),
		});
		expect(patch).toEqual({ name: "Home renovation revised" });
	});

	it("returns an empty patch when nothing changed", () => {
		expect(
			transactionUpdate({
				baseline: baselineTransaction,
				values: transactionValues(),
			}),
		).toEqual({});
	});

	it("sends the wall time when the time changes", () => {
		const changed = combineDayTime(baselineTransaction.startDate, "11:00");
		const patch = transactionUpdate({
			baseline: baselineTransaction,
			values: transactionValues({ transactionTime: changed }),
		});
		expect(patch).toEqual({ time: "11:00" });
	});

	it("keeps second precision out of the patch when the time is untouched", () => {
		const formValues = detailTransactionValues({
			draft: {
				name: baselineTransaction.name,
				amount: "48000",
				fromId: "checking",
				toId: "savings",
				startDate: baselineTransaction.startDate,
				postedDate: baselineTransaction.postedDate ?? "",
				enabled: true,
				claimScheduleId: "",
				claimOccurrenceDate: "",
				transactionTime: timeOfDay(baselineTransaction.transactionTime),
			},
			item: baselineTransaction,
		});
		if (formValues instanceof Error) throw formValues;
		expect(formValues.transactionTime).toBe(
			baselineTransaction.transactionTime,
		);
		expect(
			transactionUpdate({ baseline: baselineTransaction, values: formValues }),
		).toEqual({});
	});

	it("clears nullable endpoint members explicitly", () => {
		const cleared = transactionUpdate({
			baseline: baselineTransaction,
			values: transactionValues({ fromId: null, toId: null }),
		});
		expect(cleared).toEqual({ sourceAccountId: null, destinations: null });
	});

	it("leaves claims to the separate claim action", () => {
		const patch = transactionUpdate({
			baseline: {
				...baselineTransaction,
				claimScheduleId: "salary",
				claimOccurrenceDate: "2026-02-01",
			},
			values: transactionValues({
				claimScheduleId: null,
				claimOccurrenceDate: null,
			}),
		});
		expect(patch).toEqual({});
	});

	it("passes rule violations to the server instead of blocking the draft", () => {
		const invalid = detailTransactionValues({
			draft: {
				name: baselineTransaction.name,
				amount: "-5",
				fromId: "checking",
				toId: "savings",
				startDate: baselineTransaction.startDate,
				postedDate: baselineTransaction.postedDate ?? "",
				enabled: true,
				claimScheduleId: "",
				claimOccurrenceDate: "",
				transactionTime: timeOfDay(baselineTransaction.transactionTime),
			},
			item: baselineTransaction,
		});
		if (invalid instanceof Error) throw invalid;
		expect(invalid.amount).toBe(-5);
	});

	it("warns on an invalid time instead of silently sending a cleared time", () => {
		const invalid = detailTransactionValues({
			draft: {
				name: baselineTransaction.name,
				amount: String(baselineTransaction.amount),
				fromId: "checking",
				toId: "savings",
				startDate: baselineTransaction.startDate,
				postedDate: baselineTransaction.postedDate ?? "",
				enabled: true,
				claimScheduleId: "",
				claimOccurrenceDate: "",
				transactionTime: "99:99",
			},
			item: baselineTransaction,
		});
		expect(invalid).toBeInstanceOf(Error);
		expect((invalid as Error).message).toBe("Choose a valid time.");
	});

	it("never emits a cleared time for a non-finite transactionTime", () => {
		const patch = transactionUpdate({
			baseline: baselineTransaction,
			values: transactionValues({ transactionTime: Number.NaN }),
		});
		expect(patch).not.toHaveProperty("time");
	});

	it("still blocks an unparsable transaction amount", () => {
		const invalid = detailTransactionValues({
			draft: {
				name: baselineTransaction.name,
				amount: "not a number",
				fromId: "checking",
				toId: "savings",
				startDate: baselineTransaction.startDate,
				postedDate: baselineTransaction.postedDate ?? "",
				enabled: true,
				claimScheduleId: "",
				claimOccurrenceDate: "",
			},
			item: baselineTransaction,
		});
		expect(invalid).toBeInstanceOf(Error);
	});
});

describe("schedule patches", () => {
	it("keeps the stored cadence when the choice does not change", () => {
		const patch = scheduleUpdate({
			baseline: baselineSchedule,
			values: scheduleValues({ name: "Monthly investing revised" }),
			storedRecurrence: monthlyRecurrence(),
		});
		expect(patch).toEqual({
			amend: { name: "Monthly investing revised" },
			reschedule: {},
		});
	});

	it("sends only the recurrence when the choice changes", () => {
		const patch = scheduleUpdate({
			baseline: baselineSchedule,
			values: scheduleValues({ recurrence: { unit: "year", interval: 1 } }),
			storedRecurrence: monthlyRecurrence(),
		});
		expect(patch).toEqual({
			amend: {},
			reschedule: { recurrence: { unit: "year", interval: 1 } },
		});
	});

	it("sends a semantic amount when the value or growth changes", () => {
		const patch = scheduleUpdate({
			baseline: baselineSchedule,
			values: scheduleValues({ amount: 2000, annualIncrease: 3 }),
			storedRecurrence: monthlyRecurrence(),
		});
		expect(patch).toEqual({
			amend: { amount: { value: 2000, annualIncrease: 3 } },
			reschedule: {},
		});
	});

	it("clears the end date with an explicit null", () => {
		const patch = scheduleUpdate({
			baseline: baselineSchedule,
			values: scheduleValues({ endDate: null }),
			storedRecurrence: monthlyRecurrence(),
		});
		expect(patch).toEqual({ amend: {}, reschedule: { endDate: null } });
	});

	it("omits recurrence when the stored cadence is unknown", () => {
		const patch = scheduleUpdate({
			baseline: baselineSchedule,
			values: scheduleValues({
				name: "Renamed",
				recurrence: { unit: "year", interval: 1 },
			}),
		});
		expect(patch).toEqual({ amend: { name: "Renamed" }, reschedule: {} });
	});

	it("reads growth and an open end date from the in-place draft", () => {
		const values = detailScheduleValues({
			draft: {
				name: "Monthly investing",
				amount: "1800",
				fromId: "checking",
				toId: "brokerage",
				recurrence: { unit: "year", interval: 1 },
				startDate: "2026-10-03",
				endDate: "",
				noEndDate: true,
				annualIncrease: "2.5",
				enabled: true,
			},
		});
		if (values instanceof Error) throw values;
		expect(values.recurrence).toEqual({ unit: "year", interval: 1 });
		expect(values.annualIncrease).toBe(2.5);
		expect(values.endDate).toBeNull();
	});

	it("passes schedule rule violations to the server instead of blocking", () => {
		const values = detailScheduleValues({
			draft: {
				name: "Monthly investing",
				amount: "1800",
				fromId: "checking",
				toId: "brokerage",
				recurrence: { unit: "day", interval: 0 },
				startDate: "2026-10-03",
				endDate: "",
				noEndDate: true,
				annualIncrease: "2.5",
				enabled: true,
			},
		});
		if (values instanceof Error) throw values;
		expect(values.recurrence).toEqual({ unit: "day", interval: 0 });
	});

	it("still blocks an unparsable schedule amount", () => {
		const values = detailScheduleValues({
			draft: {
				name: "Monthly investing",
				amount: "not a number",
				fromId: "checking",
				toId: "brokerage",
				recurrence: monthlyRecurrence(),
				startDate: "2026-10-03",
				endDate: "",
				noEndDate: true,
				annualIncrease: "2.5",
				enabled: true,
			},
		});
		expect(values).toBeInstanceOf(Error);
	});

	it("builds a claimed-average resolution from the amount kind control", () => {
		const values = detailScheduleValues({
			draft: {
				name: "Seattle Utilities",
				amount: "98.92",
				fromId: "checking",
				toId: "utilities",
				recurrence: monthlyRecurrence(),
				startDate: "2026-10-15",
				endDate: "",
				noEndDate: true,
				annualIncrease: "2.5",
				amountKind: "claimed-average",
				claimedAverageFallback: "303.06",
				enabled: true,
			},
		});
		if (values instanceof Error) throw values;
		expect(values.amount).toBe(303.06);
		expect(values.amountResolution).not.toBeNull();
		expect(claimedAverageFallbackOf(values.amountResolution)).toBe(303.06);
	});

	it("blocks a claimed-average draft without a positive starting amount", () => {
		const values = detailScheduleValues({
			draft: {
				name: "Seattle Utilities",
				amount: "98.92",
				fromId: "checking",
				toId: "utilities",
				recurrence: monthlyRecurrence(),
				startDate: "2026-10-15",
				endDate: "",
				noEndDate: true,
				annualIncrease: "",
				amountKind: "claimed-average",
				claimedAverageFallback: "0",
				enabled: true,
			},
		});
		expect(values).toBeInstanceOf(Error);
	});

	it("sends the resolution when switching to claimed-average and omits it when unchanged", () => {
		const resolution = {
			resolver: "expression",
			config: { expression: "amount" },
			inputs: {
				amount: {
					source: "provider" as const,
					provider: "claimed-average",
					arguments: { fallback: 303.06 },
				},
			},
		};
		const switched = scheduleUpdate({
			baseline: baselineSchedule,
			values: scheduleValues({ amountResolution: resolution }),
			storedRecurrence: monthlyRecurrence(),
			storedAmount: {
				resolver: "expression",
				config: { expression: "1800" },
				inputs: {},
			},
		});
		expect(switched.amend.amount).toEqual(resolution);

		const unchanged = scheduleUpdate({
			baseline: baselineSchedule,
			values: scheduleValues({ amountResolution: resolution }),
			storedRecurrence: monthlyRecurrence(),
			storedAmount: resolution,
		});
		expect(unchanged.amend.amount).toBeUndefined();
	});

	it("sends a fixed amount when switching back from claimed-average", () => {
		const patch = scheduleUpdate({
			baseline: baselineSchedule,
			values: scheduleValues({ amountResolution: null }),
			storedRecurrence: monthlyRecurrence(),
			storedAmount: {
				resolver: "expression",
				config: { expression: "amount" },
				inputs: {
					amount: {
						source: "provider",
						provider: "claimed-average",
						arguments: { fallback: 303.06 },
					},
				},
			},
		});
		expect(patch.amend.amount).toEqual({ value: 1800, annualIncrease: 2.5 });
	});

	it("keeps a matching account pair editable in place for the server to decide", () => {
		const values = detailScheduleValues({
			draft: {
				name: "Monthly investing",
				amount: "1800",
				fromId: "checking",
				toId: "checking",
				recurrence: monthlyRecurrence(),
				startDate: "2026-10-03",
				endDate: "",
				noEndDate: true,
				annualIncrease: "2.5",
				enabled: true,
			},
		});
		if (values instanceof Error) throw values;
		expect(values.toId).toBe("checking");
	});
});

describe("create bodies", () => {
	it("authors a semantic transaction amount and calendar day", () => {
		const body = transactionBody(transactionValues());
		expect(body.amount).toEqual({ value: 48000 });
		expect(body.date).toBe("2028-06-15");
		expect(body.time).toBe("19:40:12");
	});

	it("states a claim as its own action body", () => {
		expect(claimUpdate("salary", "2026-02-01")).toEqual({
			scheduleId: "salary",
			occurrenceDate: "2026-02-01",
		});
	});
});
