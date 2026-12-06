import { finite, isRecord, stringValue } from "../domain/guards.ts";
import { projectStochastic } from "./generated/endpoints.ts";
import type { StochasticRequest } from "./generated/model/stochasticRequest.ts";
import { normalizeFinancialIndependenceEnvelope } from "./contracts.ts";
import type {
	ErrorSSEData,
	PartialSSEData,
	ProgressSSEData,
	ResultSSEData,
	StochasticProgress,
	StochasticProjectionResult,
} from "./contracts.ts";

export interface ParsedSSEEvent {
	id?: string;
	event: string;
	data: unknown;
	rawData: string;
}

export interface SSEParserCallbacks {
	onRetry?: (retryMilliseconds: number) => void;
	onComment?: (comment: string) => void;
	onProgress?: (data: ProgressSSEData) => void;
	onPartial?: (data: PartialSSEData) => void;
	onResult?: (data: ResultSSEData) => void;
	onError?: (data: ErrorSSEData) => void;
	onEvent?: (event: ParsedSSEEvent) => void;
	onParseError?: (error: SSEParseError) => void;
}

export class SSEParseError extends Error {
	constructor(cause: unknown) {
		super("The server sent an invalid server-sent event payload.", { cause });
		this.name = "SSEParseError";
	}
}

export class SSETransportError extends Error {
	constructor(cause: unknown) {
		super(
			"The server-sent event stream could not be read. Check the connection and retry.",
			{ cause },
		);
		this.name = "SSETransportError";
	}
}

type StreamSource =
	| ReadableStream<Uint8Array>
	| AsyncIterable<Uint8Array | string>;
export type SSEInput = Response | StreamSource | string;

function isNonNegativeInteger(value: unknown): value is number {
	return typeof value === "number" && Number.isSafeInteger(value) && value >= 0;
}

/** Only the fraction is consumed from progress events. */
function readStochasticProgress(value: unknown): StochasticProgress | null {
	if (!isRecord(value)) return null;
	const fraction = finite(value.fraction);
	if (fraction === null || fraction < 0 || fraction > 1) return null;
	return { fraction };
}

/**
 * Narrow result parsing: the range consumer reads only `config.runCount`
 * and the financial independence envelopes. Bands, milestones, seed and
 * other evaluation tables are ignored, so an unexpected shape there can
 * never reject a result the UI needs.
 */
function readStochasticProjectionResult(
	value: unknown,
): StochasticProjectionResult | null {
	if (!isRecord(value) || !isRecord(value.config)) return null;
	const runCount = isNonNegativeInteger(value.config.runCount)
		? value.config.runCount
		: null;
	if (runCount === null || runCount <= 0) return null;
	if (!isRecord(value.evaluations)) return null;
	const tables = value.evaluations;
	if (!Object.hasOwn(tables, "financialIndependence")) return null;
	const rows = tables.financialIndependence;
	if (rows !== null && !Array.isArray(rows)) return null;
	try {
		return {
			config: { runCount },
			evaluations: {
				financialIndependence: (rows ?? []).map(
					normalizeFinancialIndependenceEnvelope,
				),
			},
		};
	} catch {
		return null;
	}
}

function readProgressSSEData(value: unknown): ProgressSSEData | null {
	if (!isRecord(value)) return null;
	const progress = readStochasticProgress(value.progress);
	return progress ? { progress } : null;
}

function readPartialSSEData(value: unknown): PartialSSEData | null {
	if (!isRecord(value)) return null;
	const progress = readStochasticProgress(value.progress);
	const partial = readStochasticProjectionResult(value.partial);
	return progress && partial ? { progress, partial } : null;
}

function readResultSSEData(value: unknown): ResultSSEData | null {
	if (!isRecord(value)) return null;
	const result = readStochasticProjectionResult(value.result);
	return result ? { result } : null;
}

function isErrorSSEData(value: unknown): value is ErrorSSEData {
	return isRecord(value) && stringValue(value.error) !== null;
}

