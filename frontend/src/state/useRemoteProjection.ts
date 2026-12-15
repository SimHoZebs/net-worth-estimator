import {
	keepPreviousData,
	queryOptions,
	useQuery,
	useQueryClient,
} from "@tanstack/react-query";
import { useMemo, useRef } from "react";
import { projectDeterministic } from "../api/generated/endpoints.ts";
import {
	EVALUATION_KINDS,
	type DeterministicProjectionRequest,
	type DeterministicProjectionResponse,
	type EvaluationResultEnvelope,
	type ProjectionResult,
	type StochasticProjectionRequest,
	type StochasticProjectionResult,
	normalizeProjectionResult,
	parseSSE,
	requestStochasticProjection,
	toGeneratedProjectionRequestBody,
} from "../api/index.ts";
import { projectionTransactions } from "../api/projectionTransactions.ts";
import { EVALUATION_OUTCOME_RENDERERS } from "../api/evalOutcomes.ts";
import { financialIndependenceRange } from "../api/financialIndependence.ts";
import { UserScopeError } from "../api/scopedRequest.ts";
import { getUserScope } from "../auth/resourceScope.ts";
import { isoDateFromEpochSeconds, todayIso } from "../domain/format.ts";
import { evaluationFromInstance } from "../domain/model.ts";
import type {
	Projection,
	FinancialIndependenceRanges,
} from "../domain/result.ts";
import { horizonDate } from "../domain/result.ts";
import {
	deterministicQueryKey,
	serverQueryClient,
	stochasticQueryKey,
} from "./serverQuery.ts";
import { dismissKey, notifyError } from "./notifications.ts";
import { assertCurrentScope } from "./scopedState.ts";
import {
	normalizedEvaluations,
	type ProjectionRows,
	type ProjectionSource,
} from "./projectionSource.ts";
import { useScopedRows } from "./useScopedRows.ts";
import { useUserScope } from "./useUserScope.ts";

/**
 * Shared projection defaults. Production callers pass explicit years/ranges;
 * these cover tests and callers that only override one axis.
 */
export const DEFAULT_PROJECTION_YEARS = 20;
export const DEFAULT_PROJECTION_RANGES = true;
/**
 * The production range always requests this fixed number of seeded runs, so
 * the backend can share one computation and store the result for reuse.
 */
export const DEFAULT_STOCHASTIC_RUN_COUNT = 400;
export const DEFAULT_STOCHASTIC_SEED = 42;

export interface ProjectionDateRange {
	startDate?: string;
	endDate?: string;
}

type ProjectionInput = ProjectionRows & {
	startDate?: string;
};

function projectionStartOf(input: ProjectionInput): string {
	return input.startDate || todayIso();
}

export interface UseRemoteProjectionOptions {
	years?: number;
	ranges?: boolean;
	// Requested timeline slice. Undefined keeps the full span the hook has
	// always fetched: everything through the horizon end.
	dateRange?: ProjectionDateRange;
	// Saved evaluation instance ids the range request is calculated for.
	// The server resolves them against the saved model, so only ids travel.
	// Undefined keeps the full saved evaluation set in the range request.
	// An empty list starts no range at all. The deterministic request
	// always evaluates every saved evaluation.
	rangeEvaluationIds?: readonly string[];
	// When false the hook issues no requests.
	enabled?: boolean;
}

const MISSING_MODEL_MESSAGE =
	"No server financial model is available for projection. Load or replace a model before calculating.";

async function fetchDeterministicResult(
	input: ProjectionInput,
	years: number,
	range: ProjectionDateRange,
	signal: AbortSignal,
): Promise<ProjectionResult> {
	const request: DeterministicProjectionRequest = {
		...projectionRequest(input, years),
		range,
	};
	const response: DeterministicProjectionResponse = (
		await projectDeterministic(toGeneratedProjectionRequestBody(request), {
			signal,
		})
	).data;
	const responseError = projectionResponseError(response);
	if (responseError) throw responseError;
	if (!response.result)
		throw new Error(
			"The server returned no projection result. Retry the request.",
		);
	// The transport cast above is unchecked JSON; the normalizer rebuilds
	// the result from unknown and throws on malformed payloads.
	return normalizeProjectionResult(response.result as unknown);
}

