import type { EvaluationTables } from "../api/contracts.ts";

/** Cache identity for request-local evaluation layering. */
export function projectionEvaluationKey(
	evaluations?: EvaluationTables,
): string {
	return evaluations ? JSON.stringify(evaluations) : "base";
}
