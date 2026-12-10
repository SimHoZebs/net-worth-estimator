import { afterEach, describe, expect, it } from "vitest";
import {
	EVALUATION_KINDS,
	normalizeEvaluationResultTables,
	toGeneratedEvaluationTables,
	type EvaluationTables,
} from "./contracts.ts";
import { normalizedEvaluations } from "../state/projectionSource.ts";
import { summaryInstanceIds } from "../state/evaluationQueries.ts";

// The looping helpers iterate EVALUATION_KINDS, so a synthetic seventh kind
// pushed onto the list flows through with no other edits.
const kinds = EVALUATION_KINDS as unknown as string[];

afterEach(() => {
	while (kinds.includes("seventhKind")) {
		kinds.splice(kinds.indexOf("seventhKind"), 1);
	}
});

const seventhRow = {
	instanceId: "sev-1",
	name: "Seventh",
	enabled: true,
	config: {},
};

describe("EVALUATION_KINDS loops", () => {
	it("carries a synthetic seventh kind through normalization", () => {
		kinds.push("seventhKind");
		const normalized = normalizedEvaluations({
			seventhKind: [seventhRow],
		} as unknown as EvaluationTables);
		expect(
			(normalized as unknown as Record<string, unknown>).seventhKind,
		).toEqual([seventhRow]);
		expect(normalized.cycleFulfillment).toEqual([]);
		expect(normalized.financialIndependence).toEqual([]);
	});

	it("carries a synthetic seventh kind through generated tables and summaries", () => {
		kinds.push("seventhKind");
		const tables = normalizedEvaluations({
			seventhKind: [seventhRow],
		} as unknown as EvaluationTables);
		const generated = toGeneratedEvaluationTables(tables);
		expect(
			(generated as unknown as Record<string, unknown>).seventhKind,
		).toEqual([seventhRow]);

		const ids = summaryInstanceIds({
			evaluations: tables,
			revision: null,
		} as Parameters<typeof summaryInstanceIds>[0]);
		expect(ids.has("sev-1")).toBe(true);
	});

	it("drops a synthetic seventh kind from result normalization", () => {
		kinds.push("seventhKind");
		const tables = normalizeEvaluationResultTables({
			financialIndependence: [],
			netWorthThreshold: [],
			accountBalance: [],
			transactionFulfillment: [],
			cycleFulfillment: null,
			seventhKind: [],
		});
		// Unknown kinds are not folded into the typed result tables; the
		// outbound saved-evaluation loops above keep carrying them.
		expect(
			(tables as unknown as Record<string, unknown>).seventhKind,
		).toBeUndefined();
		expect(tables.cycleFulfillment).toEqual([]);
	});
});
