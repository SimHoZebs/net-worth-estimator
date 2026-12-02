import { Link } from "@tanstack/react-router";
import { Wallet } from "lucide-react";
import { useMemo } from "react";
import { ProjectionChart } from "../components/ProjectionChart.tsx";
import { buttonVariants } from "@/components/ui/button.tsx";
import { RetryAlert } from "@/components/ui/retry-alert.tsx";
import {
	Empty,
	EmptyContent,
	EmptyHeader,
	EmptyMedia,
	EmptyTitle,
} from "@/components/ui/empty.tsx";
import type { Account } from "../domain/model.ts";
import { usePinnedEvaluations } from "../state/pinnedEvaluations.ts";
import { useSavedAccountsQuery } from "../state/savedState.ts";
import { useEvaluationSummary } from "@/state/workspaceResources.ts";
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

function SafeSpendingPreviewPanel({
	accounts,
}: {
	accounts: Account[] | null;
}) {
	const overlays = useWorkspaceOverlays();
	return (
		<div className="min-w-0">
			<SafeSpendingPreview
				accounts={accounts}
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
	const evaluations = useEvaluationSummary().data?.evaluations;
	const pins = usePinnedEvaluations();
	// A range is only useful to a pinned financial-independence card: the
	// only range reader. Other pinned evaluations never start the range, and
	// the range request carries only the pinned financial-independence
	// evaluations it is calculated for.
	const rangeEvaluationIds = useMemo(
		() =>
			evaluations?.financialIndependence
				.filter(
					(item) => item.enabled && (pins.ids ?? []).includes(item.instanceId),
				)
				.map((item) => item.instanceId) ?? [],
		[evaluations, pins.ids],
	);
	const projection = useOutlookProjection({
		enabled: (accounts?.length ?? 0) > 0,
		rangeEnabled: rangeEvaluationIds.length > 0,
		rangeEvaluationIds,
	});
	return (
		<>
			<div className="grid grid-cols-1 gap-6 @3xl/outlook:grid-cols-2">
				{/* Each card owns its cell so sibling alerts, status text, and
				    the portaled detail sheet never become grid items. */}
				<SafeSpendingPreviewPanel accounts={accounts} />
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
	const { query: balances, accounts } = useSavedAccountsQuery();
	const writeBlocked = useUserReadOnly();
	const balancesFailed = balances.isError || balances.isRefetchError;
	const balancesError =
		balancesFailed && balances.error ? (
			<RetryAlert
				alertLabel="Outlook account balances"
				message={
					<>Account balances could not be loaded. {balances.error.message}</>
				}
				onRetry={() => void balances.refetch()}
			/>
		) : null;
	// A failed prerequisite is not pending. Keep cached content on refresh
	// failures, but do not leave the disabled net-worth chart skeletonizing on first load.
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
						<Link to="/sources" search={{}} className={buttonVariants()}>
							Connect bank accounts
						</Link>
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
