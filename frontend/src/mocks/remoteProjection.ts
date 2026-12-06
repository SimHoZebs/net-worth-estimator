import { vi } from "vitest";
import type {
	ApiRequestOptions,
	EvaluationResultEnvelope,
	FinancialModel,
	ProjectionResult,
	StochasticProjectionRequest,
	StochasticProjectionResult,
} from "../api/index.ts";
import { getUserScope } from "../auth/resourceScope.ts";
import { modelFixture } from "./waypointServer.ts";

/** Server-shaped deterministic result, distinct from the local Projection fixture. */
export function projectionResultFixture(): ProjectionResult {
	return {
		timeline: {
			rows: [
				{
					date: "2026-01-31",
					isHistorical: true,
					netWorth: 60,
					accountSnapshots: [
						{
							accountId: "cash",
							date: "2026-01-31",
							balance: 100,
							impacts: [],
						},
						{
							accountId: "loan",
							date: "2026-01-31",
							balance: -40,
							impacts: [],
						},
					],
					externalInflowAmount: 0,
					externalOutflowAmount: 0,
					internalTransferAmount: 0,
				},
				{
					date: "2026-02-01",
					isHistorical: false,
					netWorth: 160,
					accountSnapshots: [
						{
							accountId: "cash",
							date: "2026-02-01",
							balance: 200,
							impacts: [],
						},
						{
							accountId: "loan",
							date: "2026-02-01",
							balance: -40,
							impacts: [],
						},
					],
					externalInflowAmount: 100,
					externalOutflowAmount: 0,
					internalTransferAmount: 0,
				},
			],
		},
		accountSummaries: [
			{
				accountId: "cash",
				name: "Cash",
				color: null,
				enabled: true,
				startingBalance: 100,
				endingBalance: 200,
			},
			{
				accountId: "loan",
				name: "Loan",
				color: null,
				enabled: true,
				startingBalance: -40,
				endingBalance: -40,
			},
		],
		totals: {
			externalInflowAmount: 100,
			externalOutflowAmount: 0,
			internalTransferAmount: 0,
		},
		milestones: {
			latestHistoricalDate: "2026-01-31",
			projectionStartDate: "2026-01-31",
		},
		summary: { currentNetWorth: 60, finalNetWorth: 160 },
		evaluations: {
			financialIndependence: [],
			netWorthThreshold: [
				{
					instanceId: "target",
					name: "Reach target",
					status: "satisfied",
					deterministic: { reached: true, firstReachedDate: "2026-02-01" },
					probabilistic: null,
					diagnostics: [],
				},
			],
			accountBalance: [],
			transactionFulfillment: [],
			cycleFulfillment: [],
		},
		transactionEvents: [
			{
				date: "2026-02-01",
				sequence: 0,
				origin: { type: "transaction", transactionId: "salary" },
				requestedAmount: 100,
				realizedAmount: 100,
				accountDeltas: [{ accountId: "cash", delta: 100 }],
			},
		],
	};
}

/** Server-shaped stochastic result for range mapping and SSE streams. */
export function stochasticResultFixture(): StochasticProjectionResult {
	return {
		config: { runCount: 4, seed: 42 },
		bands: [
			{
				date: "2026-02-01",
				isHistorical: false,
				netWorth: { p10: 10, p25: 20, p50: 30, p75: 40, p90: 50 },
			},
		],
		milestones: {
			finalNetWorthPercentiles: { p10: 10, p25: 20, p50: 30, p75: 40, p90: 50 },
		},
		evaluations: {
			financialIndependence: [],
			netWorthThreshold: [
				{
					instanceId: "target",
					name: "Reach target",
					status: "satisfied",
					deterministic: { reached: true, firstReachedDate: "2026-02-01" },
					probabilistic: { probability: 0.75 },
					diagnostics: [],
				},
			],
			accountBalance: [],
			transactionFulfillment: [
				{
					instanceId: "all",
					name: "All transactions",
					status: "satisfied",
					deterministic: { transactionIds: null },
					probabilistic: { fullFulfillmentProbability: 0.6 },
					diagnostics: [],
				},
			],
			cycleFulfillment: [],
		},
	};
}

/** One evaluation table replaced on the saved model fixture. */
export function modelWithEvaluations(
	table: string,
	rows: unknown[],
): FinancialModel {
	const model = modelFixture();
	return {
		...model,
		evaluations: { ...model.evaluations, [table]: rows },
	} as FinancialModel;
}

/** One evaluation table replaced on the server result fixture. */
export function resultWithEvaluations(
	table: string,
	rows: EvaluationResultEnvelope[],
): ProjectionResult {
	const result = projectionResultFixture();
	return {
		...result,
		evaluations: { ...result.evaluations, [table]: rows },
	} as ProjectionResult;
}