export function projectionRequest(
	model: ProjectionInput,
	years: number,
	evaluationIds?: readonly string[],
): Pick<DeterministicProjectionRequest, "settings"> {
	const horizonYears = Number.isFinite(years)
		? Math.max(1, Math.trunc(years))
		: 1;
	return {
		settings: {
			fallbackProjectionStartDate: projectionStartOf(model),
			horizonYears,
			...(evaluationIds === undefined
				? {}
				: { evaluationIds: [...evaluationIds] }),
		},
	};
}

// The default slice keeps the full span through the horizon end.
export function resolveProjectionRange(
	model: ProjectionInput,
	years: number,
	override?: ProjectionDateRange,
): ProjectionDateRange {
	if (override) return override;
	const horizonYears = Number.isFinite(years)
		? Math.max(1, Math.trunc(years))
		: 1;
	try {
		return {
			endDate: horizonDate({
				start: projectionStartOf(model),
				years: horizonYears,
			}),
		};
	} catch {
		return {};
	}
}

export function projectionRangeKey(range: ProjectionDateRange): string {
	return `${range.startDate ?? ""}..${range.endDate ?? ""}`;
}

function rowBalances(
	row: ProjectionResult["timeline"]["rows"][number],
	startingBalances: Record<string, number> | null,
	endingBalances: Record<string, number> | null,
	first: boolean,
	last: boolean,
): Record<string, number> {
	if (row.accountSnapshots.length)
		return Object.fromEntries(
			row.accountSnapshots.map((snapshot) => [
				snapshot.accountId,
				snapshot.balance,
			]),
		);
	if (first && startingBalances) return startingBalances;
	if (last && endingBalances) return endingBalances;
	return {};
}

export function projectionResultToLocal(
	result: ProjectionResult,
	model: ProjectionRows | null,
	horizonYears?: number,
): Projection {
	const rows = result.timeline.rows;
	// Starting/ending balance records built at most once per mapping instead
	// of once per timeline row.
	let startingBalances: Record<string, number> | null = null;
	let endingBalances: Record<string, number> | null = null;
	const balancesFor = (kind: "starting" | "ending"): Record<string, number> => {
		if (kind === "starting") {
			if (!startingBalances) {
				startingBalances = Object.fromEntries(
					result.accountSummaries.map((summary) => [
						summary.accountId,
						summary.startingBalance,
					]),
				);
			}
			return startingBalances;
		}
		if (!endingBalances) {
			endingBalances = Object.fromEntries(
				result.accountSummaries.map((summary) => [
					summary.accountId,
					summary.endingBalance,
				]),
			);
		}
		return endingBalances;
	};
	const needsStarting =
		rows.length === 0 || rows[0]!.accountSnapshots.length === 0;
	const needsEnding =
		rows.length > 0 && rows[rows.length - 1]!.accountSnapshots.length === 0;
	const starting =
		needsStarting || rows.length === 0 ? balancesFor("starting") : null;
	const ending = needsEnding ? balancesFor("ending") : null;
	const points = rows.length
		? rows.map((row, index) => ({
				date: row.date,
				total: row.netWorth,
				balances: rowBalances(
					row,
					starting,
					ending,
					index === 0,
					index === rows.length - 1,
				),
			}))
		: [
				{
					date: result.milestones.projectionStartDate,
					total: result.summary.currentNetWorth,
					balances: { ...starting! },
				},
			];
	const projectionStartDate = result.milestones.projectionStartDate;
	const startCheckpoint =
		model?.checkpoints.some(
			(checkpoint) =>
				isoDateFromEpochSeconds(checkpoint.observedAt) === projectionStartDate,
		) ?? false;
	const transactions = projectionTransactions(result, model, {
		startCheckpoint,
	});
	const balances = new Map(
		result.accountSummaries.map((summary) => [summary.accountId, summary]),
	);
	const envelopeByID = new Map<string, EvaluationResultEnvelope>();
	for (const kind of EVALUATION_KINDS) {
		for (const envelope of result.evaluations[kind]) {
			envelopeByID.set(envelope.instanceId, envelope);
		}
	}
	const horizonEnd =
		horizonYears === undefined
			? null
			: horizonDate({ start: projectionStartDate, years: horizonYears });
	// One evaluation list for every kind, in backend kind order. Disabled
	// instances stay in the list so cards render them as Paused.
	const evaluations = EVALUATION_KINDS.flatMap((kind) =>
		(model?.evaluations[kind] ?? []).map((instance) =>
			EVALUATION_OUTCOME_RENDERERS[kind](
				evaluationFromInstance(kind, instance),
				envelopeByID.get(instance.instanceId),
				{
					currentNetWorth: result.summary.currentNetWorth,
					accountBalances: balances,
					projectionStartDate,
					transactions,
					model,
					horizonEndDate: horizonEnd,
					horizonYears: horizonYears ?? null,
				},
			),
		),
	);
	return {
		points,
		currentNetWorth: result.summary.currentNetWorth,
		changeSinceFirstSync: result.summary.changeSinceFirstSync
			? {
					...result.summary.changeSinceFirstSync,
					fraction: result.summary.changeSinceFirstSync.fraction ?? null,
				}
			: null,
		transactions,
		firstFailure:
			transactions.find((transaction) => transaction.constraint !== null) ??
			null,
		evaluations,
		startDateHasCheckpoint: startCheckpoint,
	};
}

