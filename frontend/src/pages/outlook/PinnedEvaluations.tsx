import { Pin } from "lucide-react";
import { useId } from "react";
import { EvaluationCardForItem } from "@/pages/evaluations/EvaluationCardRegistry.tsx";
import type { usePinnedEvaluations } from "@/state/pinnedEvaluations.ts";
import type { OutlookProjection } from "./useOutlookProjection.ts";
import { useServerStatus } from "@/state/workspaceResources.ts";

type OutlookPins = Pick<
	ReturnType<typeof usePinnedEvaluations>,
	"ids" | "toggle" | "loading"
>;

export function PinnedEvaluations({
	projection: outlookProjection,
	pins,
}: {
	projection: OutlookProjection;
	pins: OutlookPins;
}) {
	const headingId = useId();
	// The Outlook owner reads the projection and pins once for both sections
	// and passes the results here; this card only renders and toggles them.
	// A key change keeps the previous cards visible, marked stale, instead
	// of blanking them while the new result calculates.
	const { base: projection, range, pending, stale } = outlookProjection;
	const { ids: pinnedIds, toggle: togglePin, loading: pinsLoading } = pins;
	const status = useServerStatus().data;
	const pinsDisabled = pinsLoading || (status?.readOnly ?? false);
	const onPinChange = (id: string) => {
		void togglePin(id);
	};
	// Only persisted pins select Outlook cards. Missing and unknown IDs never
	// create implicit or fallback evaluations. Disabled instances stay in
	// the one list and render as Paused for every kind.
	if (pending || !pinnedIds?.length || !projection) return null;
	const items = pinnedIds.flatMap((id) => {
		const item = projection.evaluations.find(
			(entry) => entry.evaluation.instanceId === id,
		);
		return item ? [item] : [];
	});
	if (!items.length) return null;
	return (
		<section className="mt-6" aria-labelledby={headingId} aria-busy={stale}>
			<h2
				className="flex items-center gap-2 text-sm font-semibold"
				id={headingId}
			>
				<Pin size={14} aria-hidden="true" />
				Pinned evaluations
			</h2>
			{/* oxlint-disable jsx-a11y/no-redundant-roles -- Safari removes native list semantics for list-style:none grids. */}
			<ul
				className="mt-3 mb-0 grid list-none grid-cols-1 items-stretch gap-4 p-0 @3xl/outlook:grid-cols-2 @3xl/outlook:gap-6"
				role="list"
			>
				{items.map((item) => {
					const id = item.evaluation.instanceId;
					return (
						<li key={id} className="grid min-w-0">
							<EvaluationCardForItem
								item={item}
								pin={{
									pinned: true,
									onPinChange: () => onPinChange(id),
									disabled: pinsDisabled,
								}}
								projection={projection}
								range={range}
							/>
						</li>
					);
				})}
			</ul>
			{/* oxlint-enable jsx-a11y/no-redundant-roles */}
		</section>
	);
}
