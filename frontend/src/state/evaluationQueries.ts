import { EVALUATION_KINDS } from "@/api/contracts.ts";
import { evaluationFromInstance, type Evaluation } from "@/domain/model.ts";
import type { EvaluationSummary } from "./workspaceResources.ts";

export {
	evalSummaryOptions,
	getEvaluationSummary,
	useEvaluationSummary,
	type EvaluationSummary,
} from "./workspaceResources.ts";

/** Saved evaluation rows as display evaluations, one per instance in kind order. */
export function summaryEvaluations(
	summary: EvaluationSummary | undefined,
): Evaluation[] {
	if (!summary) return [];
	return EVALUATION_KINDS.flatMap((kind) =>
		summary.evaluations[kind].map((row) => evaluationFromInstance(kind, row)),
	);
}

/** Every saved evaluation instance across all instance tables. */
export function summaryInstanceIds(
	summary: EvaluationSummary | undefined,
): Set<string> {
	const ids = new Set<string>();
	if (!summary) return ids;
	for (const kind of EVALUATION_KINDS) {
		for (const row of summary.evaluations[kind]) ids.add(row.instanceId);
	}
	return ids;
}
