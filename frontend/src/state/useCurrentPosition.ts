import { useQuery } from "@tanstack/react-query";
import { resolveCurrentPosition } from "../api/generated/endpoints.ts";
import {
	generatedPositionRequest,
	normalizeCurrentPosition,
} from "../api/contracts.ts";
import { todayIso } from "../domain/format.ts";
import { currentPositionQueryKey } from "./serverQuery.ts";
import { useScopedRows } from "./useScopedRows.ts";

const POSITION_ROWS = ["checkpoints", "schedules", "transactions"] as const;
const POSITION_FINGERPRINT = {
	includeEvaluations: false,
	skipMissingContent: true,
} as const;

export function useCurrentPosition({
	enabled = true,
}: {
	enabled?: boolean;
} = {}) {
	// Position is backend-owned application of recorded history: no projection
	// evaluation or balance-row display selection participates in its key.
	const scoped = useScopedRows(POSITION_ROWS, {
		enabled,
		fingerprintOptions: POSITION_FINGERPRINT,
	});
	const { checkpoints, schedules, transactions } = scoped.queries;
	const rowDataReady =
		scoped.active &&
		checkpoints?.data !== undefined &&
		schedules?.data !== undefined &&
		transactions?.data !== undefined;
	const rowPending =
		enabled &&
		(checkpoints?.isPending || schedules?.isPending || transactions?.isPending);
	const baseKey = scoped.fingerprint || "pending";
	const asOfDate = rowDataReady ? todayIso() : "";
	const rowsError =
		checkpoints?.error ?? schedules?.error ?? transactions?.error ?? null;
	const query = useQuery({
		queryKey: currentPositionQueryKey(baseKey, asOfDate),
		enabled: enabled && rowDataReady && !rowsError,
		queryFn: async ({ signal }) => {
			if (!rowDataReady) throw new Error("No financial model is available.");
			// Stored-only: the server resolves the saved model. The local
			// derivation supplies only the as-of date.
			const response = (
				await resolveCurrentPosition(generatedPositionRequest(asOfDate), {
					signal,
				})
			).data;
			const issues = response.issues?.filter(
				(issue) => issue.severity === "error",
			);
			if (response.error || issues?.length)
				throw new Error(
					response.error || issues?.map((issue) => issue.message).join(" "),
				);
			if (!response.result)
				throw new Error("The server returned no current position.");
			return normalizeCurrentPosition(response.result);
		},
	});
	return {
		data: query.data ?? null,
		status: !enabled
			? ("disabled" as const)
			: rowsError
				? ("error" as const)
				: !rowDataReady
					? rowPending
						? ("pending" as const)
						: ("error" as const)
					: query.status,
		error: rowsError
			? (rowsError.message ?? "Rows could not be loaded.")
			: !rowDataReady
				? rowPending
					? null
					: "No financial model is available."
				: (query.error?.message ?? null),
		retry: () => {
			if (rowsError || !rowDataReady) {
				void checkpoints?.refetch();
				void schedules?.refetch();
				void transactions?.refetch();
				return;
			}
			void query.refetch();
		},
	};
}
