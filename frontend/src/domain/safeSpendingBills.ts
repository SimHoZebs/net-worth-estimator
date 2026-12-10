import type { Schedule } from "@/api/generated/model/schedule.ts";
import { literalAmountOf } from "./transactionRows.ts";

export interface BillCandidate {
	id: string;
	name: string;
	amount: number | null;
}

/** Rows the Configure toggles offer: the server-published candidate bill
 * schedules, plus any explicitly stored bill id so a now-ineligible choice
 * stays visible for removal. Eligibility itself is server-owned. */
export function billCandidates(
	schedules: readonly Schedule[],
	candidateIds: readonly string[],
	storedIds: readonly string[] | null = null,
): BillCandidate[] {
	const shown = new Set([...candidateIds, ...(storedIds ?? [])]);
	return schedules
		.filter((schedule) => shown.has(schedule.id))
		.map((schedule) => ({
			id: schedule.id,
			name: schedule.name || schedule.id,
			amount: literalAmountOf(schedule.amount),
		}));
}
