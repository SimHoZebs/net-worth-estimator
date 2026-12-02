import { FlowEdgeKind, FlowEdgeMovement } from "./generated/model/index.ts";
import { finite, isRecord, parseUnion, stringValue } from "../domain/guards.ts";
import type {
	FlowClassTotals as GeneratedFlowClassTotals,
	FlowCoverage as GeneratedFlowCoverage,
	FlowEdge as GeneratedFlowEdge,
	FlowEdgeKind as GeneratedFlowEdgeKind,
	FlowEdgeMovement as GeneratedFlowEdgeMovement,
	FlowGraph as GeneratedFlowGraph,
	FlowNode as GeneratedFlowNode,
	FlowReconciliation as GeneratedFlowReconciliation,
	FlowSourceRecord as GeneratedFlowSourceRecord,
	FlowTotals as GeneratedFlowTotals,
	FlowUnmatchedEvent as GeneratedFlowUnmatchedEvent,
} from "./generated/model/index.ts";

/**
 * Client view of the generated /v1/flows payloads. The generated tree owns
 * the shape; this module owns the display labels, the narrow movement/kind
 * unions, and the guard that turns generated nullable arrays and free-form
 * strings into the non-null, typed values the flow screen consumes.
 */

export const FLOW_NODE_ID_EXTERNAL = "external";

// Plain-language name for the external counterparty. The contract carries
// the backend's node name, but the UI never shows a raw id or a bare
// "External": every renderer shares this label.
export const FLOW_EXTERNAL_LABEL = "Outside accounts";

/** Kind and movement values come from the generated OpenAPI enums. */
export const FLOW_KINDS: readonly FlowKind[] = Object.values(FlowEdgeKind);
export const FLOW_MOVEMENTS: readonly FlowMovement[] =
	Object.values(FlowEdgeMovement);

export type FlowMovement = GeneratedFlowEdgeMovement;
export type FlowKind = GeneratedFlowEdgeKind;

export type FlowNode = GeneratedFlowNode;

export type FlowSourceRecord = GeneratedFlowSourceRecord;

export type FlowEdge = Omit<
	GeneratedFlowEdge,
	"kind" | "movement" | "sources"
> & {
	kind: FlowKind;
	movement: FlowMovement;
	sources: FlowSourceRecord[];
};

export type FlowUnmatchedEvent = GeneratedFlowUnmatchedEvent;

export type FlowCoverage = Omit<
	GeneratedFlowCoverage,
	"observedAccounts" | "unobservedAccounts"
> & {
	observedAccounts: string[];
	unobservedAccounts: string[];
};

export type FlowClassTotals = GeneratedFlowClassTotals;
export type FlowTotals = GeneratedFlowTotals;
export type FlowReconciliation = GeneratedFlowReconciliation;

export type FlowGraph = Omit<
	GeneratedFlowGraph,
	"nodes" | "edges" | "unmatched" | "coverage"
> & {
	nodes: FlowNode[];
	edges: FlowEdge[];
	unmatched: FlowUnmatchedEvent[];
	coverage: FlowCoverage;
};

const REQUIRED_GRAPH_KEYS = [
	"startDate",
	"endDate",
	"nodes",
	"edges",
	"unmatched",
	"coverage",
	"totals",
	"reconciliation",
] as const;

function invalid(reason: string): Error {
	return new Error(`Invalid money-flow graph: ${reason}`);
}

function requiredString(record: Record<string, unknown>, key: string): string {
	const value = stringValue(record[key]);
	if (value === null) throw invalid(`${key} must be a string`);
	return value;
}

function requiredNumber(record: Record<string, unknown>, key: string): number {
	const value = finite(record[key]);
	if (value === null) throw invalid(`${key} must be a finite number`);
	return value;
}

function requiredBoolean(
	record: Record<string, unknown>,
	key: string,
): boolean {
	const value = record[key];
	if (typeof value !== "boolean") throw invalid(`${key} must be a boolean`);
	return value;
}

/** Generated nullable arrays mean "no rows"; the UI consumes empty arrays.
 * A present entry that is not an object fails the payload instead of
 * silently dropping a row the diagram would then misrepresent. */
function rowArray(
	record: Record<string, unknown>,
	key: string,
): Record<string, unknown>[] {
	const value = record[key];
	if (value === null || value === undefined) return [];
	if (!Array.isArray(value)) throw invalid(`${key} must be an array`);
	return value.map((entry, index) => {
		if (!isRecord(entry)) throw invalid(`${key}[${index}] must be an object`);
		return entry;
	});
}

function readNode(value: Record<string, unknown>): FlowNode {
	return {
		id: requiredString(value, "id"),
		name: requiredString(value, "name"),
		external: requiredBoolean(value, "external"),
		enabled: requiredBoolean(value, "enabled"),
		inflow: requiredNumber(value, "inflow"),
		outflow: requiredNumber(value, "outflow"),
	};
}

function readSource(value: Record<string, unknown>): FlowSourceRecord {
	return {
		transactionId: requiredString(value, "transactionId"),
		date: requiredString(value, "date"),
		sequence: requiredNumber(value, "sequence"),
		requestedAmount: requiredNumber(value, "requestedAmount"),
		realizedAmount: requiredNumber(value, "realizedAmount"),
	};
}

