import { describe, expect, it } from "vitest";
import type { Transaction } from "../../domain/model.ts";
import type { Recurrence } from "../../domain/recurrence.ts";
import {
	claimUpdate,
	combineDayTime,
	detailTransactionValues,
	detailScheduleValues,
	transactionBody,
	transactionUpdate,
	scheduleUpdate,
	timeOfDay,
	validateScheduleTerms,
	validateTransactionValues,
	validateScheduleValues,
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
	readOnly: false,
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
	readOnly: false,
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

	it("validates the transaction fields without asking for recurrence", () => {
		expect(validateTransactionValues(transactionValues())).toBeNull();
		expect(validateTransactionValues(transactionValues({ name: "  " }))).toBe(
			"Give the transaction a name.",
		);
		expect(
			validateTransactionValues(
				transactionValues({
					claimScheduleId: "salary",
					claimOccurrenceDate: null,
				}),
			),
		).toBe("Choose which occurrence this replaces.");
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

	it("validates recurrence fields on a schedule", () => {
		expect(validateScheduleValues(scheduleValues())).toBeNull();
		expect(validateScheduleValues(scheduleValues({ annualIncrease: 60 }))).toBe(
			"Enter a yearly increase between -50 and 50 percent.",
		);
		expect(
			validateScheduleValues(
				scheduleValues({ startDate: "2026-10-03", endDate: "2026-09-01" }),
			),
		).toBe("The last occurrence cannot come before the first one.");
		expect(
			validateScheduleValues(
				scheduleValues({ recurrence: { unit: "day", interval: 0 } }),
			),
		).toBe("Enter a repeat interval from 1 to 99.");
		expect(
			validateScheduleValues(
				scheduleValues({
					recurrence: { unit: "week", interval: 1, weekdays: [3] },
					startDate: "2026-10-06",
				}),
			),
		).toBe("The repeat days must include the first occurrence weekday.");
		expect(
			validateScheduleValues(
				scheduleValues({
					recurrence: { unit: "month", interval: 1, monthlyMode: "byDate" },
					startDate: "2026-10-03",
				}),
			),
		).toBeNull();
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

	it("rejects a matching account pair on create but keeps it editable in place", () => {
		expect(
			validateScheduleTerms(
				scheduleValues({ fromId: "checking", toId: "checking" }),
			),
		).toBe("Choose different source and destination accounts.");
		expect(
			validateScheduleValues(
				scheduleValues({ fromId: "checking", toId: "checking" }),
			),
		).toBeNull();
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