function dispatchEvent(
	event: ParsedSSEEvent,
	callbacks: SSEParserCallbacks,
): SSEParseError | null {
	callbacks.onEvent?.(event);
	if (event.event === "progress") {
		const data = readProgressSSEData(event.data);
		if (!data) return invalidEventPayload(event.event);
		callbacks.onProgress?.(data);
	}
	if (event.event === "partial") {
		const data = readPartialSSEData(event.data);
		if (!data) return invalidEventPayload(event.event);
		callbacks.onPartial?.(data);
	}
	if (event.event === "result") {
		const data = readResultSSEData(event.data);
		if (!data) return invalidEventPayload(event.event);
		callbacks.onResult?.(data);
	}
	if (event.event === "error") {
		if (!isErrorSSEData(event.data)) return invalidEventPayload(event.event);
		callbacks.onError?.(event.data);
	}
	return null;
}

function invalidEventPayload(eventName: string): SSEParseError {
	return new SSEParseError(
		new Error(`The ${eventName} event payload has an invalid shape.`),
	);
}

function parseBlock(
	block: string,
	callbacks: SSEParserCallbacks,
): ParsedSSEEvent | Error | null {
	let eventName = "message";
	let id: string | undefined;
	const data: string[] = [];
	let hasData = false;
	let retryMilliseconds: number | null = null;

	for (const line of block.split(/\r\n|\n|\r/)) {
		if (!line) continue;
		if (line.startsWith(":")) {
			callbacks.onComment?.(line.slice(1).replace(/^ /, ""));
			continue;
		}
		const separator = line.indexOf(":");
		const field = separator < 0 ? line : line.slice(0, separator);
		const rawValue = separator < 0 ? "" : line.slice(separator + 1);
		const value = rawValue.startsWith(" ") ? rawValue.slice(1) : rawValue;
		if (field === "event") eventName = value;
		if (field === "data") {
			hasData = true;
			data.push(value);
		}
		if (field === "id" && !value.includes("\0")) id = value;
		if (field === "retry") {
			const parsed = Number(value);
			if (Number.isInteger(parsed) && parsed >= 0) retryMilliseconds = parsed;
		}
	}

	if (retryMilliseconds !== null) callbacks.onRetry?.(retryMilliseconds);
	if (!hasData) return null;
	const rawData = data.join("\n");
	const parsed = (() => {
		try {
			return JSON.parse(rawData) as unknown;
		} catch (cause) {
			return new SSEParseError(cause);
		}
	})();
	if (parsed instanceof Error) return parsed;
	if (!isRecord(parsed))
		return new SSEParseError(new Error("SSE data must be a JSON object."));
	const event: ParsedSSEEvent = {
		event: eventName,
		data: parsed,
		rawData,
		...(id === undefined ? {} : { id }),
	};
	return event;
}

function findBlockEnd(value: string): { index: number; length: number } | null {
	const match = /\r\n\r\n|\r\n\n|\n\r\n|\n\n|\r\r/.exec(value);
	return match ? { index: match.index, length: match[0].length } : null;
}

export class SSEParser {
	private readonly decoder = new TextDecoder();
	private buffer = "";
	private failure: SSEParseError | null = null;
	private readonly callbacks: SSEParserCallbacks;

	constructor(callbacks: SSEParserCallbacks = {}) {
		this.callbacks = callbacks;
	}

	get error(): SSEParseError | null {
		return this.failure;
	}

	/** Parse one complete block, dispatch its event, and record parse failures. */
	private applyBlock(block: string): ParsedSSEEvent[] | SSEParseError {
		const parsed = parseBlock(block, this.callbacks);
		if (parsed instanceof Error) {
			this.failure =
				parsed instanceof SSEParseError ? parsed : new SSEParseError(parsed);
			this.callbacks.onParseError?.(this.failure);
			return this.failure;
		}
		if (!parsed) return [];
		const dispatchError = dispatchEvent(parsed, this.callbacks);
		if (dispatchError) {
			this.failure = dispatchError;
			this.callbacks.onParseError?.(this.failure);
			return this.failure;
		}
		return [parsed];
	}

