import { TriangleAlert } from "lucide-react";
import { dateLabel } from "../../domain/format.ts";
import { failureLedger } from "../../domain/constraintSnapshot.ts";
import type { Projection } from "../../domain/result.ts";
import {
	useSavedAccounts,
	useSavedStartDate,
	useSavedTransactions,
} from "../../state/savedState.ts";
import { useUserReadOnly } from "../../state/useUserScope.ts";
import { ConstraintSnapshot } from "./ConstraintSnapshot.tsx";

export function FailureEvidence({ projection }: { projection: Projection }) {
	const accounts = useSavedAccounts();
	const transactions = useSavedTransactions();
	const startDate = useSavedStartDate();
	const readOnly = useUserReadOnly();
	if (!accounts || !transactions || !startDate) {
		return (
			<div aria-busy="true">
				<p className="m-0 text-sm text-muted-foreground">
					Loading saved transactions…
				</p>
			</div>
		);
	}
	const failure = projection.firstFailure;
	if (!failure) {
		return <p>No underfunded transactions occur in this projection horizon.</p>;
	}
	const ledger = failureLedger({
		accounts,
		transactions,
		startDate,
		projection,
		failure,
	});
	// The table names the transaction, so the heading names the event instead
	// of repeating it.
	return (
		<>
			{!ledger && (
				<div className="flex items-center gap-2 text-xs text-warning-text">
					<TriangleAlert size={18} aria-hidden="true" />
					{dateLabel(failure.date, true)}
				</div>
			)}
			{ledger && (
				<ConstraintSnapshot
					ledger={ledger}
					failure={failure}
					accounts={accounts}
					transactions={transactions}
					readOnly={readOnly}
				/>
			)}
		</>
	);
}
