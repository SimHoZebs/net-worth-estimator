import {
	keepPreviousData,
	queryOptions,
	useQuery,
	useQueryClient,
} from "@tanstack/react-query";
import { useEffect, useMemo, useRef } from "react";
import { projectDeterministic } from "../api/generated/endpoints.ts";
import {
	type DeterministicProjectionRequest,
	type DeterministicProjectionResponse,
	type EvaluationTables,
	type ProjectionResult,
	type StochasticProjectionRequest,
	type StochasticProjectionResult,
	normalizeProjectionResult,
	parseSSE,
	requestStochasticProjection,
	toGeneratedProjectionRequestBody,
} from "../api/index.ts";
import { projectionTransactions } from "../api/projectionTransactions.ts";
import {
	OTHER_EVAL_OUTCOME_RENDERERS,
	balanceEvaluation,
	thresholdEvaluation,
	valueRecord,
} from "../api/evalOutcomes.ts";
import { financialIndependenceRange } from "../api/financialIndependence.ts";
import { UserScopeError } from "../api/scopedRequest.ts";
import { getUserScope } from "../auth/resourceScope.ts";
import { isoDateFromEpochSeconds, todayIso } from "../domain/format.ts";
import type { Projection, FinancialIndependenceRanges } from "../domain/result.ts";
import { horizonDate } from "../domain/result.ts";
import {
	deterministicQueryKey,
	serverQueryClient,
	stochasticQueryKey,
} from "./serverQuery.ts";
import { dismissKey, notifyError } from "./notifications.ts";
import { projectionEvaluationKey } from "./projectionKeys.ts";
import {
	normalizedEvaluations,
	type ProjectionRows,
	type ProjectionSource,
} from "./projectionSource.ts";
import { useScopedRows } from "./useScopedRows.ts";
import { useUserScope } from "./useUserScope.ts";
import { purchaseEvaluationResult } from "./purchaseEvaluation.ts";

/**
 * Shared projection defaults. Production callers pass explicit years/ranges;
 * these cover tests and callers that only override one axis.
 */
export const DEFAULT_PROJECTION_YEARS = 20;
export const DEFAULT_PROJECTION_RANGES = true;

export interface ProjectionDateRange {
	startDate?: string;
	endDate?: string;
}

type ProjectionInput = ProjectionRows & {
	startDate?: string;
	revision?: string;
};

function projectionStartOf(input: ProjectionInput): string {
	return input.startDate || todayIso();
}

function projectionKeyOf(input: ProjectionInput): string {
	if (input.revision) return input.revision;
	return JSON.stringify(input);
}

export interface UseRemoteProjectionOptions {
	years?: number;
	ranges?: boolean;
	// Request-local evaluation scope. It participates in model/cache identity.
	evaluations?: EvaluationTables;
	// Requested timeline slice. Undefined keeps the full span the hook has
	// always fetched: everything through the horizon end.
	dateRange?: ProjectionDateRange;
	// Financial-independence instance ids the range request is calculated
	// for. Undefined keeps the full saved evaluation set in the range
	// request. The deterministic request always carries every evaluation.
	rangeEvaluationIds?: readonly string[];
	// When false the hook issues no requests.
	enabled?: boolean;
}

const MISSING_MODEL_MESSAGE =
	"No server financial model is available for projection. Load or replace a model before calculating.";

/** Keep chart history while hiding stale evaluation output during a key change. */
function placeholderProjection(previous: Projection): Projection {
	return {
		...previous,
		evaluations: [],
		otherEvaluations: [],
		plannedPurchases: null,
	};
}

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
	return normalizeProjectionResult(response.result);
}

