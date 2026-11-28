import { useQuery } from "@tanstack/react-query";
import { useMemo } from "react";
import { resolveCurrentPosition } from "../api/generated/endpoints.ts";
import {
	generatedPositionRequest,
	normalizeCurrentPosition,
} from "../api/contracts.ts";
import { currentPositionQueryKey } from "./serverQuery.ts";
import { projectionModelKey } from "./projectionKeys.ts";
import { projectionStartDate } from "./projectionSource.ts";
import { todayIso } from "../domain/format.ts";
import { useScopedRows } from "./useScopedRows.ts";
import { useUserScope } from "./useUserScope.ts";
import type { FinancialModel } from "../api/contracts.ts";

const POSITION_ROWS = [
	"balances",
	"checkpoints",
	"schedules",
	"transactions",
] as const;
const POSITION_FINGERPRINT = {
	includeEvaluations: false,
	skipMissingContent: true,
} as const;

export function useCurrentPosition({
	model,
	enabled = true,
}: {
	model?: FinancialModel | null;
	enabled?: boolean;
} = {}) {
	// Position is backend-owned application of recorded history: no forecast
	// evaluation participates in its key or its readiness.
	const scope = useUserScope();
	const scoped = useScopedRows(POSITION_ROWS, {
		enabled: model === undefined && enabled,
		fingerprintOptions: POSITION_FINGERPRINT,
	});
	const { balances, checkpoints, schedules, transactions } = scoped.queries;
	const overrideModel = model !== undefined ? model : null;
	const baseModel = scope.status === "ready" ? overrideModel : null;
	const hasOverride = model !== undefined;
	const rowDataReady =
		checkpoints.data !== undefined &&
		schedules.data !== undefined &&
		transactions.data !== undefined;
	const rowPending =
		model === undefined &&
		(checkpoints.isPending || schedules.isPending || transactions.isPending);
	const baseKey = useMemo(
		() =>
			hasOverride
				? projectionModelKey(baseModel)
				: scoped.fingerprint || "pending",
		[hasOverride, baseModel, scoped.fingerprint],
	);
	const asOfDate = hasOverride
		? baseModel
			? projectionStartDate(baseModel)
			: ""
		: rowDataReady
			? todayIso()
			: "";
	const hasBase = hasOverride ? baseModel !== null : rowDataReady;
	const rowsError = hasOverride
		? null
		: (balances.error ??
			checkpoints.error ??
			schedules.error ??
			transactions.error ??
			null);
	const query = useQuery({
		queryKey: currentPositionQueryKey(baseKey, asOfDate),
		enabled: enabled && hasBase && !rowsError,
		queryFn: async ({ signal }) => {
			if (!hasBase) throw new Error("No financial model is available.");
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
				: !hasBase
					? rowPending
						? ("pending" as const)
						: ("error" as const)
					: query.status,
		error: rowsError
			? (rowsError.message ?? "Rows could not be loaded.")
			: !hasBase
				? rowPending
					? null
					: "No financial model is available."
				: (query.error?.message ?? null),
		retry: () => {
			if (rowsError || (!hasBase && model === undefined)) {
				void checkpoints.refetch();
				void schedules.refetch();
				void transactions.refetch();
				void balances.refetch();
				return;
			}
			void query.refetch();
		},
	};
}