export function stochasticResultToLocal(
	result: StochasticProjectionResult,
): FinancialIndependenceRanges {
	return {
		financialIndependence: Object.fromEntries(
			result.evaluations.financialIndependence.map((envelope) => [
				envelope.instanceId,
				financialIndependenceRange(envelope, result.config.runCount),
			]),
		),
	};
}

function projectionResponseError(
	response: DeterministicProjectionResponse,
): Error | null {
	if (response.error) return new Error(response.error);
	const errors = (response.issues ?? []).filter(
		(issue) => issue.severity === "error",
	);
	if (!errors.length) return null;
	return new Error(errors.map((issue) => issue.message).join(" "));
}

// Abortion travels disguised: the API client wraps every fetch rejection,
// including aborts, in ApiNetworkError carrying the original as cause.
// Walk the chain instead of matching the surface type.
function isAbortError(cause: unknown): boolean {
	let current: unknown = cause;
	for (let depth = 0; depth < 5; depth++) {
		if (typeof DOMException !== "undefined" && current instanceof DOMException)
			return current.name === "AbortError";
		if (!(current instanceof Error)) return false;
		if (current.name === "AbortError") return true;
		current = (current as { cause?: unknown }).cause;
	}
	return false;
}

const PROJECTION_ROWS = [
	"status",
	"balances",
	"transactions",
	"schedules",
	"purchases",
	"checkpoints",
	"evaluations",
] as const;

function useProjectionSource(enabled: boolean): {
	source: ProjectionSource | null;
	hasModel: boolean;
	pending: boolean;
	error: string | null;
} {
	const scoped = useScopedRows(PROJECTION_ROWS, { enabled });
	const status = scoped.queries.status!;
	const balances = scoped.queries.balances!;
	const transactions = scoped.queries.transactions!;
	const schedules = scoped.queries.schedules!;
	const purchases = scoped.queries.purchases!;
	const checkpoints = scoped.queries.checkpoints!;
	const evaluations = scoped.queries.evaluations!;
	const rowError =
		[
			balances,
			transactions,
			schedules,
			purchases,
			checkpoints,
			evaluations,
		].find((row) => row.error)?.error ?? null;
	// The React Compiler memoizes this source on the six row-query data
	// values and the scope, so it keeps its identity across renders until
	// the server rows change and downstream projection keys stay stable.
	const memoizedSource: ProjectionSource | null = (() => {
		if (!scoped.active) return null;
		if (status.error) return null;
		if (status.data?.hasModel !== true) return null;
		if (rowError) return null;
		const balancesData = balances.data;
		const transactionsData = transactions.data;
		const schedulesData = schedules.data;
		const purchasesData = purchases.data;
		const checkpointsData = checkpoints.data;
		const summaryData = evaluations.data;
		if (
			balancesData === undefined ||
			transactionsData === undefined ||
			schedulesData === undefined ||
			purchasesData === undefined ||
			checkpointsData === undefined ||
			summaryData === undefined
		)
			return null;
		return {
			// One model identity from the scoped rows: server revisions
			// where they exist, row content only where they do not.
			modelKey: scoped.modelKey,
			startDate: todayIso(),
			transactions: transactionsData.transactions,
			schedules: schedulesData.schedules,
			checkpoints: checkpointsData.checkpoints,
			evaluations: normalizedEvaluations(summaryData.evaluations),
		};
	})();
	if (!scoped.active)
		return { source: null, hasModel: false, pending: false, error: null };
	if (status.error)
		return {
			source: null,
			hasModel: false,
			pending: false,
			error: status.error.message,
		};
	if (status.data?.hasModel !== true)
		return {
			source: null,
			hasModel: false,
			pending: status.isPending,
			error: null,
		};
	if (rowError)
		return {
			source: null,
			hasModel: true,
			pending: false,
			error: rowError.message,
		};
	if (!memoizedSource)
		return { source: null, hasModel: true, pending: true, error: null };
	return {
		source: memoizedSource,
		hasModel: true,
		pending: false,
		error: null,
	};
}

