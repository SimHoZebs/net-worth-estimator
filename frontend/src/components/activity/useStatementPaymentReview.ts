import { useMemo, useState } from "react";
import {
	saveStatementAllocation,
	setStatementAllocationState,
} from "@/api/generated/endpoints.ts";
import { getUserScope } from "@/auth/resourceScope.ts";
import {
	isKnownBalanceMatch,
	toStatementPaymentSuggestion,
} from "@/domain/statementPaymentAdapter.ts";
import {
	refreshCardStatements,
	useStatementPaymentSuggestions,
} from "@/state/cardStatements.ts";

export function useStatementPaymentReview(
	transactionId: string,
	enabled: boolean,
	readOnly: boolean,
	accounts: readonly { id: string; name: string }[],
) {
	const query = useStatementPaymentSuggestions(transactionId, enabled);
	const [selection, setSelection] = useState<{
		transactionId: string;
		statementId: string | null;
	}>();
	const [undoing, setUndoing] = useState(false);
	const [undoError, setUndoError] = useState(false);
	// One memo keeps the suggestion reference stable across editor keystrokes
	// while these inputs hold. A real statement or account change still
	// invalidates it so TransactionDetail's insights memo recomputes.
	// oxlint-disable react/preserve-manual-memoization -- React Compiler bailout (try/finally in this hook): the compiler cannot preserve this memo, so the manual memo stays until the compiler supports the construct.
	const { matches, current, suggestion } = useMemo(() => {
		const matches = (query.data?.matches ?? []).filter(isKnownBalanceMatch);
		const allocation = query.data?.current;
		const applied = matches.find(
			({ read }) => read.statement.id === allocation?.statementId,
		);
		const current =
			allocation?.state === "confirmed" && applied
				? { allocation, read: applied.read }
				: null;
		const active =
			selection?.transactionId === transactionId
				? matches.find(
						({ read }) => read.statement.id === selection.statementId,
					)
				: undefined;
		const dismissed =
			selection?.transactionId === transactionId &&
			selection.statementId === null;
		const available = matches.filter(({ read }) => read.remaining > 0);
		const match =
			!current && !dismissed
				? ((active && active.read.remaining > 0 ? active : undefined) ??
					available[0])
				: undefined;
		const built = match
			? toStatementPaymentSuggestion({
					read: match.read,
					paymentAmount: match.payment.amount,
					evidence: match.payment.evidence?.some(
						(item) => item.code === "amount-exact",
					)
						? "Payment matches the remaining statement balance."
						: null,
					paymentEvidence:
						match.payment.evidence?.filter(
							(item) => item.code !== "amount-exact",
						) ?? [],
					alternatives: available
						.filter((candidate) => candidate !== match)
						.map(({ read }) => read),
				})
			: null;
		return {
			matches,
			current,
			suggestion: built && {
				...built,
				accountName: accounts.find(
					({ id }) => id === match?.read.statement.accountId,
				)?.name,
			},
		};
	}, [query.data, selection, transactionId, accounts]);
	// oxlint-enable react/preserve-manual-memoization

	return {
		suggestion,
		current,
		undoing,
		undoError,
		choose: (statementId: string) => {
			setSelection({ transactionId, statementId });
			return true;
		},
		dismiss: () => {
			setSelection({ transactionId, statementId: null });
			return true;
		},
		apply: async (statementId: string, amount: number) => {
			const chosen = matches.find(
				({ read }) => read.statement.id === statementId,
			);
			if (readOnly || !chosen) return false;
			const scope = getUserScope();
			try {
				await saveStatementAllocation(statementId, {
					transactionId: chosen.payment.transactionId,
					amount,
					evidence: "",
				});
				await refreshCardStatements(scope);
				return true;
			} catch {
				return false;
			}
		},
		undo: async () => {
			if (readOnly || undoing || !current) return;
			const scope = getUserScope();
			setUndoing(true);
			setUndoError(false);
			try {
				await setStatementAllocationState(current.allocation.id, {
					state: "dismissed",
				});
				setSelection(undefined);
				await refreshCardStatements(scope);
			} catch {
				setUndoError(true);
			} finally {
				setUndoing(false);
			}
		},
	};
}