/** Encode one SSE event in the wire format the projection client parses. */
export function sseEvent(event: string, data: unknown): string {
	return `event: ${event}\ndata: ${JSON.stringify(data)}\n\n`;
}

/** Fetch fake for the two projection endpoints, recording request bodies. */
export function stubProjectionFetch({
	deterministic = projectionResultFixture(),
	stream = null,
	onDeterministic,
}: {
	deterministic?: ProjectionResult | Error;
	stream?: string | null;
	onDeterministic?: () => void;
} = {}) {
	const seen: { url: string; init?: RequestInit }[] = [];
	vi.stubGlobal(
		"fetch",
		vi.fn(async (url: unknown, init?: RequestInit) => {
			seen.push({ url: String(url), init });
			const headers = new Headers();
			const resource = getUserScope().resource?.id;
			if (resource) headers.set("Waypoint-Resource", resource);
			if (String(url).endsWith("/v1/projections/deterministic")) {
				onDeterministic?.();
				if (deterministic instanceof Error) throw deterministic;
				headers.set("content-type", "application/json");
				return new Response(
					JSON.stringify({ result: deterministic, issues: [] }),
					{
						headers,
					},
				);
			}
			if (stream !== null) {
				headers.set("content-type", "text/event-stream");
				return new Response(stream, { status: 200, headers });
			}
			throw new Error(`Unexpected fetch: ${String(url)}`);
		}),
	);
	const bodyFor = (suffix: string) =>
		JSON.parse(
			String(
				seen.find((call) => call.url.endsWith(suffix))?.init?.body ?? "{}",
			),
		) as Record<string, unknown>;
	const deterministicBody = () => bodyFor("/v1/projections/deterministic");
	const stochasticBody = () => bodyFor("/v1/projections/stochastic");
	return { seen, bodyFor, deterministicBody, stochasticBody };
}

/** Live SSE stream harness: each query gets its own abortable controller. */
export function scenarioStreamClient(cancelBody = true) {
	const streams: {
		signal: AbortSignal;
		send: (event: string, data: unknown) => void;
		close: () => void;
	}[] = [];
	const deterministicCalls: unknown[] = [];
	const stochasticCalls: unknown[] = [];
	const client = {
		projectDeterministic: vi.fn(async () => ({
			result: projectionResultFixture(),
			issues: [],
		})),
		projectStochastic: vi.fn(
			async (
				_request: StochasticProjectionRequest,
				options?: ApiRequestOptions,
			) => {
				const signal = options?.signal;
				if (!signal) throw new Error("Expected a query-owned signal");
				const body = new ReadableStream<Uint8Array>({
					start(controller) {
						streams.push({
							signal,
							send: (event, data) => {
								try {
									controller.enqueue(
										new TextEncoder().encode(sseEvent(event, data)),
									);
								} catch {
									// Late sends after retire/cancel are ignored.
								}
							},
							close: () => {
								try {
									controller.close();
								} catch {
									// Already closed by cancel.
								}
							},
						});
						if (cancelBody)
							signal.addEventListener(
								"abort",
								() => controller.error(signal.reason),
								{ once: true },
							);
					},
				});
				const headers = new Headers({
					"content-type": "text/event-stream",
				});
				const resource = getUserScope().resource?.id;
				if (resource) headers.set("Waypoint-Resource", resource);
				return new Response(body, { headers });
			},
		),
	};
	const fetcher = vi.fn(async (url: unknown, init?: RequestInit) => {
		const path = String(url);
		const signal = init?.signal;
		const headers = new Headers();
		const resource = getUserScope().resource?.id;
		if (resource) headers.set("Waypoint-Resource", resource);
		if (path.endsWith("/v1/projections/deterministic")) {
			const body = init?.body ? JSON.parse(String(init.body)) : {};
			deterministicCalls.push(body);
			const result = await (
				client.projectDeterministic as (...args: unknown[]) => Promise<unknown>
			)(body, { signal: signal ?? undefined });
			if (result instanceof Error) throw result;
			headers.set("content-type", "application/json");
			return new Response(JSON.stringify(result), { headers });
		}
		if (path.endsWith("/v1/projections/stochastic")) {
			const body = init?.body ? JSON.parse(String(init.body)) : {};
			stochasticCalls.push(body);
			const response = (await (
				client.projectStochastic as (...args: unknown[]) => Promise<unknown>
			)(body, {
				signal: signal ?? undefined,
			})) as Response;
			if (response instanceof Error) throw response;
			return response;
		}
		throw new Error(`Unexpected projection fetch: ${path}`);
	});
	vi.stubGlobal("fetch", fetcher);
	const stream = (index = 0) => {
		const selected = streams.at(index);
		if (!selected) throw new Error("Expected an active scenario stream");
		return selected;
	};
	return { client, stream, fetcher, deterministicCalls, stochasticCalls };
}
