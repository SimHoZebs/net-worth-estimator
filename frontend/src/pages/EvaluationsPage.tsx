import { Flag, Plus } from "lucide-react";
import { useMemo } from "react";
import { Button } from "@/components/ui/button.tsx";
import {
	Empty,
	EmptyHeader,
	EmptyMedia,
	EmptyTitle,
} from "@/components/ui/empty.tsx";
import { ProjectionUpdating } from "@/components/ProjectionUpdating.tsx";
import type { Evaluation } from "@/domain/model.ts";
import type { EvaluationDisplay } from "@/domain/result.ts";
import { deleteEvaluation } from "@/api/generated/endpoints.ts";
import {
	summaryEvaluations,
	summaryInstanceIds,
	useEvaluationSummary,
} from "@/state/evaluationQueries.ts";
import { performSave } from "@/state/workspaceWrites.ts";
import { usePinnedEvaluations } from "@/state/pinnedEvaluations.ts";
import { useRemoteProjection } from "@/state/useRemoteProjection.ts";

import {
	refreshEvaluations,
	useServerStatus,
} from "@/state/workspaceResources.ts";
import { useSavedAccounts } from "@/state/savedState.ts";
import { EvaluationCardForItem } from "@/pages/evaluations/EvaluationCardRegistry.tsx";
import { useWorkspaceOverlayActions } from "@/workspace/useWorkspaceOverlayActions.ts";
import { DEFAULT_PROJECTION_YEARS } from "@/state/useRemoteProjection.ts";

const EMPTY_DISPLAY: Omit<EvaluationDisplay, "evaluation"> = {
	status: "indeterminate",
	diagnostics: [],
	firstDate: null,
	reached: false,
	alreadyMet: false,
	current: null,
	goal: null,
	outcomeDate: null,
	outcomeText: "",
	qualifier: null,
	progress: null,
	transactionIds: null,
	fundingGaps: [],
	financialIndependence: null,
};

export function EvaluationsPage() {
	const overlays = useWorkspaceOverlayActions();
	const onEdit = (evaluation: Evaluation | null) =>
		overlays.openEditor({ kind: "evaluation", item: evaluation });
	// The grid subscribes to its own queries. Saved-row gates would hide
	// the static add action behind the async rows, so the page renders
	// immediately.
	const summary = useEvaluationSummary();
	const savedIds = useMemo(
		() => summaryInstanceIds(summary.data),
		[summary.data],
	);
	const savedEvaluations = useMemo(
		() => summaryEvaluations(summary.data),
		[summary.data],
	);
	const financialIndependenceEnabled = useMemo(
		() =>
			summary.data?.evaluations.financialIndependence.some(
				(item) => item.enabled,
			) ?? false,
		[summary.data],
	);
	const projectionQuery = useRemoteProjection({
		// Reuse the regular range request for configured financial independence
		// confidence. Inspecting dates and evidence never starts a calculation.
		years: DEFAULT_PROJECTION_YEARS,
		ranges: savedEvaluations.length > 0 || financialIndependenceEnabled,
	});
	const base =
		projectionQuery.base instanceof Error ? null : projectionQuery.base;
	const range = projectionQuery.range;
	const projection = base;
	const pending = projection === null;
	const savedAccounts = useSavedAccounts();
	const status = useServerStatus().data;
	const { ids: pinnedIds, toggle: togglePin } = usePinnedEvaluations();
	// Pins name persisted server instances: every grid row is a saved row,
	// so the pin control stays enabled once outcomes arrive.
	const pinsBlocked = (status?.readOnly ?? false) || pending;
	const pinnedSet = new Set(pinnedIds ?? []);
	const archivedIds = useMemo(
		() =>
			new Set(
				(savedAccounts ?? [])
					.filter((account) => account.archived)
					.map((account) => account.id),
			),
		[savedAccounts],
	);
	// While the projection is pending, saved rows render as pending cards
	// through the same registry; once it lands, the one projection list
	// takes over. Account-balance rows on archived accounts stay hidden.
	// Before outcomes arrive only the reached-date cards had pending
	// placeholders; the other kinds join the grid when the projection lands.
	const pendingItems: EvaluationDisplay[] = savedEvaluations
		.filter(
			(evaluation) =>
				evaluation.kind === "netWorthThreshold" ||
				evaluation.kind === "accountBalance",
		)
		.map((evaluation) => ({ ...EMPTY_DISPLAY, evaluation }));
	const items = (projection?.evaluations ?? pendingItems).filter(
		(item) =>
			item.evaluation.kind !== "accountBalance" ||
			!item.evaluation.config.accountId ||
			!archivedIds.has(item.evaluation.config.accountId),
	);
	const onRemove = (evaluation: Evaluation) => {
		void performSave({
			call: () => deleteEvaluation(evaluation.instanceId),
			refresh: refreshEvaluations,
			failureMessage: "The evaluation could not be removed.",
		});
	};
	return (
		<>
			{projectionQuery.loading && projection && <ProjectionUpdating />}
			<div className="mb-6 flex items-center justify-between gap-4 max-sm:flex-wrap">
				<Button type="button" variant="default" onClick={() => onEdit(null)}>
					<Plus size={16} />
					Add evaluation
				</Button>
			</div>
			{!pending && !items.length && (
				<Empty>
					<EmptyHeader>
						<EmptyMedia variant="icon">
							<Flag aria-hidden="true" />
						</EmptyMedia>
						<EmptyTitle>No evaluations</EmptyTitle>
					</EmptyHeader>
				</Empty>
			)}
			{pending && (
				<p className="sr-only" role="status">
					Loading evaluation outcomes.
				</p>
			)}
			<div
				className="grid grid-cols-2 items-stretch gap-6 max-lg:gap-4 max-sm:grid-cols-1"
				aria-busy={pending}
			>
				{items.map((item) => {
					const evaluation = item.evaluation;
					const editable =
						evaluation.kind === "netWorthThreshold" ||
						evaluation.kind === "accountBalance";
					return (
						<EvaluationCardForItem
							key={evaluation.instanceId}
							item={item}
							projection={projection}
							range={range}
							pending={pending}
							pin={{
								pinned: pinnedSet.has(evaluation.instanceId),
								onPinChange: () => {
									void togglePin(evaluation.instanceId);
								},
								disabled:
									pinsBlocked || !savedIds.has(evaluation.instanceId),
							}}
							onEdit={editable ? () => onEdit(evaluation) : undefined}
							onRemove={editable ? () => onRemove(evaluation) : undefined}
						/>
					);
				})}
			</div>
		</>
	);
}
