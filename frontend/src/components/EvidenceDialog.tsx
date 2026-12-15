import {
	DEFAULT_PROJECTION_YEARS,
	useRemoteProjection,
} from "../state/useRemoteProjection.ts";
import { RetryAlert } from "@/components/ui/retry-alert.tsx";
import { FailureEvidence } from "./evidence/FailureEvidence.tsx";
import { SafeSpendingEvidence } from "./evidence/SafeSpendingEvidence.tsx";

export type EvidenceTarget =
	| { kind: "position" }
	| { kind: "failure" }
	| { kind: "safe-spending" };

/** Projection-owned evidence content rendered inside the workspace dialog shell. */
export function EvidenceDialog({
	target,
}: {
	target: Exclude<EvidenceTarget, { kind: "position" }>;
}) {
	const projectionQuery = useRemoteProjection({
		years: DEFAULT_PROJECTION_YEARS,
		ranges: false,
		enabled: true,
	});
	const projection =
		projectionQuery.base instanceof Error ? null : projectionQuery.base;
	if (!projection) {
		if (projectionQuery.loading) {
			return (
				<div aria-busy="true">
					<p role="status" className="m-0 text-sm text-muted-foreground">
						Loading projection…
					</p>
				</div>
			);
		}
		return (
			<RetryAlert
				icon
				message={projectionQuery.baseError ?? "Projection unavailable."}
				retryLabel="Retry projection"
				onRetry={projectionQuery.retryProjection}
			/>
		);
	}
	return target.kind === "failure" ? (
		<FailureEvidence projection={projection} />
	) : (
		<SafeSpendingEvidence projection={projection} />
	);
}
