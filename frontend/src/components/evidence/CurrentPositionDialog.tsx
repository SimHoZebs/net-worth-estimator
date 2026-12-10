import { useCurrentPosition } from "../../state/useCurrentPosition.ts";
import { useSavedAccounts } from "../../state/savedState.ts";
import { RetryAlert } from "@/components/ui/retry-alert.tsx";
import { Skeleton } from "@/components/ui/skeleton.tsx";
import { PositionEvidence } from "./PositionEvidence.tsx";

export function CurrentPositionDialog() {
	const position = useCurrentPosition();
	const accounts = useSavedAccounts();
	if (position.data && accounts) {
		return <PositionEvidence accounts={accounts} position={position.data} />;
	}
	if (position.status === "error") {
		return (
			<RetryAlert
				icon
				message="Could not load current position."
				retryLabel="Retry current position"
				onRetry={position.retry}
			/>
		);
	}
	return (
		<div aria-busy="true">
			<Skeleton className="h-32 w-full" label="Loading current position…" />
		</div>
	);
}
