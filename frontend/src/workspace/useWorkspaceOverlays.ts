import { useMemo } from "react";
import {
	useSavedAccounts,
	useSavedSchedules,
	useSavedTransactions,
	useSavedEvaluations,
} from "../state/savedState.ts";
import { scheduleToDisplay } from "../domain/transactionRows.ts";
import { toDisplayTransaction } from "../domain/accountDisplay.ts";
import { resolveOverlay, type OverlayRows } from "./overlay.ts";
import { useWorkspaceOverlayActions } from "./useWorkspaceOverlayActions.ts";

/** URL overlays resolve against saved row queries, never unsaved form fields. */
export function useWorkspaceOverlays() {
	const { search, ...actions } = useWorkspaceOverlayActions();
	const accounts = useSavedAccounts();
	const transactions = useSavedTransactions();
	const savedRules = useSavedSchedules();
	const ruleRows = useMemo(
		() =>
			(savedRules ?? []).map((rule) =>
				toDisplayTransaction(scheduleToDisplay(rule), accounts ?? []),
			),
		[savedRules, accounts],
	);
	// Deep links resolve against every saved row. Wait for both row
	// sources so a rule link never reports unavailable before it arrives.
	const allTransactions = useMemo(
		() =>
			transactions === null || savedRules === null
				? null
				: [...transactions, ...ruleRows],
		[transactions, savedRules, ruleRows],
	);
	const evaluations = useSavedEvaluations();
	const rows: OverlayRows = {
		accounts,
		transactions: allTransactions,
		evaluations,
	};
	const resolution = resolveOverlay(search, rows);

	const ready = resolution.state === "ready" ? resolution.overlay : null;
	const evidence = ready?.kind === "evidence" ? ready.target : null;
	const safeSpendingDetail =
		ready?.kind === "safeSpendingDetail" ? ready.tab : null;
	const editor =
		ready?.kind === "editor"
			? ready.target
			: ready?.kind === "safeSpendingDetail"
				? ready.edit
				: null;
	return {
		unavailable: resolution.state === "unknown",
		editor,
		evidence,
		safeSpendingDetail,
		...actions,
	};
}

export type WorkspaceOverlays = ReturnType<typeof useWorkspaceOverlays>;
