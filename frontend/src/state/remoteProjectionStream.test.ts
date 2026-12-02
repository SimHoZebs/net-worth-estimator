// @vitest-environment jsdom
import { act, waitFor } from "@testing-library/react";
import {
	acceptUserScope,
	canonicalApiBaseUrl,
	getUserScope,
	suspendUserScope,
} from "../auth/resourceScope.ts";
import { describe, expect, it, beforeEach, afterEach, vi } from "vitest";
import { modelFixture } from "../mocks/waypointServer.ts";
import { setServerModelFixture } from "../mocks/workspace.ts";
import { todayIso } from "../domain/format.ts";
import { horizonDate } from "../domain/result.ts";
import {
	renderHook,
	renderHookWith,
	setupRemoteHarness,
	teardownRemoteHarness,
	type ToastRecord,
} from "../mocks/remoteHooksHarness.tsx";
import {
	projectionResultFixture,
	scenarioStreamClient,
	stochasticResultFixture,
	stubProjectionFetch,
	sseEvent,
} from "../mocks/remoteProjection.ts";
import { independenceConfig } from "../mocks/financialIndependence.ts";
import {
	clearResourceQueryCache,
	serverQueryClient,
} from "../state/serverQuery.ts";
import { userResourceKey } from "./workspaceResources.ts";
import {
	resolveProjectionRange,
	useRemoteProjection,
} from "../state/useRemoteProjection.ts";
import { normalizedEvaluations } from "../state/projectionSource.ts";
let published: ToastRecord[] = [];
let closed: (string | undefined)[] = [];

beforeEach(() => {
	const spy = setupRemoteHarness();
	published = spy.published;
	closed = spy.closed;
});

afterEach(teardownRemoteHarness);

const seedProjectionRows = (model = modelFixture()) =>
	setServerModelFixture(undefined, { model, revision: "projection-rows" });

const projection = (
	options: Partial<Parameters<typeof useRemoteProjection>[0]> = {},
) =>
	useRemoteProjection({
		years: 2,
		ranges: true,
		...options,
	});
const renderProjection = (
	options: Partial<Parameters<typeof useRemoteProjection>[0]> = {},
) => {
	seedProjectionRows();
	return renderHook(() => projection(options));
};

