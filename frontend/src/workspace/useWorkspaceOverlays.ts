import { useMemo } from "react";
import {
	useSavedAccounts,
	useSavedScheduleTransactions,
	useSavedTransactions,
	useSavedEvaluations,
} from "../state/savedState.ts";
import { resolveOverlay, type OverlayRows } from "./overlay.ts";
import { useWorkspaceOverlayActions } from "./useWorkspaceOverlayActions.ts";

/** URL overlays resolve against saved row queries, never unsaved form fields. */
export function useWorkspaceOverlays() {
	const { search, ...actions } = useWorkspaceOverlayActions();
	const accounts = useSavedAccounts();
	const transactions = useSavedTransactions();
	const ruleRows = useSavedScheduleTransactions();
	// Deep links resolve against every saved row. Wait for both row
	// sources so a rule link never reports unavailable before it arrives.
	const allTransactions = useMemo(
		() =>
			transactions === null || ruleRows === null
				? null
				: [...transactions, ...ruleRows],
		[transactions, ruleRows],
	);
	const evaluations = useSavedEvaluations();
	// One rows object per source change: the overlay resolution below keys
	// on it, so an inline literal must not invalidate it each render.
	const rows = useMemo<OverlayRows>(
		() => ({
			accounts,
			transactions: allTransactions,
			evaluations,
		}),
		[accounts, allTransactions, evaluations],
	);
	const resolution = useMemo(
		() => resolveOverlay(search, rows),
		[search, rows],
	);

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
