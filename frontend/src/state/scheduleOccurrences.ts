import { useQuery } from "@tanstack/react-query";
import { listScheduleOccurrences } from "@/api/generated/endpoints.ts";
import { getUserScope } from "@/auth/resourceScope.ts";
import { claimOccurrenceCandidates } from "../domain/ruleSchedule.ts";
import { scopedQueryFn } from "./scopedState.ts";
import { clampMonth, isIsoDate, todayIso } from "../domain/format.ts";
import { serverQueryClient } from "./serverQuery.ts";
import { useSavedTransactions } from "./savedState.ts";
import { useUserScope } from "./useUserScope.ts";

export const scheduleOccurrencesKey = (
	scheduleId: string,
	scope = getUserScope(),
	through?: string,
) => ["schedule-occurrences", scope.key, scheduleId, through ?? ""] as const;

/** The server default horizon: today plus three calendar months, clamped. */
export function defaultOccurrencesThrough(today = todayIso()): string {
	if (!isIsoDate(today)) return today;
	const [year = 0, month = 1, day = 1] = today.split("-").map(Number);
	const targetMonth = month - 1 + 3;
	return clampMonth({
		year: year + Math.floor(targetMonth / 12),
		month: targetMonth % 12,
		day,
	});
}

/**
 * Explicit `through` for the occurrence read: the transaction's own date
 * when it falls beyond the server default horizon, otherwise undefined so
 * the server default applies. A transaction dated four months ahead can
 * therefore claim its occurrence.
 */
export function occurrenceThrough(
	happenedDay: string,
	today = todayIso(),
): string | undefined {
	if (!isIsoDate(happenedDay)) return undefined;
	return happenedDay > defaultOccurrencesThrough(today)
		? happenedDay
		: undefined;
}

/**
 * Server-provided occurrence dates for one schedule. Pass `through` from
 * `occurrenceThrough` so a post-dated transaction beyond the default
 * three-month horizon still lists its claimable occurrence.
 */
export function useScheduleOccurrences(
	scheduleId: string | null | undefined,
	through?: string,
) {
	const scope = useUserScope();
	return useQuery(
		{
			queryKey: scheduleOccurrencesKey(scheduleId ?? "", scope, through),
			enabled: Boolean(scheduleId) && scope.status === "ready",
			queryFn: scopedQueryFn({
				scope,
				fetch: async (signal) =>
					(
						await listScheduleOccurrences(
							scheduleId!,
							through ? { through } : undefined,
							{ signal },
						)
					).data,
			}),
		},
		serverQueryClient(),
	);
}

/**
 * Claim options for one schedule: server occurrences excluding dates already
 * claimed by other rows, ordered by distance to the happened day with
 * chronological tiebreak. The row's own selected date stays at the front.
 */
export function useClaimOccurrenceOptions({
	scheduleId,
	happenedDay,
	currentTransactionId,
	selectedDate,
}: {
	scheduleId: string | null | undefined;
	happenedDay: string;
	currentTransactionId?: string | null;
	selectedDate?: string | null;
}): string[] {
	const occurrencesQuery = useScheduleOccurrences(
		scheduleId,
		occurrenceThrough(happenedDay),
	);
	const savedTransactions = useSavedTransactions();
	if (!scheduleId) return [];
	const claimed = new Set<string>();
	for (const row of savedTransactions ?? []) {
		if (
			row.id !== currentTransactionId &&
			row.claimScheduleId === scheduleId &&
			row.claimOccurrenceDate
		)
			claimed.add(row.claimOccurrenceDate);
	}
	if (selectedDate) claimed.delete(selectedDate);
	return claimOccurrenceCandidates({
		occurrences: occurrencesQuery.data?.occurrences ?? [],
		postedRef: happenedDay,
		claimed,
		ownDate: selectedDate,
	});
}
