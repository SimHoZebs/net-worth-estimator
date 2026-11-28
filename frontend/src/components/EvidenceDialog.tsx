import {
	DEFAULT_PROJECTION_YEARS,
	useRemoteProjection,
} from "../state/useRemoteProjection.ts";
import { Button } from "@/components/ui/button.tsx";
import { FailureEvidence } from "./evidence/FailureEvidence.tsx";
import { SafeSpendingEvidence } from "./evidence/SafeSpendingEvidence.tsx";

export type EvidenceTarget =
	| { kind: "position" }
	| { kind: "failure" }
	| { kind: "safe-spending" };

export function EvidenceDialog({
	target,
	onClose,
}: {
	target: Exclude<EvidenceTarget, { kind: "position" }>;
	onClose: () => void;
}) {
	// The projection is shared; each target subscribes to the saved rows it uses.
	const projectionQuery = useRemoteProjection({
		years: DEFAULT_PROJECTION_YEARS,
		ranges: false,
		enabled: true,
	});
	const projection =
		projectionQuery.base instanceof Error ? null : projectionQuery.base;
	const projectionLoading = projectionQuery.loading;
	const projectionError = projectionQuery.baseError;
	const retryProjection = projectionQuery.retryProjection;
	switch (target.kind) {
		case "failure":
		case "safe-spending": {
			if (!projection) {
				if (projectionLoading) {
					return <p role="status">Loading forecast…</p>;
				}
				return (
					<p role="alert">
						{projectionError ?? "Forecast unavailable."}{" "}
						{retryProjection ? (
							<Button variant="link" onClick={retryProjection}>
								Retry forecast
							</Button>
						) : null}
					</p>
				);
			}
			if (target.kind === "failure") {
				return <FailureEvidence projection={projection} onClose={onClose} />;
			}
			return <SafeSpendingEvidence projection={projection} onClose={onClose} />;
		}
	}
}
