import { useQuery } from "@tanstack/react-query";
import { useMemo } from "react";
import { toGeneratedProjectionRequestBody } from "../api/contracts.ts";
import { buildFlowGraph } from "../api/generated/endpoints.ts";
import type { FlowsOutputBody } from "../api/generated/model/index.ts";
import type { FlowGraph } from "../api/flows.ts";
import { readFlowGraph } from "../api/flows.ts";
import { isIsoDate, todayIso } from "../domain/format.ts";
import type { FlowWindow } from "../domain/flowWindow.ts";
import { horizonDate } from "../domain/result.ts";
import { serverQueryClient } from "./serverQuery.ts";
import { normalizedEvaluations } from "./projectionSource.ts";
import { useScopedRows } from "./useScopedRows.ts";

/** Horizon years covering the window end from the projection start. The
 * range selects response dates; the horizon must still reach the window
 * end or its events never simulate. */
export function flowHorizonYears(start: string, end: string): number {
	if (!isIsoDate(start) || !isIsoDate(end) || end <= start) return 1;
	const startYear = Number(start.slice(0, 4));
	const endYear = Number(end.slice(0, 4));
	let years = Math.max(1, endYear - startYear);
	while (horizonDate({ start, years }) < end) years += 1;
	while (years > 1 && horizonDate({ start, years: years - 1 }) >= end)
		years -= 1;
	return years;
}

function flowGraphQueryKey(
	scopeKey: string,
	modelKey: string,
	window: FlowWindow,
): readonly unknown[] {
	return ["flow-graph", scopeKey, modelKey, window.startDate, window.endDate];
}

/** Turn the generated flow response into the UI graph. Errors and issues
 * are surfaced before the payload guard so a malformed graph cannot render
 * a blank diagram without an explanation. */
export function readFlowGraphResponse(body: FlowsOutputBody): FlowGraph {
	if (body.error) throw new Error(body.error);
	const errors = (body.issues ?? []).filter(
		(issue) => issue.severity === "error",
	);
	if (errors.length)
		throw new Error(errors.map((issue) => issue.message).join(" "));
	if (!body.graph)
		throw new Error(
			"The server returned no money-flow graph. Retry the request.",
		);
	try {
		return readFlowGraph(body.graph);
	} catch (cause) {
		throw new Error(
			`The server returned an invalid money-flow graph. ${cause instanceof Error ? cause.message : "Retry the request."}`,
		);
	}
}

const FLOW_ROWS = [
	"balances",
	"checkpoints",
	"schedules",
	"transactions",
	"evaluations",
] as const;
const FLOW_FINGERPRINT = { includeEvaluations: true } as const;

/** Time-bounded money-flow graph for the saved model. Date-filter changes
 * move the query key and refetch; the account focus stays client-side so
 * totals keep describing the whole window. Draft keystrokes never issue
 * backend queries: callers pass committed window state. */
export function useFlowGraph(window: FlowWindow | null) {
	const scoped = useScopedRows(FLOW_ROWS, {
		fingerprintOptions: FLOW_FINGERPRINT,
	});
	const { scope } = scoped;
	const rowsReady =
		scoped.active &&
		scoped.rows.balances !== undefined &&
		scoped.rows.checkpoints !== undefined &&
		scoped.rows.schedules !== undefined &&
		scoped.rows.transactions !== undefined &&
		scoped.rows.evaluations !== undefined;
	const baseKey = useMemo(
		() => (rowsReady ? scoped.fingerprint : "pending"),
		[rowsReady, scoped.fingerprint],
	);
	const startDate = window?.startDate;
	const endDate = window?.endDate;
	return useQuery<FlowGraph, Error>(
		{
			queryKey: flowGraphQueryKey(scope.key, baseKey, {
				startDate: startDate ?? "",
				endDate: endDate ?? "",
			}),
			enabled:
				rowsReady &&
				startDate !== undefined &&
				endDate !== undefined &&
				startDate !== "" &&
				endDate !== "" &&
				startDate <= endDate,
			queryFn: async ({ signal }) => {
				if (!rowsReady)
					throw new Error(
						"No server financial model is available for money flows. Load or replace a model before calculating.",
					);
				const start = todayIso();
				const response = await buildFlowGraph(
					toGeneratedProjectionRequestBody({
						settings: {
							fallbackProjectionStartDate: start,
							horizonYears: flowHorizonYears(start, endDate!),
							evaluations: normalizedEvaluations(
								scoped.rows.evaluations!.evaluations,
							),
						},
						range: { startDate, endDate },
					}),
					{ signal },
				);
				return readFlowGraphResponse(response.data);
			},
			staleTime: 30_000,
			retry: false,
		},
		serverQueryClient(),
	);
}
