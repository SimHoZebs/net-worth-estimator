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
	baseError: string | null;
	retryProjection: () => void;
	status: "disabled" | "pending" | "error" | "success";
};

/**
 * The single outlook projection chain. The chart and pinned cards' common
 * owner supplies `enabled` from saved display accounts and `rangeEnabled`
 * from saved evaluations that match persisted pins, then passes the mapped
 * result to each section. Explicit inputs keep one request and one result
 * mapping while both sections stay mounted.
 */
export function useOutlookProjection({
	enabled,
	rangeEnabled,
}: {
	enabled: boolean;
	rangeEnabled: boolean;
}): OutlookProjection {
	const projection = useRemoteProjection({
		enabled,
		years: DEFAULT_PROJECTION_YEARS,
		ranges: rangeEnabled,
	});
	// Previous-input placeholders are not the active model's results.
	const base =
		projection.base instanceof Error || projection.isPlaceholderData
			? null
			: projection.base;
	const pending =
		projection.status === "pending" ||
		(projection.isPlaceholderData && projection.loading);
	return {
		base,
		range: projection.range,
		pending,
		loading: projection.loading,
		baseError: projection.baseError,
		retryProjection: projection.retryProjection,
		status: projection.status,
	};
}
