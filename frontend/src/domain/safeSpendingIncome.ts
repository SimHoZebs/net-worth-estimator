import type { Schedule } from "@/api/generated/model/schedule.ts";
import type { Account } from "./model.ts";

/** Recurring inflows into the configured cash accounts. Future
 * starts remain selectable; payment eligibility is decided from posted facts.
 * A null income selection stays automatic; an explicit list adds otherwise
 * ineligible sources to the candidate set. */
export function incomeSourceCandidates({
	accounts,
	schedules,
	spendingIds,
	incomeScheduleIds = null,
	today,
}: {
	accounts: Account[];
	schedules: Schedule[];
	spendingIds: string[];
	incomeScheduleIds?: string[] | null;
	today: string;
}): Schedule[] {
	const available = new Set(
		accounts
			.filter((account) => account.enabled && !account.archived)
			.map((account) => account.id),
	);
	const destinations = new Set(spendingIds.filter((id) => available.has(id)));
	const selected = new Set(incomeScheduleIds ?? []);
	return schedules.filter(
		(schedule) =>
			(selected.has(schedule.id) ||
				(schedule.enabled &&
					(schedule.endDate === null || schedule.endDate >= today))) &&
			schedule.sourceAccountId === null &&
			Boolean(
				schedule.destinations?.some((destination) =>
					destinations.has(destination),
				),
			),
	);
}
