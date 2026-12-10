import type { Schedule } from "@/api/generated/model/schedule.ts";

/** Schedules the Configure toggles offer: the server-published candidate
 * income schedules, plus any explicitly stored income id so a
 * now-ineligible choice stays visible for removal. Eligibility itself is
 * server-owned; a null income selection stays automatic. */
export function incomeSourceCandidates({
	schedules,
	candidateIds,
	incomeScheduleIds = null,
}: {
	schedules: readonly Schedule[];
	candidateIds: readonly string[];
	incomeScheduleIds?: string[] | null;
}): Schedule[] {
	const shown = new Set([...candidateIds, ...(incomeScheduleIds ?? [])]);
	return schedules.filter((schedule) => shown.has(schedule.id));
}
