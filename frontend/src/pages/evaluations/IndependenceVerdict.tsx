import { dateLabel } from "@/domain/format.ts";
import type { EvaluationDisplay } from "@/domain/result.ts";

/** Compact-card verdict from the one computed FI verdict on the analysis. */
export function IndependenceVerdict({ item }: { item: EvaluationDisplay }) {
	const analysis = item.financialIndependence;
	const verdict = analysis?.verdict ?? null;
	const enabled = item.evaluation.enabled;
	return (
		<div>
			<div className="type-value text-3xl font-medium leading-tight tracking-tight [overflow-wrap:anywhere]">
				{!enabled
					? "Paused"
					: item.status === "warning"
						? "Warning"
						: verdict?.reachedDate
							? dateLabel(verdict.reachedDate)
							: verdict?.tooShort
								? "More horizon needed"
								: analysis?.candidates.length
									? "Not reached"
									: "Not calculated"}
			</div>
			<p className="m-0 mt-1 text-xs text-muted-foreground">
				{!enabled ? "Excluded from evaluation" : "Projection"}
			</p>
		</div>
	);
}
