import type {
	Projection,
	FinancialIndependenceRanges,
} from "../../domain/result.ts";
import {
	DEFAULT_PROJECTION_YEARS,
	useRemoteProjection,
} from "../../state/useRemoteProjection.ts";

export type OutlookProjection = {
	base: Projection | null;
	range: FinancialIndependenceRanges | null;
	pending: boolean;
	loading: boolean;
	stale: boolean;
	baseError: string | null;
	retryProjection: () => void;
	status: "disabled" | "pending" | "error" | "success";
};

/**
 * The single outlook projection chain. The chart and pinned cards' common
 * owner supplies `enabled` from saved display accounts, `rangeEnabled` plus
 * the pinned financial-independence ids that scope the range request, then
 * passes the mapped result to each section. Explicit inputs keep one request
 * and one result mapping while both sections stay mounted.
 */
export function useOutlookProjection({
	enabled,
	rangeEnabled,
	rangeEvaluationIds,
}: {
	enabled: boolean;
	rangeEnabled: boolean;
	rangeEvaluationIds?: readonly string[];
}): OutlookProjection {
	const projection = useRemoteProjection({
		enabled,
		years: DEFAULT_PROJECTION_YEARS,
		ranges: rangeEnabled,
		rangeEvaluationIds,
	});
	// A key change keeps the previous result visible: it is the previous
	// model's result, marked stale, never a stripped placeholder.
	const base = projection.base instanceof Error ? null : projection.base;
	const stale = projection.isPlaceholderData && base !== null;
	const pending =
		projection.status === "pending" || (base === null && projection.loading);
	return {
		base,
		range: projection.range,
		pending,
		loading: projection.loading,
		stale,
		baseError: projection.baseError,
		retryProjection: projection.retryProjection,
		status: projection.status,
	};
}