/** The query owns the stream; every observer shares one final result. */
function stochasticProjectionOptions({
	queryKey,
	request,
	mapResult,
}: {
	queryKey: readonly unknown[];
	request: StochasticProjectionRequest | null;
	mapResult: (
		result: StochasticProjectionResult,
	) => FinancialIndependenceRanges;
}) {
	return queryOptions<FinancialIndependenceRanges>({
		queryKey,
		enabled: request !== null,
		retry: false,
		// Ranges are pure functions of their key: reusable forever.
		staleTime: Infinity,
		queryFn: async ({
			signal,
			client,
		}): Promise<FinancialIndependenceRanges> => {
			if (!request) throw new Error("No range calculation was requested.");
			const scope = getUserScope();
			const assertCurrent = () => {
				signal.throwIfAborted();
				assertCurrentScope(scope);
			};
			try {
				const response = await requestStochasticProjection(request, {
					signal,
				});
				assertCurrent();
				let finalRange: FinancialIndependenceRanges | null = null;
				let streamError: string | null = null;
				const parseError = await parseSSE(
					response,
					{
						// Progress events carry only the fraction the caller does
						// not consume; the query resolves with the final range
						// alone, so a cancelled stream leaves nothing cached.
						onResult: (data) => {
							finalRange = mapResult(data.result);
						},
						onError: (data) => {
							streamError = data.error;
						},
					},
					signal,
				);
				assertCurrent();
				if (!finalRange)
					throw new Error(
						streamError ??
							parseError?.message ??
							"The range stream ended before returning a result. Retry the calculation.",
					);
				dismissKey("projection-range");
				return finalRange;
			} catch (cause) {
				// Retired sessions and query cancellation never create retry notices.
				assertCurrent();
				const error =
					cause instanceof Error
						? cause
						: new Error("The range request failed. Retry the calculation.");
				if (!(error instanceof UserScopeError))
					notifyError("projection-range", error.message, {
						label: "Retry range calculation",
						onAction: () => client.refetchQueries({ queryKey, exact: true }),
						pendingLabel: "Retrying…",
					});
				throw error;
			}
		},
	});
}

