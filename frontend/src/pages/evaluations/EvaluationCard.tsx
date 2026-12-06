import { Check, Flag, Pencil, Pin, Trash2 } from "lucide-react";
import { useId } from "react";
import { Button } from "@/components/ui/button.tsx";
import {
	Card,
	CardHeader,
	CardTitle,
	CardAction,
	CardContent,
	CardFooter,
} from "@/components/ui/card.tsx";
import type { EvaluationPin } from "@/components/evaluationCard.ts";
import { Progress } from "@/components/ui/progress.tsx";
import { Skeleton } from "@/components/ui/skeleton.tsx";
import { cn } from "@/lib/utils.ts";
import { dateLabel, money } from "@/domain/format.ts";
import type { EvaluationDisplay } from "@/domain/result.ts";
import { EvaluationDiagnostics } from "./EvaluationDiagnostics.tsx";

/** Reached-date card for net-worth threshold and account balance. The
 * backend envelope status is the verdict: satisfied shows its first reached
 * date, already met only when that date is the projection start. */
export function EvaluationCard({
	item,
	onEdit,
	onRemove,
	pending = false,
	pin = null,
}: {
	item: EvaluationDisplay;
	onEdit?: () => void;
	onRemove?: () => void;
	pending?: boolean;
	pin?: EvaluationPin | null;
}) {
	const headingId = useId();
	const evaluation = item.evaluation;
	const name = evaluation.name || evaluation.instanceId;
	const target =
		evaluation.kind === "netWorthThreshold" ||
		evaluation.kind === "accountBalance"
			? (evaluation.config.target ?? 0)
			: 0;
	const pinned = pin?.pinned ?? false;
	const onPinChange = pin?.onPinChange ?? null;
	const pinDisabled = pin?.disabled ?? false;
	// Outcome slots await the projection; everything else is model data and
	// stays live. Pending never fabricates zeros for not-yet-computed values.
	const outcomePending = evaluation.enabled && pending;
	const satisfied = item.status === "satisfied";
	const StateIcon = evaluation.enabled && satisfied ? Check : Flag;
	const mainText = !evaluation.enabled
		? "Paused"
		: outcomePending
			? null
			: item.status === "warning"
				? "Warning"
				: item.status === "indeterminate"
					? "Indeterminate"
					: satisfied
						? item.alreadyMet
							? "Already reached"
							: item.firstDate
								? dateLabel(item.firstDate)
								: "Reached"
						: "Beyond this horizon";
	const subText = !evaluation.enabled
		? "Excluded from evaluation"
		: outcomePending
			? null
			: item.status === "warning"
				? "Evaluation needs attention"
				: item.status === "indeterminate"
					? "No result in the evaluated period"
					: satisfied
						? item.alreadyMet
							? "Met at the start of this model"
							: "First reached in the projection"
						: "Not reached in the evaluated period";
	return (
		<Card
			role="region"
			aria-labelledby={headingId}
			aria-busy={outcomePending}
			className={cn(
				"h-full w-full min-w-0 max-w-2xl print:break-inside-avoid",
				!evaluation.enabled && "bg-muted",
			)}
		>
			<CardHeader>
				<CardTitle>
					<h2
						id={headingId}
						className="flex items-center gap-2 [overflow-wrap:anywhere]"
					>
						<StateIcon
							size={16}
							aria-hidden="true"
							className="shrink-0 text-success-text"
						/>
						<span>{name}</span>
					</h2>
				</CardTitle>
				<CardAction className="flex gap-1">
					{onPinChange && (
						<Button
							type="button"
							variant="ghost"
							size="icon-sm"
							aria-label={`Pin ${name} to Outlook`}
							onClick={onPinChange}
							disabled={pinDisabled}
							aria-pressed={pinned}
							className="aria-pressed:border-success-border aria-pressed:bg-success-bg aria-pressed:text-success-text"
						>
							<Pin size={16} aria-hidden="true" />
						</Button>
					)}
					{onEdit && (
						<Button
							type="button"
							variant="ghost"
							size="icon-sm"
							title={`Edit ${name}`}
							aria-label={`Edit ${name}`}
							onClick={onEdit}
						>
							<Pencil size={16} aria-hidden="true" />
						</Button>
					)}
					{onRemove && (
						<Button
							type="button"
							variant="ghost"
							size="icon-sm"
							title={`Remove ${name}`}
							aria-label={`Remove ${name}`}
							onClick={onRemove}
						>
							<Trash2 size={16} aria-hidden="true" />
						</Button>
					)}
				</CardAction>
			</CardHeader>
			<CardContent>
				<div className="type-value-display mb-1">
					{outcomePending ? (
						<Skeleton className="h-7 w-36" role="status" />
					) : (
						mainText
					)}
				</div>
				<div className="m-0 text-sm leading-relaxed text-muted-foreground">
					{outcomePending ? (
						<Skeleton className="h-4 w-44" role="status" />
					) : (
						subText
					)}
				</div>
				{evaluation.enabled && !outcomePending && (
					<div className="mt-3">
						<EvaluationDiagnostics diagnostics={item.diagnostics} />
					</div>
				)}
			</CardContent>
			<CardFooter className="mt-auto flex-col items-stretch gap-4">
				{evaluation.enabled &&
					(outcomePending ? (
						<Skeleton className="h-8 w-full" role="status" />
					) : (
						item.current !== null && (
							<div className="m-0">
								<div className="mb-2 flex flex-wrap items-center justify-between gap-3 text-xs text-muted-foreground">
									<span>{money(item.current)} today</span>
									<span>{money(target)} target</span>
								</div>
								<Progress
									value={
										target > 0
											? Math.min(
													100,
													Math.max(
														0,
														Math.round((item.current / target) * 100),
													),
												)
											: 0
									}
									aria-label={name}
								/>
							</div>
						)
					))}
			</CardFooter>
		</Card>
	);
}