describe("remote projection stream", () => {
	it("calls deterministic and POST-SSE projections and maps partial then result events", async () => {
		const stochastic = stochasticResultFixture();
		const progress = {
			completedRuns: 2,
			totalRuns: 4,
			fraction: 0.5,
		};
		const stream = [
			sseEvent("progress", { progress }),
			sseEvent("partial", { progress, partial: stochastic }),
			sseEvent("result", { result: stochastic }),
		].join("");
		const { deterministicBody, stochasticBody } = stubProjectionFetch({
			stream,
		});
		const rendered = renderProjection();
		await rendered.settle();

		expect(rendered.result().base).toMatchObject({ inflows: 100 });
		expect(rendered.result().range).toEqual({ financialIndependence: {} });
		expect(rendered.result().progress).toBe(1);
		expect(rendered.result().rangeError).toBeNull();
		expect(deterministicBody()).toMatchObject({
			settings: expect.objectContaining({
				horizonYears: 2,
				fallbackProjectionStartDate: todayIso(),
			}),
		});
		expect(deterministicBody()).not.toHaveProperty("model");
		expect(stochasticBody()).toMatchObject({
			config: { runCount: 400, seed: 42 },
		});
		rendered.unmount();
		vi.unstubAllGlobals();
	});

	it("sends the horizon end as the default range", async () => {
		const stream = sseEvent("result", { result: stochasticResultFixture() });
		const { deterministicBody, stochasticBody } = stubProjectionFetch({
			stream,
		});
		const rendered = renderProjection();
		await rendered.settle();
		expect(deterministicBody()).toMatchObject({
			range: { endDate: horizonDate({ start: todayIso(), years: 2 }) },
		});
		expect(stochasticBody()).not.toHaveProperty("range");
		rendered.unmount();
		vi.unstubAllGlobals();
	});

	it("sends only the selected financial-independence evaluations in the range request", async () => {
		const base = modelFixture();
		setServerModelFixture(undefined, {
			model: {
				...base,
				evaluations: {
					...base.evaluations,
					financialIndependence: [independenceConfig()],
				},
			},
			revision: "projection-rows",
		});
		const { deterministicBody, stochasticBody } = stubProjectionFetch({
			stream: sseEvent("result", { result: stochasticResultFixture() }),
		});
		const rendered = renderHook(() =>
			useRemoteProjection({
				years: 2,
				ranges: true,
				rangeEvaluationIds: ["financial-independence"],
			}),
		);
		await rendered.settle();
		expect(stochasticBody()).toMatchObject({
			settings: {
				evaluations: {
					financialIndependence: [{ instanceId: "financial-independence" }],
					netWorthThreshold: [],
					accountBalance: [],
					transactionFulfillment: [],
				},
			},
		});
		// The deterministic request keeps every evaluation.
		expect(deterministicBody()).toMatchObject({
			settings: {
				evaluations: {
					financialIndependence: [{ instanceId: "financial-independence" }],
					netWorthThreshold: [{ instanceId: "target" }],
				},
			},
		});
		rendered.unmount();
		vi.unstubAllGlobals();
	});

	it("refetches the deterministic projection exactly once per saved-row revision", async () => {
		seedProjectionRows();
		const { seen } = stubProjectionFetch({
			stream: sseEvent("result", { result: stochasticResultFixture() }),
		});
		const deterministicCalls = () =>
			seen.filter((call) => call.url.endsWith("/v1/projections/deterministic"))
				.length;
		const rendered = renderHook(() =>
			useRemoteProjection({ years: 2, ranges: false }),
		);
		await rendered.settle();
		expect(deterministicCalls()).toBe(1);

		// An unrelated rerender with identical rows starts no new calculation.
		await act(async () => {
			rendered.rerender();
		});
		await rendered.settle();
		expect(deterministicCalls()).toBe(1);

		// One saved-row edit surfaces as exactly one deterministic fetch.
		const transactionsKey = [...userResourceKey("transactions"), ""] as const;
		const cached = serverQueryClient().getQueryData(transactionsKey) as {
			transactions: unknown[];
			revision: string | null;
		};
		await act(async () => {
			serverQueryClient().setQueryData(transactionsKey, {
				...cached,
				revision: "projection-rows-2",
			});
		});
		await waitFor(() => expect(deterministicCalls()).toBe(2));

		// Touching a row the projection never reads starts no new calculation.
		await act(async () => {
			serverQueryClient().setQueryData(userResourceKey("presets"), {
				presets: [],
			});
		});
		await rendered.settle();
		expect(deterministicCalls()).toBe(2);

		// A row without a revision still identifies the model by content:
		// losing the revision changes the key exactly once.
		await act(async () => {
			serverQueryClient().setQueryData(transactionsKey, {
				...cached,
				revision: null,
			});
		});
		await waitFor(() => expect(deterministicCalls()).toBe(3));
		rendered.unmount();
		vi.unstubAllGlobals();
	});

	it("keeps a malformed explicit start date as an empty request range", () => {
		expect(
			resolveProjectionRange(
				{
					startDate: "not-a-date",
					evaluations: normalizedEvaluations(undefined),
					checkpoints: [],
					schedules: [],
					transactions: [],
				},
				2,
			),
		).toEqual({});
	});

	it("passes an explicit date range through to the deterministic body", async () => {
		const { seen } = stubProjectionFetch();
		const narrowed = { startDate: "2026-01-31", endDate: "2026-06-30" };
		const one = renderProjection({ ranges: false, dateRange: narrowed });
		const two = renderProjection({ ranges: false });
		await one.settle();
		await two.settle();
		const bodies = seen
			.filter((call) => call.url.endsWith("/v1/projections/deterministic"))
			.map((call) => JSON.parse(String(call.init?.body ?? "{}")));
		expect(bodies).toContainEqual(expect.objectContaining({ range: narrowed }));
		expect(bodies).toContainEqual(
			expect.objectContaining({
				range: { endDate: horizonDate({ start: todayIso(), years: 2 }) },
			}),
		);
		one.unmount();
		two.unmount();
		vi.unstubAllGlobals();
	});

	it.each([0, 1] as const)(
		"shares progress and survives consumer %i leaving without a retry",
		async (leaving) => {
			const { client, stream } = scenarioStreamClient();
			const consumers = [renderProjection(), renderProjection()] as const;
			await consumers[0].settle();
			expect(client.projectStochastic).toHaveBeenCalledTimes(1);
			await act(async () => {
				stream().send("progress", {
					progress: { completedRuns: 100, totalRuns: 400, fraction: 0.25 },
				});
			});
			await waitFor(() => {
				for (const consumer of consumers)
					expect(consumer.result().progress).toBe(0.25);
			});
			await act(async () => {
				stream().send("partial", {
					progress: { completedRuns: 200, totalRuns: 400, fraction: 0.5 },
					partial: stochasticResultFixture(),
				});
			});
			await waitFor(() => {
				for (const consumer of consumers)
					expect(consumer.result().range).toBeNull();
			});
			const late = renderProjection();
			expect(late.result().progress).toBe(0.5);
			// Partials move the progress bar only: the query resolves with
			// the final range alone.
			expect(late.result().range).toBeNull();
			consumers[leaving].unmount();
			late.unmount();
			expect(stream().signal.aborted).toBe(false);
			await act(async () => {
				stream().send("result", { result: stochasticResultFixture() });
				stream().close();
			});
			const remaining = consumers[leaving === 0 ? 1 : 0];
			await waitFor(() => expect(remaining.result().progress).toBe(1));
			expect(remaining.result().rangeError).toBeNull();
			expect(client.projectStochastic).toHaveBeenCalledTimes(1);
			remaining.unmount();
			const remounted = renderProjection();
			await remounted.settle();
			expect(remounted.result().progress).toBe(1);
			expect(client.projectStochastic).toHaveBeenCalledTimes(1);
			remounted.unmount();
		},
	);

	it("cancels the last subscriber and never reuses an unfinished snapshot", async () => {
		const { client, stream } = scenarioStreamClient();
		const first = renderProjection();
		await first.settle();
		await act(async () => {
			stream().send("partial", {
				progress: { completedRuns: 200, totalRuns: 400, fraction: 0.5 },
				partial: stochasticResultFixture(),
			});
		});
		await waitFor(() => expect(first.result().progress).toBe(0.5));
		first.unmount();
		expect(stream().signal.aborted).toBe(true);
		const second = renderProjection();
		await second.settle();
		expect(client.projectStochastic).toHaveBeenCalledTimes(2);
		expect(second.result().progress).toBe(0);
		expect(second.result().range).toBeNull();
		expect(published).toHaveLength(0);
		second.unmount();
	});

	it("cancels explicitly without exposing a framework error or retry notice", async () => {
		const { client, stream } = scenarioStreamClient();
		const rendered = renderProjection();
		await rendered.settle();
		await act(async () => {
			stream().send("partial", {
				progress: { completedRuns: 200, totalRuns: 400, fraction: 0.5 },
				partial: stochasticResultFixture(),
			});
		});
		await waitFor(() => expect(rendered.result().progress).toBe(0.5));
		await act(async () => rendered.result().abort());
		expect(stream().signal.aborted).toBe(true);
		expect(rendered.result().rangeError).toBeNull();
		expect(published).toHaveLength(0);
		expect(client.projectStochastic).toHaveBeenCalledTimes(1);
		rendered.unmount();
	});

	it("lets Query restart a canceled stream under Strict Mode", async () => {
		const { stream } = scenarioStreamClient();
		seedProjectionRows();
		const rendered = renderHookWith(() => projection(), { strictMode: true });
		await rendered.settle();
		expect(stream().signal.aborted).toBe(true);
		const active = stream(-1);
		expect(active.signal.aborted).toBe(false);
		await act(async () => {
			active.send("result", { result: stochasticResultFixture() });
			active.close();
		});
		await waitFor(() => expect(rendered.result().progress).toBe(1));
		expect(rendered.result().rangeError).toBeNull();
		expect(published).toHaveLength(0);
		rendered.unmount();
	});

	it("detaches disabled consumers and cancels when none remain", async () => {
		const { stream } = scenarioStreamClient();
		const options = { ranges: true };
		const first = renderProjection(options);
		const second = renderProjection(options);
		await first.settle();
		options.ranges = false;
		first.rerender();
		expect(stream().signal.aborted).toBe(false);
		second.rerender();
		expect(stream().signal.aborted).toBe(true);
		expect(first.result().range).toBeNull();
		expect(first.result().progress).toBe(0);
		first.unmount();
		second.unmount();
	});

	it.each(["button", "notice"])(
		"shares stream errors and retries through the %s",
		async (retryFrom) => {
			const { client, stream } = scenarioStreamClient();
			const first = renderProjection();
			const second = renderProjection();
			await first.settle();
			await act(async () => {
				stream().send("partial", {
					progress: { completedRuns: 200, totalRuns: 400, fraction: 0.5 },
					partial: stochasticResultFixture(),
				});
				stream().send("error", { error: "range failed" });
				stream().close();
			});
			await waitFor(() => {
				expect(first.result().rangeError).toBe("range failed");
				expect(second.result().rangeError).toBe("range failed");
			});
			expect(client.projectStochastic).toHaveBeenCalledTimes(1);
			await act(async () => {
				if (retryFrom === "button") second.result().retryRange();
				else {
					const options = published.find(
						(entry) => entry.id === "projection-range",
					);
					const retry = options?.actionProps?.onClick as
						| (() => void)
						| undefined;
					if (!retry) throw new Error("Expected a shared retry notice");
					retry();
				}
			});
			await waitFor(() =>
				expect(client.projectStochastic).toHaveBeenCalledTimes(2),
			);
			await waitFor(() => {
				expect(first.result().progress).toBe(0);
				expect(second.result().range).toBeNull();
				expect(second.result().rangeError).toBeNull();
			});
			await act(async () => {
				stream(1).send("result", { result: stochasticResultFixture() });
				stream(1).close();
			});
			await waitFor(() => {
				expect(first.result().progress).toBe(1);
				expect(second.result().progress).toBe(1);
			});
			expect(closed).toContain("projection-range");
			first.unmount();
			second.unmount();
		},
	);

	it("cancels shared work at session change and ignores late retired results", async () => {
		// Deliberately ignore abort in the transport to test the publication guard.
		const { client, stream } = scenarioStreamClient(false);
		const first = renderProjection();
		const second = renderProjection();
		await first.settle();
		await act(async () => {
			stream().send("partial", {
				progress: { completedRuns: 200, totalRuns: 400, fraction: 0.5 },
				partial: stochasticResultFixture(),
			});
		});
		await waitFor(() => expect(second.result().progress).toBe(0.5));
		await act(async () => {
			suspendUserScope();
			await clearResourceQueryCache();
			expect(stream().signal.aborted).toBe(true);
			first.unmount();
			second.unmount();
		});
		expect(stream().signal.aborted).toBe(true);
		await act(async () => {
			stream().send("result", { result: stochasticResultFixture() });
			stream().close();
		});
		expect(serverQueryClient().getQueryCache().getAll()).toHaveLength(0);
		expect(published).toHaveLength(0);
		expect(closed).toContain(undefined);
		acceptUserScope(
			{
				apiBaseUrl: canonicalApiBaseUrl(""),
				resource: {
					id: "users/other",
					permissions: ["user:read", "user:project"],
				},
				subject: "other",
			},
			suspendUserScope(),
		);
		const nextOwner = renderProjection();
		await nextOwner.settle();
		expect(client.projectStochastic).toHaveBeenCalledTimes(2);
		expect(nextOwner.result().range).toBeNull();
		nextOwner.unmount();
		stream(1).close();
	});

	it("preserves an SSE error event as the range error", async () => {
		stubProjectionFetch({
			stream: sseEvent("error", { error: "range failed" }),
		});
		const rendered = renderProjection({ years: 1 });
		await rendered.settle();
		expect(rendered.result().rangeError).not.toBeNull();
		expect(published).toHaveLength(1);
		expect(published[0]).toMatchObject({
			id: "projection-range",
			type: "error",
			description: "range failed",
		});
		expect(published[0]?.actionProps).toMatchObject({
			children: "Retry range calculation",
		});
		rendered.unmount();
		vi.unstubAllGlobals();
	});

	it("floats deterministic failures with a retry action", async () => {
		const { seen } = stubProjectionFetch({
			deterministic: new Error("no numbers today"),
		});
		const rendered = renderProjection({ years: 1, ranges: false });
		await rendered.settle();
		expect(rendered.result().base).toBeNull();
		await waitFor(() => expect(rendered.result().baseError).not.toBeNull());
		expect(published).toHaveLength(1);
		expect(published[0]).toMatchObject({
			id: "projection",
			type: "error",
			description: expect.any(String),
		});
		expect(published[0]?.actionProps).toMatchObject({
			children: "Retry calculation",
		});
		const calls = seen.filter((call) =>
			call.url.endsWith("/v1/projections/deterministic"),
		).length;
		(published[0]?.actionProps?.onClick as (() => void) | undefined)?.();
		await waitFor(() =>
			expect(
				seen.filter((call) =>
					call.url.endsWith("/v1/projections/deterministic"),
				).length,
			).toBeGreaterThan(calls),
		);
		rendered.unmount();
		vi.unstubAllGlobals();
	});

	it("keeps the previous result intact while an evaluation scope loads", async () => {
		let evaluations: ReturnType<typeof normalizedEvaluations> | undefined;
		let calls = 0;
		let releaseSecond!: () => void;
		const seen: unknown[] = [];
		vi.stubGlobal(
			"fetch",
			vi.fn(async (url: unknown, init?: RequestInit) => {
				if (!String(url).endsWith("/v1/projections/deterministic"))
					throw new Error(`Unexpected fetch: ${String(url)}`);
				seen.push(JSON.parse(String(init?.body ?? "{}")));
				calls += 1;
				if (calls === 2)
					await new Promise<void>((resolve) => {
						releaseSecond = resolve;
					});
				const headers = new Headers({ "content-type": "application/json" });
				const resource = getUserScope().resource?.id;
				if (resource) headers.set("Waypoint-Resource", resource);
				return new Response(
					JSON.stringify({ result: projectionResultFixture(), issues: [] }),
					{ headers },
				);
			}),
		);
		seedProjectionRows();
		const rendered = renderHook(() =>
			projection({ evaluations, ranges: false }),
		);
		await rendered.settle();
		const initial = rendered.result().base as {
			points: unknown[];
			evaluations: unknown[];
			otherEvaluations: unknown[];
		};
		evaluations = {
			...normalizedEvaluations(undefined),
			netWorthThreshold: [
				{
					instanceId: "extra",
					name: "Extra",
					enabled: true,
					config: { target: 1 },
				},
			],
		};
		await act(async () => rendered.rerender());
		await waitFor(() => expect(calls).toBe(2));
		const pending = rendered.result().base as {
			points: unknown[];
			evaluations: unknown[];
			otherEvaluations: unknown[];
		};
		expect(rendered.result().isPlaceholderData).toBe(true);
		expect(pending.points).toEqual(initial.points);
		expect(pending.evaluations).toEqual(initial.evaluations);
		expect(pending.otherEvaluations).toEqual(initial.otherEvaluations);
		expect(seen).toHaveLength(2);
		await act(async () => releaseSecond());
		await waitFor(() =>
			expect(rendered.result().isPlaceholderData).toBe(false),
		);
		expect(calls).toBe(2);
		rendered.unmount();
		vi.unstubAllGlobals();
	});

	it("reports a clear error instead of using example data without a model", async () => {
		setServerModelFixture(undefined, { hasModel: false });
		const rendered = renderHook(() => useRemoteProjection({ ranges: false }));
		await rendered.settle();
		expect(rendered.result().base).toBeInstanceOf(Error);
		rendered.unmount();
	});
});