	feed(chunk: Uint8Array | string): ParsedSSEEvent[] {
		if (this.failure) return [];
		const text =
			typeof chunk === "string"
				? chunk
				: this.decoder.decode(chunk, { stream: true });
		this.buffer += text;
		const events: ParsedSSEEvent[] = [];
		while (true) {
			const end = findBlockEnd(this.buffer);
			if (!end) break;
			const block = this.buffer.slice(0, end.index);
			this.buffer = this.buffer.slice(end.index + end.length);
			const applied = this.applyBlock(block);
			if (applied instanceof Error) break;
			events.push(...applied);
		}
		return events;
	}

	finish(): ParsedSSEEvent[] | SSEParseError {
		if (this.failure) return this.failure;
		this.buffer += this.decoder.decode();
		if (this.buffer.trim()) {
			const applied = this.applyBlock(this.buffer);
			this.buffer = "";
			return applied;
		}
		this.buffer = "";
		return [];
	}
}

function abortError(): SSETransportError {
	return new SSETransportError(
		new DOMException("The event stream was aborted.", "AbortError"),
	);
}

/** Expose a reader as a chunk iterable so every transport shares one loop. */
async function* readerChunks(
	reader: ReadableStreamDefaultReader<Uint8Array>,
	signal?: AbortSignal,
): AsyncGenerator<Uint8Array> {
	while (true) {
		if (signal?.aborted) throw abortError();
		const chunk = await reader.read();
		if (signal?.aborted) throw abortError();
		if (chunk.done) return;
		if (chunk.value) yield chunk.value;
	}
}

function finishParser(parser: SSEParser): SSEParseError | null {
	const finished = parser.finish();
	return finished instanceof Error ? finished : null;
}

async function consumeChunks(
	source: AsyncIterable<Uint8Array | string>,
	parser: SSEParser,
	signal?: AbortSignal,
): Promise<SSEParseError | SSETransportError | null> {
	try {
		for await (const chunk of source) {
			if (signal?.aborted) return abortError();
			parser.feed(chunk);
			if (parser.error) return parser.error;
		}
	} catch (cause) {
		if (cause instanceof SSEParseError || cause instanceof SSETransportError)
			return cause;
		return new SSETransportError(cause);
	}
	return finishParser(parser);
}

export async function parseSSE(
	input: SSEInput,
	callbacks: SSEParserCallbacks = {},
	signal?: AbortSignal,
): Promise<SSEParseError | SSETransportError | null> {
	const parser = new SSEParser(callbacks);
	if (typeof input === "string") {
		parser.feed(input);
		if (parser.error) return parser.error;
		return finishParser(parser);
	}
	if (typeof Response !== "undefined" && input instanceof Response) {
		if (!input.body)
			return new SSETransportError(
				new Error("The event response has no body."),
			);
		const reader = input.body.getReader();
		try {
			return await consumeChunks(readerChunks(reader, signal), parser, signal);
		} finally {
			reader.releaseLock();
		}
	}
	if ("getReader" in input && typeof input.getReader === "function")
		return consumeChunks(
			readerChunks(input.getReader(), signal),
			parser,
			signal,
		);
	return consumeChunks(
		input as AsyncIterable<Uint8Array | string>,
		parser,
		signal,
	);
}

export type { StochasticProgress, StochasticProjectionResult };

export type StochasticRequestOptions = {
	signal?: AbortSignal;
};

/** POST the stochastic projection and return the SSE stream. The streaming
 * response bypasses the JSON envelope handling: callers consume events. */
export async function requestStochasticProjection(
	request: unknown,
	options: StochasticRequestOptions = {},
): Promise<Response> {
	return projectStochastic(request as StochasticRequest, {
		signal: options.signal,
		headers: { accept: "text/event-stream" },
	});
}
