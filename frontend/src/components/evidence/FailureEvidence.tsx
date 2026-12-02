import { TriangleAlert } from "lucide-react";
import { useMemo } from "react";
import { dateLabel } from "../../domain/format.ts";
import { accountTransactions } from "../../domain/accountActivity.ts";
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
	const failure = projection.firstFailure;
	const accountId = failure?.fromId ?? failure?.toId ?? null;
	// One derivation per input change: the ledger filters this account view
	// instead of re-walking every row and projected event a second time.
	const accountView = useMemo(
		() =>
			!accounts || !transactions || !startDate || !accountId
				? null
				: accountTransactions({
						accountId,
						accounts,
						transactions,
						startDate,
						projection,
					}),
		[accounts, transactions, startDate, projection, accountId],
	);
	const ledger = useMemo(
		() =>
			!accounts || !transactions || !accountId || !accountView || !failure
				? null
				: failureLedger({
						accounts,
						transactions,
						accountId,
						accountView,
						failure,
					}),
		[accounts, transactions, accountId, accountView, failure],
	);
	if (!accounts || !transactions || !startDate) {
		return (
			<div aria-busy="true">
				<p className="m-0 text-sm text-muted-foreground">
					Loading saved transactions…
				</p>
			</div>
		);
	}
	if (!failure) {
		return <p>No underfunded transactions occur in this projection horizon.</p>;
	}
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
