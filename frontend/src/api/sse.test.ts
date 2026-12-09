import { describe, expect, it, vi } from "vitest";
import { parseSSE, SSEParseError, SSEParser } from "./sse.ts";

const progress = {
	completedRuns: 2,
	totalRuns: 4,
	fraction: 0.5,
} as const;
/** Wire result with unread tables and bands the narrowed parser ignores. */
const wireResult = {
	config: { runCount: 4, seed: 7 },
	bands: [{ date: "2026-02-01", isHistorical: false, netWorth: { p10: 1 } }],
	milestones: { finalNetWorthPercentiles: { p10: 1 } },
	evaluations: {
		financialIndependence: [
			{
				instanceId: "fi",
				status: "satisfied",
				deterministic: {
					rows: [],
					runOutcomes: [],
					milestones: {
						firstCoverageDate: null,
						firstSelfSustainingDate: null,
					},
				},
				probabilistic: {
					fiCycleSuccessProbability: 0.9,
					selfSustainingDate: "2031-06-30",
					selfSustainingProbability: 0.8,
				},
				diagnostics: null,
			},
		],
		netWorthThreshold: [],
		accountBalance: [],
		transactionFulfillment: [],
		cycleFulfillment: [],
	},
} as const;
/** The narrowed result the consumer receives. */
const narrowed = {
	config: { runCount: 4 },
	evaluations: {
		financialIndependence: [
			{
				...wireResult.evaluations.financialIndependence[0],
				diagnostics: [],
			},
		],
	},
};

describe("incremental POST-SSE parser", () => {
	it("handles split blocks, retry hints, comments, and typed callbacks", () => {
		const callbacks = {
			onRetry: vi.fn(),
			onComment: vi.fn(),
			onProgress: vi.fn(),
			onPartial: vi.fn(),
			onResult: vi.fn(),
			onError: vi.fn(),
		};
		const parser = new SSEParser(callbacks);
		const first = new TextEncoder().encode(
			': heartbeat\n\nretry: 3000\n\nevent: progress\ndata: {"progress":',
		);
		const second = new TextEncoder().encode(`${JSON.stringify(progress)}}\n\n`);
		const third = new TextEncoder().encode(
			`event: partial\r\ndata: ${JSON.stringify({ progress, partial: wireResult })}\r\n\r\n`,
		);
		const fourth = new TextEncoder().encode(
			`event: result\ndata: ${JSON.stringify({ result: wireResult })}\n\nevent: error\ndata: {"error":"failed"}\n`,
		);

		expect(parser.feed(first)).toHaveLength(0);
		expect(parser.feed(second)).toHaveLength(1);
		expect(parser.feed(third)).toHaveLength(1);
		expect(parser.feed(fourth)).toHaveLength(1);
		expect(parser.finish()).toHaveLength(1);

		expect(callbacks.onRetry).toHaveBeenCalledWith(3000);
		expect(callbacks.onComment).toHaveBeenCalledWith("heartbeat");
		expect(callbacks.onProgress).toHaveBeenCalledWith({
			progress: { fraction: 0.5 },
		});
		expect(callbacks.onPartial).toHaveBeenCalledWith({
			progress: { fraction: 0.5 },
			partial: narrowed,
		});
		expect(callbacks.onResult).toHaveBeenCalledWith({ result: narrowed });
		expect(callbacks.onError).toHaveBeenCalledWith({ error: "failed" });
	});

	it("parses a complete transport-independent SSE string", async () => {
		const onResult = vi.fn();
		const error = await parseSSE(
			`event: result\ndata: ${JSON.stringify({ result: wireResult })}\n\n`,
			{ onResult },
		);
		expect(error).toBeNull();
		expect(onResult).toHaveBeenCalledWith({ result: narrowed });
	});

	it("still delivers the FI result when unread bands and tables are malformed", async () => {
		const onResult = vi.fn();
		const malformed = {
			...wireResult,
			config: { runCount: 4, seed: "not-a-seed" },
			bands: "invalid",
			milestones: 42,
			evaluations: {
				financialIndependence: wireResult.evaluations.financialIndependence,
				netWorthThreshold: "invalid",
			},
		};
		const error = await parseSSE(
			`event: result\ndata: ${JSON.stringify({ result: malformed })}\n\n`,
			{ onResult },
		);
		expect(error).toBeNull();
		expect(onResult).toHaveBeenCalledWith({ result: narrowed });
	});

	it.each([
		["progress", { progress: { completedRuns: 2, totalRuns: 4 } }],
		["progress", { progress: { ...progress, fraction: "0.5" } }],
		["result", { unrelated: true }],
		[
			"result",
			{
				result: {
					config: { runCount: 0 },
					evaluations: { financialIndependence: [] },
				},
			},
		],
		["result", { result: { config: { runCount: 4 }, evaluations: {} } }],
		["error", { error: 42 }],
	] as const)(
		"rejects a malformed %s payload before typed callbacks",
		async (eventName, data) => {
			const callbacks = {
				onProgress: vi.fn(),
				onPartial: vi.fn(),
				onResult: vi.fn(),
				onError: vi.fn(),
				onParseError: vi.fn(),
			};
			const error = await parseSSE(
				`event: ${eventName}\ndata: ${JSON.stringify(data)}\n\n`,
				callbacks,
			);
			expect(error).toBeInstanceOf(SSEParseError);
			expect(callbacks.onParseError).toHaveBeenCalledOnce();
			expect(callbacks.onProgress).not.toHaveBeenCalled();
			expect(callbacks.onPartial).not.toHaveBeenCalled();
			expect(callbacks.onResult).not.toHaveBeenCalled();
			expect(callbacks.onError).not.toHaveBeenCalled();
		},
	);

	it("keeps unknown events available to the raw event callback", async () => {
		const onEvent = vi.fn();
		const error = await parseSSE('event: custom\ndata: {"anything":true}\n\n', {
			onEvent,
		});
		expect(error).toBeNull();
		expect(onEvent).toHaveBeenCalledWith(
			expect.objectContaining({ event: "custom", data: { anything: true } }),
		);
	});

	it("returns a parse error for malformed event JSON", async () => {
		const error = await parseSSE("event: result\ndata: {not-json}\n\n");
		expect(error).toBeInstanceOf(Error);
	});
});