function readEdge(value: Record<string, unknown>): FlowEdge {
	const kind = parseUnion(value.kind, FLOW_KINDS);
	if (kind === null) throw invalid("edge.kind is not a flow kind");
	const movement = parseUnion(value.movement, FLOW_MOVEMENTS);
	if (movement === null) throw invalid("edge.movement is not a flow movement");
	return {
		from: requiredString(value, "from"),
		to: requiredString(value, "to"),
		kind,
		movement,
		amount: requiredNumber(value, "amount"),
		sources: rowArray(value, "sources").map(readSource),
	};
}

function readUnmatched(value: Record<string, unknown>): FlowUnmatchedEvent {
	return {
		transactionId: requiredString(value, "transactionId"),
		date: requiredString(value, "date"),
		sequence: requiredNumber(value, "sequence"),
		realizedAmount: requiredNumber(value, "realizedAmount"),
	};
}

function readClassTotals(value: unknown): FlowClassTotals {
	if (!isRecord(value)) throw invalid("totals class must be an object");
	return {
		inflow: requiredNumber(value, "inflow"),
		outflow: requiredNumber(value, "outflow"),
		transfer: requiredNumber(value, "transfer"),
	};
}

function readTotals(value: unknown): FlowTotals {
	if (!isRecord(value)) throw invalid("totals must be an object");
	return {
		actual: readClassTotals(value.actual),
		projected: readClassTotals(value.projected),
		unmatched: requiredNumber(value, "unmatched"),
	};
}

function readReconciliation(value: unknown): FlowReconciliation {
	if (!isRecord(value)) throw invalid("reconciliation must be an object");
	return {
		windowEvents: requiredNumber(value, "windowEvents"),
		classifiedEvents: requiredNumber(value, "classifiedEvents"),
		unmatchedEvents: requiredNumber(value, "unmatchedEvents"),
		eventsInflow: requiredNumber(value, "eventsInflow"),
		eventsOutflow: requiredNumber(value, "eventsOutflow"),
		eventsTransfer: requiredNumber(value, "eventsTransfer"),
		edgesInflow: requiredNumber(value, "edgesInflow"),
		edgesOutflow: requiredNumber(value, "edgesOutflow"),
		edgesTransfer: requiredNumber(value, "edgesTransfer"),
		reconciled: requiredBoolean(value, "reconciled"),
	};
}

function stringList(value: unknown, key: string): string[] {
	if (value === null || value === undefined) return [];
	if (!Array.isArray(value)) throw invalid(`${key} must be an array`);
	return value.map((item, index) => {
		if (typeof item !== "string")
			throw invalid(`${key}[${index}] must be a string`);
		return item;
	});
}

function readCoverage(value: unknown): FlowCoverage {
	if (!isRecord(value)) throw invalid("coverage must be an object");
	return {
		observedAccounts: stringList(value.observedAccounts, "observedAccounts"),
		unobservedAccounts: stringList(
			value.unobservedAccounts,
			"unobservedAccounts",
		),
	};
}

/**
 * Guard over the generated `FlowGraph` payload. Every required key is read
 * and checked: a null array becomes an empty list, while a null scalar, an
 * unknown kind/movement, a non-object row entry, or a non-string id fails
 * the payload instead of reaching the diagram.
 */
export function isFlowGraph(value: unknown): value is FlowGraph {
	if (!isRecord(value)) return false;
	if (!REQUIRED_GRAPH_KEYS.every((key) => key in value)) return false;
	try {
		readFlowGraph(value);
		return true;
	} catch {
		return false;
	}
}

/** Build the client graph from a validated payload. Throws with a message
 * suitable for display when the server payload is malformed. */
export function readFlowGraph(value: unknown): FlowGraph {
	if (!isRecord(value)) throw invalid("expected an object");
	if (!REQUIRED_GRAPH_KEYS.every((key) => key in value))
		throw invalid("missing required graph keys");
	return {
		startDate: requiredString(value, "startDate"),
		endDate: requiredString(value, "endDate"),
		nodes: rowArray(value, "nodes").map(readNode),
		edges: rowArray(value, "edges").map(readEdge),
		unmatched: rowArray(value, "unmatched").map(readUnmatched),
		coverage: readCoverage(value.coverage),
		totals: readTotals(value.totals),
		reconciliation: readReconciliation(value.reconciliation),
	};
}

/** Node lookup shared by the diagram, the table, and edge selection. */
export function flowNodeById(
	graph: FlowGraph,
	id: string,
): FlowNode | undefined {
	return graph.nodes.find((node) => node.id === id);
}

/** Display name for a node id, falling back to the raw id. The external
 * counterparty always reads as plain language: the backend's node name is
 * uncontrolled copy. */
export function flowNodeName(graph: FlowGraph, id: string): string {
	if (id === FLOW_NODE_ID_EXTERNAL) return FLOW_EXTERNAL_LABEL;
	return flowNodeById(graph, id)?.name || id;
}