export function useRemoteProjection({
	years: yearsOverride,
	ranges: rangesOverride,
	dateRange: dateRangeOverride,
	rangeEvaluationIds,
	enabled = true,
}: UseRemoteProjectionOptions = {}) {
	const scope = useUserScope();
	const rowSource = useProjectionSource(enabled);
	const baseSource = scope.status === "ready" ? rowSource.source : null;
	const hasModel = rowSource.hasModel;
	const activeSource = baseSource;
	// Manual memos stay in this hook only: the React Compiler bails on it
	// (the queryClient ref assignment below reads a ref during render), so
	// it cannot memoize these values itself. The projection source hook
	// above compiles cleanly and needs no manual memo.
	const baseKey = useMemo(
		() => (baseSource ? baseSource.modelKey : "pending"),
		[baseSource],
	);
	const evalKey = "base";
	// The range request scopes stochastic evaluation to the selected saved
	// instances by id; the server resolves them against the saved model.
	const rangeEvalKey = useMemo(
		() =>
			rangeEvaluationIds === undefined
				? evalKey
				: `ids:${JSON.stringify([...rangeEvaluationIds].sort())}`,
		[rangeEvaluationIds, evalKey],
	);
	const years = yearsOverride ?? DEFAULT_PROJECTION_YEARS;
	const ranges = rangesOverride ?? DEFAULT_PROJECTION_RANGES;
	const effectiveRange = useMemo(
		() =>
			baseSource
				? resolveProjectionRange(baseSource, years, dateRangeOverride)
				: null,
		[baseSource, years, dateRangeOverride],
	);
	const rangeKey = effectiveRange ? projectionRangeKey(effectiveRange) : "";
	const queryClient = useQueryClient();
	const queryClientRef = useRef(queryClient);
	// oxlint-disable-next-line react/refs
	queryClientRef.current = queryClient;
	const reportDeterministicError = (queryKey: readonly unknown[]) => ({
		label: "Retry calculation",
		onAction: () =>
			queryClientRef.current.refetchQueries({ queryKey, exact: true }),
		pendingLabel: "Retrying…",
	});
	const notifyDeterministicError = (
		queryKey: readonly unknown[],
		cause: unknown,
	) => {
		if (!isAbortError(cause) && !(cause instanceof UserScopeError))
			notifyError(
				"projection",
				cause instanceof Error && cause.message
					? cause.message
					: "The projection request failed. Retry the connection.",
				reportDeterministicError(queryKey),
			);
	};
	// Mapping lives in the fetch chain, as the stochastic query maps inside
	// its own query function: the cache stores the domain projection, the
	// raw result never leaves this module, and every consumer of a key
	// shares the one mapped object. The source snapshot is captured for
	// this fetch before any await, so a mid-fetch source change cannot
	// remap this result against newer rows.
	const deterministic = useQuery({
		queryKey: deterministicQueryKey(baseKey, years, rangeKey, evalKey),
		queryFn: async ({ signal, queryKey }): Promise<Projection> => {
			const current = activeSource;
			if (!current) throw new Error(MISSING_MODEL_MESSAGE);
			const range = effectiveRange ?? resolveProjectionRange(current, years);
			const horizonYears = projectionRequest(current, years).settings
				.horizonYears;
			let result: ProjectionResult;
			try {
				result = await fetchDeterministicResult(current, years, range, signal);
			} catch (cause) {
				notifyDeterministicError(queryKey, cause);
				throw cause;
			}
			// Mapping is further work after fetching: a retired scope drops
			// the result here instead of mapping it for the old key.
			assertCurrentScope(scope);
			let projection: Projection;
			try {
				projection = projectionResultToLocal(result, current, horizonYears);
			} catch (cause) {
				const error =
					cause instanceof Error && cause.message
						? cause
						: new Error("The projection could not be mapped for display.");
				notifyDeterministicError(queryKey, error);
				throw error;
			}
			dismissKey("projection");
			return projection;
		},
		enabled: enabled && activeSource !== null,
		// keepPreviousData holds the previous key's mapped projection while
		// the new key loads: the previous model result, rendered explicitly
		// stale, never a remapping of previous rows under the new source.
		placeholderData: keepPreviousData,
		retry: false,
	});
	const sourcePending = enabled && rowSource.pending;
	const missingModel =
		enabled && !hasModel && !sourcePending && rowSource.error === null;
	const missingError = useMemo(() => new Error(MISSING_MODEL_MESSAGE), []);
	const sourceError = rowSource.error;
	const base: Projection | Error | null = missingModel
		? missingError
		: sourceError
			? new Error(sourceError)
			: (deterministic.data ?? null);
	const baseError =
		missingModel || sourceError
			? missingModel
				? MISSING_MODEL_MESSAGE
				: sourceError
			: deterministic.isError
				? deterministic.error?.message ||
					"The projection request failed. Retry the connection."
				: null;
	const loading = sourcePending || deterministic.isFetching;
	const runCount = DEFAULT_STOCHASTIC_RUN_COUNT;
	const seed = DEFAULT_STOCHASTIC_SEED;
	// When pinned range evaluation ids are provided, an empty set starts no range.
	const rangeEnabled =
		enabled &&
		ranges &&
		activeSource !== null &&
		(rangeEvaluationIds === undefined || rangeEvaluationIds.length > 0);
	// The range re-anchors with the deterministic projection: its key carries
	// the same range slice and the projection start date (today on every new
	// view), so a next-day view never reuses yesterday's probability.
	const rangeQueryKey = rangeEnabled
		? stochasticQueryKey(
				baseKey,
				years,
				runCount,
				seed,
				0,
				rangeEvalKey,
				rangeKey,
				activeSource.startDate,
			)
		: ["stochastic-projection-disabled"];
	const rangeRequest: StochasticProjectionRequest | null =
		rangeEnabled && activeSource
			? {
					...projectionRequest(activeSource, years, rangeEvaluationIds),
					config: { runCount, seed },
				}
			: null;
	const rangeQuery = useQuery(
		stochasticProjectionOptions({
			queryKey: rangeQueryKey,
			request: rangeRequest,
			mapResult: stochasticResultToLocal,
		}),
		serverQueryClient(),
	);

	return {
		base,
		status: !enabled
			? ("disabled" as const)
			: missingModel || sourceError !== null || deterministic.isError
				? ("error" as const)
				: sourcePending || deterministic.isPending
					? ("pending" as const)
					: ("success" as const),
		isPlaceholderData: deterministic.isPlaceholderData,
		range: rangeQuery.data ?? null,
		baseError,
		retryProjection: () => {
			void deterministic.refetch();
		},
		loading,
	};
}
