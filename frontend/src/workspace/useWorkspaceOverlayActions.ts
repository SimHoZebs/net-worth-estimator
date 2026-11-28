import type { EvidenceTarget } from "../components/EvidenceDialog.tsx";
import type { EditorTarget } from "../components/WorkspaceEditor.tsx";
import type { SafeSpendingDetailTab } from "../pages/outlook/safe-spending/safeSpendingDetailModel.ts";
import { useRouterState } from "@tanstack/react-router";
import {
	editorReturnSearch,
	editorReturnTarget,
	editorSearch,
	evidenceSearch,
	safeSpendingDetailSearch,
} from "./overlay.ts";
import { validateWorkspaceSearch } from "./overlaySearch.ts";
import { useOverlayNavigation } from "./useOverlayNavigation.ts";

/** Overlay URL actions without subscribing to saved rows. */
export function useWorkspaceOverlayActions() {
	const navigation = useOverlayNavigation();
	const search = useRouterState({
		select: (state) => validateWorkspaceSearch(state.location.search),
	});
	const returnTo = editorReturnTarget(search);
	// Current evidence and editor return evidence share the same search enum.
	const evidence = editorReturnTarget({ returnEvidence: search.evidence });
	const openEvidence = (target: EvidenceTarget) => {
		navigation.open(evidenceSearch(target));
	};
	const openEditor = (target: EditorTarget) => {
		if (target.kind === "transaction" && search.detail !== undefined) {
			navigation.open(
				safeSpendingDetailSearch(
					search.tab ?? "transactions",
					target.item?.id ?? "new",
				),
			);
			return;
		}
		navigation.open({
			...editorSearch(target),
			...editorReturnSearch(evidence),
		});
	};
	const closeEditor = () => {
		if (search.detail !== undefined && search.editTransaction !== undefined) {
			navigation.close(safeSpendingDetailSearch(search.tab ?? "transactions"));
			return;
		}
		if (returnTo) {
			navigation.close(evidenceSearch(returnTo));
			return;
		}
		navigation.close();
	};
	const closeEvidence = () => navigation.close();
	const openSafeSpendingDetail = (tab: SafeSpendingDetailTab) =>
		navigation.open(safeSpendingDetailSearch(tab));
	const switchSafeSpendingTab = (tab: SafeSpendingDetailTab) => {
		if (search.detail !== undefined)
			navigation.open(safeSpendingDetailSearch(tab, search.editTransaction), {
				replace: true,
			});
	};
	const closeSafeSpendingDetail = () => navigation.close();
	return {
		// The resolved overlay host reuses this validated search for row lookups.
		search,
		closeUnavailable: () => navigation.close(),
		openEditor,
		openEvidence,
		closeEditor,
		closeEvidence,
		openSafeSpendingDetail,
		switchSafeSpendingTab,
		closeSafeSpendingDetail,
	};
}

export type WorkspaceOverlayActions = ReturnType<
	typeof useWorkspaceOverlayActions
>;