export function projectionRequest(
	model: ProjectionInput,
	years: number,
): Pick<DeterministicProjectionRequest, "settings"> {
	const horizonYears = Number.isFinite(years)
		? Math.max(1, Math.trunc(years))
		: 1;
	return {
		settings: {
			fallbackProjectionStartDate: projectionStartOf(model),
			horizonYears,
			evaluations: normalizedEvaluations(model.evaluations),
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
	const thresholdByID = new Map(
		result.evaluations.netWorthThreshold.map((evaluation) => [
			evaluation.instanceId,
			evaluation,
		]),
	);
	const balanceByID = new Map(
		result.evaluations.accountBalance.map((evaluation) => [
			evaluation.instanceId,
			evaluation,
		]),
	);
	const independenceByID = new Map(
		result.evaluations.financialIndependence.map((evaluation) => [
			evaluation.instanceId,
			evaluation,
		]),
	);
	const fulfillmentByID = new Map(
		result.evaluations.transactionFulfillment.map((evaluation) => [
			evaluation.instanceId,
			evaluation,
		]),
	);
	const cycleByID = new Map(
		(result.evaluations.cycleFulfillment ?? []).map((evaluation) => [
			evaluation.instanceId,
			evaluation,
		]),
	);
	const evaluations = [
		...(model?.evaluations.netWorthThreshold ?? [])
			.filter((evaluation) => evaluation.enabled)
			.map((evaluation) =>
				thresholdEvaluation(
					evaluation,
					thresholdByID.get(evaluation.instanceId),
					result.summary.currentNetWorth,
				),
			),
		...(model?.evaluations.accountBalance ?? [])
			.filter((evaluation) => evaluation.enabled)
			.map((evaluation) =>
				balanceEvaluation(
					evaluation,
					balanceByID.get(evaluation.instanceId),
					balances,
				),
			),
	];
	// Eval displays resolve through the outcome renderer registry: pure
	// readers over the cached base path plus each evaluation envelope. A
	// missing envelope renders indeterminate values without refetching.
	const horizonEnd =
		horizonYears === undefined
			? null
			: horizonDate({ start: projectionStartDate, years: horizonYears });
	const otherEvaluations = [
		...(model?.evaluations.financialIndependence ?? []).map((evaluation) =>
			OTHER_EVAL_OUTCOME_RENDERERS.financialIndependence(evaluation, {
				envelope: independenceByID.get(evaluation.instanceId),
				transactionIds: null,
				enabled: evaluation.enabled,
				model,
				projectionStartDate,
				horizonEndDate: horizonEnd,
			}),
		),
		...(model?.evaluations.transactionFulfillment ?? []).map((evaluation) =>
			OTHER_EVAL_OUTCOME_RENDERERS.transactionFulfillment(evaluation, {
				envelope: fulfillmentByID.get(evaluation.instanceId),
				transactionIds: Array.isArray(
					valueRecord(evaluation.config)?.transactionIds,
				)
					? (valueRecord(evaluation.config)!.transactionIds as string[])
					: null,
				enabled: evaluation.enabled,
			}),
		),
		...(model?.evaluations.cycleFulfillment ?? []).map((evaluation) =>
			OTHER_EVAL_OUTCOME_RENDERERS.cycleFulfillment(evaluation, {
				envelope: cycleByID.get(evaluation.instanceId),
				transactionIds: null,
				enabled: evaluation.enabled,
			}),
		),
	];
	return {
		points,
		currentNetWorth: result.summary.currentNetWorth,
		transactions,
		firstFailure:
			transactions.find((transaction) => transaction.constraint !== null) ??
			null,
		evaluations,
		otherEvaluations,
		inflows: result.totals.externalInflowAmount,
		outflows: result.totals.externalOutflowAmount,
		transfers: result.totals.internalTransferAmount,
		startDateHasCheckpoint: startCheckpoint,
		plannedPurchases: purchaseEvaluationResult(
			result.evaluations,
			model?.evaluations,
		),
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

function randomRunCount(): number {
	return 400;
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
	// Memoized on the six row-query data values and the scope: the source
	// object keeps its identity across renders until the server rows change,
	// so downstream projection keys and mapped results stay stable.
	const memoizedSource = useMemo<ProjectionSource | null>(() => {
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
			// Distinct from the named fingerprint: projection identity is the
			// deduplicated, sorted set of row revisions.
			revision: scoped.revision,
			startDate: todayIso(),
			transactions: transactionsData.transactions,
			schedules: schedulesData.schedules,
			plannedPurchases: purchasesData.plannedPurchases,
			checkpoints: checkpointsData.checkpoints,
			evaluations: normalizedEvaluations(summaryData.evaluations),
		};
	}, [
		scoped.active,
		scoped.revision,
		status.error,
		status.data,
		rowError,
		balances.data,
		transactions.data,
		schedules.data,
		purchases.data,
		checkpoints.data,
		evaluations.data,
	]);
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

interface StreamSnapshot {
	range: FinancialIndependenceRanges | null;
	progress: number;
	complete: boolean;
}

/** The query owns the stream and every published snapshot, not its first observer. */
function stochasticProjectionOptions({
	queryKey,
	request,
	mapResult,
}: {
	queryKey: readonly unknown[];
	request: StochasticProjectionRequest | null;
	mapResult: (result: StochasticProjectionResult) => FinancialIndependenceRanges;
}) {
	return queryOptions<StreamSnapshot>({
		queryKey,
		enabled: request !== null,
		retry: false,
		// A partial snapshot is never a reusable completed calculation.
		staleTime: (query) => (query.state.data?.complete ? Infinity : 0),
		queryFn: async ({ signal, client }): Promise<StreamSnapshot> => {
			if (!request) throw new Error("No range calculation was requested.");
			const scope = getUserScope();
			let snapshot: StreamSnapshot = {
				range: null,
				progress: 0,
				complete: false,
			};
			const assertCurrent = () => {
				signal.throwIfAborted();
				if (getUserScope() !== scope) throw new UserScopeError();
			};
			const publish = (update: Partial<StreamSnapshot>) => {
				assertCurrent();
				snapshot = { ...snapshot, ...update };
				client.setQueryData(queryKey, snapshot);
			};
			const progress = (fraction: number) =>
				Number.isFinite(fraction) ? Math.max(0, Math.min(1, fraction)) : 0;
			try {
				publish(snapshot);
				const response = await requestStochasticProjection(request, {
					signal,
				});
				assertCurrent();
				let finalRange: FinancialIndependenceRanges | null = null;
				let streamError: string | null = null;
				const parseError = await parseSSE(
					response,
					{
						onProgress: (data) =>
							publish({ progress: progress(data.progress.fraction) }),
						onPartial: (data) =>
							publish({
								progress: progress(data.progress.fraction),
								range: mapResult(data.partial),
							}),
						onResult: (data) => {
							finalRange = mapResult(data.result);
							publish({ range: finalRange, progress: 1 });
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
				return { range: finalRange, progress: 1, complete: true };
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
	evaluations: evaluationsOverride,
	dateRange: dateRangeOverride,
	rangeEvaluationIds,
	enabled = true,
}: UseRemoteProjectionOptions = {}) {
	const scope = useUserScope();
	const rowSource = useProjectionSource(enabled);
	const baseSource = scope.status === "ready" ? rowSource.source : null;
	const hasModel = rowSource.hasModel;
	const evaluationScope = useMemo(
		() =>
			evaluationsOverride === undefined
				? null
				: normalizedEvaluations(evaluationsOverride),
		[evaluationsOverride],
	);
	const activeSource = useMemo(
		() =>
			baseSource && evaluationScope
				? { ...baseSource, evaluations: evaluationScope }
				: baseSource,
		[baseSource, evaluationScope],
	);
	const baseKey = useMemo(
		() => (baseSource ? projectionKeyOf(baseSource) : "pending"),
		[baseSource],
	);
	const evalKey = useMemo(
		() => projectionEvaluationKey(evaluationScope ?? undefined),
		[evaluationScope],
	);
	// The range request carries only the financial-independence evaluations
	// it is calculated for. The deterministic request keeps every evaluation.
	const rangeSource = useMemo(() => {
		if (!activeSource || rangeEvaluationIds === undefined) return activeSource;
		const allowed = new Set(rangeEvaluationIds);
		const evaluations = { ...activeSource.evaluations };
		// Clear every non-financial-independence table; derive the keys.
		for (const table of Object.keys(evaluations) as Array<
			keyof typeof evaluations
		>) {
			if (table === "financialIndependence") continue;
			evaluations[table] = [] as never;
		}
		evaluations.financialIndependence = (
			evaluations.financialIndependence ?? []
		).filter((item) => allowed.has(item.instanceId));
		return { ...activeSource, evaluations };
	}, [activeSource, rangeEvaluationIds]);
	const rangeEvalKey = useMemo(
		() =>
			rangeEvaluationIds === undefined
				? evalKey
				: projectionEvaluationKey(rangeSource?.evaluations),
		[rangeEvaluationIds, evalKey, rangeSource],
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
	const deterministic = useQuery({
		queryKey: deterministicQueryKey(baseKey, years, rangeKey, evalKey),
		queryFn: ({ signal, queryKey }) => {
			const current = activeSource;
			if (!current) throw new Error(MISSING_MODEL_MESSAGE);
			const range = effectiveRange ?? resolveProjectionRange(current, years);
			return fetchDeterministicResult(current, years, range, signal)
				.then((result) => {
					dismissKey("projection");
					return result;
				})
				.catch((cause: unknown) => {
					notifyDeterministicError(queryKey, cause);
					throw cause;
				});
		},
		enabled: enabled && activeSource !== null,
		placeholderData: keepPreviousData,
		retry: false,
	});
	const sourcePending = enabled && rowSource.pending;
	const missingModel =
		enabled && !hasModel && !sourcePending && rowSource.error === null;
	const missingError = useMemo(() => new Error(MISSING_MODEL_MESSAGE), []);
	const lastProjectionRef = useRef<Projection | null>(null);
	const mapped = useMemo((): {
		projection: Projection | null;
		error: string | null;
	} => {
		if (
			deterministic.isPlaceholderData &&
			// oxlint-disable-next-line react/refs
			lastProjectionRef.current
		)
			return {
				projection:
					// oxlint-disable-next-line react/refs
					placeholderProjection(lastProjectionRef.current),
				error: null,
			};
		const raw = deterministic.data ?? null;
		if (!raw || !activeSource) return { projection: null, error: null };
		const horizonYears = projectionRequest(activeSource, years).settings
			.horizonYears;
		try {
			return {
				projection: projectionResultToLocal(raw, activeSource, horizonYears),
				error: null,
			};
		} catch (cause) {
			return {
				projection: null,
				error:
					cause instanceof Error && cause.message
						? cause.message
						: "The projection could not be mapped for display.",
			};
		}
	}, [
		activeSource,
		deterministic.data,
		deterministic.isPlaceholderData,
		years,
	]);
	useEffect(() => {
		// oxlint-disable-next-line react/refs
		if (!deterministic.isPlaceholderData && mapped.projection)
			// oxlint-disable-next-line react/refs
			lastProjectionRef.current = mapped.projection;
	}, [deterministic.isPlaceholderData, mapped]);
	const sourceError = rowSource.error;
	const base: Projection | Error | null = missingModel
		? missingError
		: sourceError
			? new Error(sourceError)
			: (mapped.projection ?? null);
	const mappingErrorMessage = mapped.error;
	const baseError =
		missingModel || sourceError
			? missingModel
				? MISSING_MODEL_MESSAGE
				: sourceError
			: deterministic.error === null && !mappingErrorMessage
				? null
				: (deterministic.error?.message ??
					mappingErrorMessage ??
					"The projection request failed. Retry the connection.");
	const loading = sourcePending || deterministic.isFetching;
	const runCount = randomRunCount();
	const seed = 42;
	// When pinned range evaluation ids are provided, an empty set starts no range.
	const rangeEnabled =
		enabled &&
		ranges &&
		activeSource !== null &&
		(rangeEvaluationIds === undefined || rangeEvaluationIds.length > 0);
	const rangeQueryKey = rangeEnabled
		? stochasticQueryKey(baseKey, years, runCount, seed, 0, rangeEvalKey)
		: ["stochastic-projection-disabled"];
	const rangeRequest: StochasticProjectionRequest | null =
		rangeEnabled && activeSource && rangeSource
			? {
					...projectionRequest(rangeSource, years),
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
			: missingModel ||
				  sourceError !== null ||
				  deterministic.isError ||
				  mappingErrorMessage !== null
				? ("error" as const)
				: sourcePending || deterministic.isPending
					? ("pending" as const)
					: ("success" as const),
		isPlaceholderData: deterministic.isPlaceholderData,
		range: rangeQuery.data?.range ?? null,
		progress: rangeQuery.data?.progress ?? 0,
		rangeError: rangeQuery.error?.message ?? null,
		baseError,
		retryRange: () => {
			if (rangeEnabled) void rangeQuery.refetch();
		},
		retryProjection: () => {
			void deterministic.refetch();
		},
		loading,
		abort: () => {
			void serverQueryClient().cancelQueries({
				queryKey: rangeQueryKey,
				exact: true,
			});
		},
	};
}
