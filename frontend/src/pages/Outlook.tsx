import { Wallet } from "lucide-react";
import { ProjectionChart } from "../components/ProjectionChart.tsx";
import { Button } from "@/components/ui/button.tsx";
import { Alert, AlertDescription } from "@/components/ui/alert.tsx";
import {
	Empty,
	EmptyContent,
	EmptyHeader,
	EmptyMedia,
	EmptyTitle,
} from "@/components/ui/empty.tsx";
import type { Account } from "../domain/model.ts";
import { usePinnedEvaluations } from "../state/pinnedEvaluations.ts";
import { useSavedAccounts, useSavedEvaluations } from "../state/savedState.ts";
import { useAccountBalances } from "../state/workspaceResources.ts";
import { useUserReadOnly } from "../state/useUserScope.ts";
import { useWorkspaceOverlayActions } from "../workspace/useWorkspaceOverlayActions.ts";
import { useWorkspaceOverlays } from "../workspace/useWorkspaceOverlays.ts";
import { PinnedEvaluations } from "./outlook/PinnedEvaluations.tsx";
import { SafeSpendingPreview } from "./outlook/safe-spending/SafeSpendingPreview.tsx";
import { useOutlookProjection } from "./outlook/useOutlookProjection.ts";

export function Outlook() {
	// The route renders this page directly; overlay actions subscribe
	// through the workspace hooks where they are used.
	return (
		<div className="@container/outlook">
			<OutlookContent />
		</div>
	);
}

function SafeSpendingPreviewPanel() {
	const overlays = useWorkspaceOverlays();
	return (
		<div className="min-w-0">
			<SafeSpendingPreview
				detail={overlays.safeSpendingDetail}
				onDetail={(tab) => {
					if (tab) overlays.openSafeSpendingDetail(tab);
					else overlays.closeSafeSpendingDetail();
				}}
				onTabChange={overlays.switchSafeSpendingTab}
			/>
		</div>
	);
}

// The projection-consuming sections share one explicit owner. Saved display
// accounts, evaluations and pins are read here, once, and the mapped result
// is passed down instead of each section mapping the same response again.
function OutlookProjectionSections({
	accounts,
	onEvidence,
}: {
	accounts: Account[] | null;
	onEvidence: () => void;
}) {
	const evaluations = useSavedEvaluations();
	const pins = usePinnedEvaluations();
	// A stochastic range is only useful to a pinned evaluation card. Require
	// a saved evaluation that is actually pinned so removing the last such
	// pin disables the range request without another projection chain.
	const ranges =
		evaluations?.some((evaluation) =>
			(pins.ids ?? []).includes(evaluation.id),
		) ?? false;
	const projection = useOutlookProjection({
		enabled: (accounts?.length ?? 0) > 0,
		ranges,
	});
	return (
		<>
			<div className="grid grid-cols-1 gap-6 @3xl/outlook:grid-cols-2">
				{/* Each card owns its cell so sibling alerts, status text, and
				    the portaled detail sheet never become grid items. */}
				<SafeSpendingPreviewPanel />
				<div className="min-w-0">
					<ProjectionChart
						accounts={accounts}
						outlookProjection={projection}
						onEvidence={onEvidence}
					/>
				</div>
			</div>
			<PinnedEvaluations projection={projection} pins={pins} />
		</>
	);
}

function OutlookContent() {
	// Overlay actions subscribe where they are used. Saved rows arrive
	// through the row hooks; null means not loaded yet, [] means loaded
	// blank.
	//
	// The sections mount immediately and reserve their own slots. Gating the
	// whole page on all three row sources would mount their hooks in a second
	// wave after data arrives, and every "always" refetch policy would then
	// duplicate the first request.
	const overlays = useWorkspaceOverlayActions();
	const accounts = useSavedAccounts();
	const balances = useAccountBalances();
	const writeBlocked = useUserReadOnly();
	const balancesFailed = balances.isError || balances.isRefetchError;
	const balancesError =
		balancesFailed && balances.error ? (
			<Alert variant="destructive" aria-label="Outlook account balances">
				<AlertDescription>
					Account balances could not be loaded. {balances.error.message}
				</AlertDescription>
				<Button variant="link" onClick={() => void balances.refetch()}>
					Retry
				</Button>
			</Alert>
		) : null;
	// A failed prerequisite is not pending. Keep cached content on refresh
	// failures, but do not leave disabled forecasts skeletonizing on first load.
	if (balancesError && !balances.data) return balancesError;
	if (accounts && accounts.length === 0) {
		const readOnly = writeBlocked;
		return (
			<Empty>
				<EmptyHeader>
					<EmptyMedia variant="icon">
						<Wallet aria-hidden="true" />
					</EmptyMedia>
					<EmptyTitle>Your workspace is ready</EmptyTitle>
				</EmptyHeader>
				{!readOnly && (
					<EmptyContent>
						<Button
							type="button"
							variant="default"
							onClick={() =>
								overlays.openEditor({ kind: "account", item: null })
							}
						>
							Add your first account
						</Button>
					</EmptyContent>
				)}
			</Empty>
		);
	}
	return (
		<div className="mx-auto w-full max-w-xl @3xl/outlook:max-w-6xl">
			{balancesError}
			<OutlookProjectionSections
				accounts={accounts}
				onEvidence={() => overlays.openEvidence({ kind: "position" })}
			/>
		</div>
	);
}
