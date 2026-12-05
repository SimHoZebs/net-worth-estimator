import { useMemo, useState } from "react";
import { ChevronRight } from "lucide-react";
import type { AnalysisFinding } from "@/api/generated/model/analysisFinding.ts";
import type { PatternToNewSchedulePreview } from "@/api/generated/model/patternToNewSchedulePreview.ts";
import { ApiHttpError } from "@/api/http.ts";
import {
	groupPatternReviews,
	isPreselectedForSchedule,
	patternScheduleTarget,
	reviewChips,
	reviewSummary,
	reviewTitle,
	type PatternReviewChip,
	type PatternReviewRow,
	type PatternReviewSummary,
	type PatternReviewTab,
} from "@/domain/patternReview.ts";
import {
	findingStateLabel,
	type PaymentPattern,
} from "@/domain/paymentFindings.ts";
import {
	frequencyLabel,
	recurringActionTarget,
	recurringPatternStatus,
	type RecurringPattern,
} from "@/domain/recurringPatterns.ts";
import {
	recurrenceFromScheduleLike,
	recurrenceSentence,
} from "@/domain/recurrence.ts";
import {
	createPatternToNewScheduleForFinding,
	invalidatePatternToNewScheduleQueries,
	useDismissAnalysisFinding,
	usePatternToNewSchedulePreviews,
	useReviewAnalysisFinding,
} from "@/state/analyses.ts";
import { serverQueryClient } from "@/state/serverQuery.ts";
import { useUserScope } from "@/state/useUserScope.ts";
import { useSavedAccounts } from "@/state/savedState.ts";
import { Badge } from "@/components/ui/badge.tsx";
import { Button } from "@/components/ui/button.tsx";
import { Checkbox } from "@/components/ui/checkbox.tsx";
import { Dialog } from "@/components/ui/dialog.tsx";
import { WideDialogContent } from "@/components/ui/wide-dialog-content.tsx";
import { answerInput } from "./analysisAnswer.ts";
import { cn } from "@/lib/utils.ts";
import { itemVariants } from "@/components/ui/item.tsx";
import {
	Tabs,
	TabsContent,
	TabsList,
	TabsTrigger,
} from "@/components/ui/tabs.tsx";

import {
	analysisErrorClassName,
	FORECAST_SCHEDULE_EYEBROW,
	FORECAST_SCHEDULE_LINK_HEADING,
	ForecastScheduleActions,
} from "./RecurringPatterns.tsx";

const forecastScheduleTitles = {
	eyebrow: FORECAST_SCHEDULE_EYEBROW,
	heading: FORECAST_SCHEDULE_LINK_HEADING,
};

const TABS: { id: PatternReviewTab; label: string; empty: string }[] = [
	{ id: "review", label: "Review", empty: "No patterns need review." },
	{ id: "saved", label: "Saved", empty: "No saved patterns." },
	{ id: "dismissed", label: "Dismissed", empty: "No dismissed patterns." },
];

function ClassificationAnswers({
	pattern,
	title,
	readOnly,
}: {
	pattern: PaymentPattern;
	title: string;
	readOnly: boolean;
}) {
	const review = useReviewAnalysisFinding();
	const finding = pattern.anchor;
	const confirmed = finding.review?.decision === "confirmed";
	const rejected = finding.review?.decision === "rejected";
	const inactive = finding.stale || finding.status === "withdrawn";
	const busy = review.isPending;
	const kindLabel =
		finding.kind.charAt(0).toUpperCase() + finding.kind.slice(1);
	return (
		<div className="space-y-2">
			<p className="m-0 text-xs font-semibold">{kindLabel}</p>
			<div className="flex flex-wrap items-center gap-2">
				<Badge variant={confirmed ? "success" : "secondary"}>
					{findingStateLabel(finding, "status")}
				</Badge>
			</div>
			{review.isError && (
				<p role="alert" className={analysisErrorClassName}>
					The answer could not be saved.
				</p>
			)}
			{!readOnly && (
				<div className="flex flex-wrap gap-2">
					<Button
						type="button"
						size="sm"
						variant="default"
						disabled={busy || inactive || confirmed}
						aria-pressed={confirmed}
						aria-label={`Confirm ${finding.kind} for ${title}`}
						onClick={() => review.mutate(answerInput(finding, "confirm"))}
					>
						Confirm
					</Button>
					<Button
						type="button"
						size="sm"
						variant="secondary"
						disabled={busy || inactive || rejected}
						aria-pressed={rejected}
						aria-label={`Not ${finding.kind} for ${title}`}
						onClick={() => review.mutate(answerInput(finding, "reject"))}
					>
						Not {finding.kind}
					</Button>
				</div>
			)}
		</div>
	);
}

function RepetitionActions({
	pattern,
	title,
	names,
	readOnly,
}: {
	pattern: RecurringPattern;
	title: string;
	names: Map<string, string>;
	readOnly: boolean;
}) {
	const feedback = useReviewAnalysisFinding();
	const dismiss = useDismissAnalysisFinding();
	const confirmed = pattern.confirmed;
	const rejected = pattern.anchor.review?.decision === "rejected";
	// Grouping keeps withdrawn members; actions need one active eligible member.
	const target = recurringActionTarget(pattern);
	const actionable = target ?? confirmed ?? pattern.anchor;
	const canMutate = !readOnly && !!target;
	return (
		<div className="space-y-2">
			<p className="m-0 text-xs font-semibold">Repeating</p>
			<div className="flex flex-wrap items-center gap-2">
				<Badge variant={confirmed ? "success" : "secondary"}>
					{recurringPatternStatus(pattern)}
				</Badge>
			</div>
			{(feedback.isError || dismiss.isError) && (
				<p role="alert" className={analysisErrorClassName}>
					The answer could not be saved.
				</p>
			)}
			<ForecastScheduleActions
				findingId={actionable.id}
				title={title}
				names={names}
				readOnly={readOnly || !target}
				titles={forecastScheduleTitles}
				before={
					!readOnly && rejected ? (
						<Button
							type="button"
							size="sm"
							variant="secondary"
							disabled={dismiss.isPending}
							aria-label={`Review repeating pattern for ${title} again`}
							onClick={() =>
								dismiss.mutate({ id: pattern.anchor.id, dismissed: false })
							}
						>
							Review again
						</Button>
					) : undefined
				}
				after={
					canMutate && !confirmed && !rejected ? (
						<Button
							type="button"
							size="sm"
							variant="secondary"
							disabled={feedback.isPending}
							aria-label={`Reject repeating pattern for ${title}`}
							onClick={() => feedback.mutate(answerInput(target!, "reject"))}
						>
							Not repeating
						</Button>
					) : undefined
				}
			/>
		</div>
	);
}

function PatternReviewDialog({
	row,
	names,
	readOnly,
	onClose,
}: {
	row: PatternReviewRow;
	names: Map<string, string>;
	readOnly: boolean;
	onClose: () => void;
}) {
	const visibility = useDismissAnalysisFinding();
	const title = useMemo(() => reviewTitle(row, names), [row, names]);
	const summary = useMemo(() => reviewSummary(row), [row]);
	const { visible, dismissed } = useMemo(() => {
		const visible = row.findings.filter((finding) => !finding.dismissed);
		const dismissed = row.findings.filter((finding) => finding.dismissed);
		return { visible, dismissed };
	}, [row]);
	return (
		<Dialog
			open
			onOpenChange={(open) => {
				if (!open) onClose();
			}}
		>
			<WideDialogContent eyebrow="Pattern review" title={title}>
				<div className="space-y-4">
					<div className="space-y-1">
						<p className="m-0 text-xs text-muted-foreground">
							{summary.cadence} · {summary.recorded} recorded
						</p>
						{summary.amount && (
							<p
								className={
									summary.amount.inflow
										? "m-0 text-xs font-semibold text-success-text"
										: "m-0 text-xs font-semibold"
								}
							>
								{summary.amount.text} · {summary.amount.direction}
							</p>
						)}
					</div>
					{row.payments.map((pattern) => (
						<ClassificationAnswers
							key={pattern.key}
							pattern={pattern}
							title={title}
							readOnly={readOnly}
						/>
					))}
					{row.repetition.map((pattern, index) => (
						<RepetitionActions
							key={`${pattern.key}:${index}`}
							pattern={pattern}
							title={title}
							names={names}
							readOnly={readOnly}
						/>
					))}
					{row.repetition.length === 0 &&
						row.payments.map((pattern) => (
							<ForecastScheduleActions
								key={`forecast:${pattern.key}`}
								findingId={pattern.anchor.id}
								title={title}
								names={names}
								readOnly={readOnly}
								titles={forecastScheduleTitles}
							/>
						))}
					{visibility.isError && (
						<p role="alert" className={analysisErrorClassName}>
							The answer could not be saved.
						</p>
					)}
					{!readOnly && (
						<div className="flex flex-wrap gap-2">
							{visible.length > 0 && (
								<Button
									type="button"
									size="sm"
									variant="secondary"
									disabled={visibility.isPending}
									aria-label={`Dismiss pattern for ${title}`}
									onClick={() => {
										for (const finding of visible)
											visibility.mutate({ id: finding.id, dismissed: true });
									}}
								>
									Dismiss
								</Button>
							)}
							{dismissed.length > 0 && (
								<Button
									type="button"
									size="sm"
									variant="secondary"
									disabled={visibility.isPending}
									aria-label={`Restore pattern for ${title}`}
									onClick={() => {
										for (const finding of dismissed)
											visibility.mutate({ id: finding.id, dismissed: false });
									}}
								>
									Restore
								</Button>
							)}
						</div>
					)}
				</div>
			</WideDialogContent>
		</Dialog>
	);
}

export function PatternReview({
	findings,
	names,
	readOnly,
}: {
	findings: AnalysisFinding[];
	names: Map<string, string>;
	readOnly: boolean;
}) {
	const [rows, setRows] = useState(5);
	const [openKey, setOpenKey] = useState<string | null>(null);
	const [activeTab, setActiveTab] = useState<PatternReviewTab>("review");
	const groups = useMemo(() => groupPatternReviews(findings), [findings]);
	const counts = useMemo(() => {
		const next = new Map<PatternReviewTab, number>();
		for (const row of groups) next.set(row.tab, (next.get(row.tab) ?? 0) + 1);
		return next;
	}, [groups]);
	const rowViews = useMemo(
		() =>
			groups.map((row) => ({
				row,
				title: reviewTitle(row, names),
				summary: reviewSummary(row),
				chips: reviewChips(row),
			})),
		[groups, names],
	);
	const openRow = useMemo(
		() =>
			openKey
				? (rowViews.find((view) => view.row.key === openKey)?.row ?? null)
				: null,
		[rowViews, openKey],
	);
	const reviewViews = useMemo(
		() => rowViews.filter((view) => view.row.tab === "review"),
		[rowViews],
	);
	if (!groups.length) return null;
	return (
		<section className="space-y-4" aria-label="Pattern review">
			<header className="space-y-2">
				<h2 className="m-0 text-lg font-semibold">Pattern review</h2>
				<p className="m-0 text-sm text-muted-foreground">
					Confirm or correct suggested payment purposes.
				</p>
			</header>
			<Tabs
				value={activeTab}
				onValueChange={(value) => {
					setActiveTab(value as PatternReviewTab);
					setRows(5);
					setOpenKey(null);
				}}
			>
				<TabsList scrollable aria-label="Pattern review status">
					{TABS.map((entry) => (
						<TabsTrigger key={entry.id} value={entry.id} className="flex-none">
							{entry.label} ({counts.get(entry.id) ?? 0})
						</TabsTrigger>
					))}
				</TabsList>
				<TabsContent value="review">
					<ReviewTab
						views={reviewViews}
						readOnly={readOnly}
						rows={rows}
						onShowMore={() => setRows((value) => value + 10)}
						onOpen={(key) => setOpenKey(key)}
					/>
				</TabsContent>
				{(["saved", "dismissed"] as const).map((tab) => {
					const entry = TABS.find((item) => item.id === tab)!;
					const entryRows = rowViews.filter((view) => view.row.tab === tab);
					return (
						<TabsContent key={tab} value={tab}>
							{entryRows.length === 0 ? (
								<p className="m-0 text-sm text-muted-foreground">
									{entry.empty}
								</p>
							) : (
								<ul className="m-0 list-none space-y-2 p-0">
									{entryRows.slice(0, rows).map((view) => {
										const { row, title, summary } = view;
										return (
											<li key={row.key}>
												<button
													type="button"
													aria-label={`Review ${title}`}
													onClick={() => setOpenKey(row.key)}
													className={cn(
														itemVariants({ variant: "outline" }),
														"text-left",
													)}
												>
													<span className="flex flex-1 flex-col gap-1">
														<span className="line-clamp-1 text-sm leading-snug font-medium">
															{title}
														</span>
														<span className="text-sm text-muted-foreground">
															{summary.cadence} · {summary.recorded} recorded
														</span>
														{summary.amount && (
															<span
																className={
																	summary.amount.inflow
																		? "text-xs font-semibold text-success-text"
																		: "text-xs font-semibold"
																}
															>
																{summary.amount.text} ·{" "}
																{summary.amount.direction}
															</span>
														)}
														<span className="flex flex-wrap gap-1 pt-1">
															{view.chips.map((chip) => (
																<Badge key={chip.key} variant={chip.tone}>
																	{chip.label}
																</Badge>
															))}
														</span>
													</span>
													<ChevronRight
														size={16}
														aria-hidden="true"
														className="flex-none text-muted-foreground"
													/>
												</button>
											</li>
										);
									})}
								</ul>
							)}
							{entryRows.length > rows && (
								<Button
									type="button"
									variant="secondary"
									size="sm"
									onClick={() => setRows((value) => value + 10)}
								>
									Show more patterns
								</Button>
							)}
						</TabsContent>
					);
				})}
			</Tabs>
			{openRow && (
				<PatternReviewDialog
					row={openRow}
					names={names}
					readOnly={readOnly}
					onClose={() => setOpenKey(null)}
				/>
			)}
		</section>
	);
}

export interface ReviewRowView {
	row: PatternReviewRow;
	title: string;
	summary: PatternReviewSummary;
	chips: PatternReviewChip[];
}

/** Per-row bulk schedule outcome, shown inline on the row. */
export type RowScheduleResult =
	| { status: "created"; scheduleName: string }
	| { status: "already-scheduled" }
	| { status: "failed"; message?: string };

function RowResultLine({ result }: { result: RowScheduleResult }) {
	if (result.status === "created") {
		return (
			<span className="text-xs font-semibold text-success-text" role="status">
				Schedule created{result.scheduleName ? `: ${result.scheduleName}` : ""}
			</span>
		);
	}
	if (result.status === "already-scheduled") {
		return (
			<span className="text-xs font-semibold" role="status">
				Already scheduled
			</span>
		);
	}
	return (
		<span className={analysisErrorClassName} role="alert">
			{result.message ?? "The schedule could not be created."}
		</span>
	);
}

function scheduleInfoLine(
	preview: PatternToNewSchedulePreview,
	accountName: string,
): string {
	const schedule = preview.schedule;
	const name = schedule?.name ?? preview.merchant;
	const amount = schedule
		? `${schedule.amount} ${preview.currency}`
		: `${preview.typicalAmount} ${preview.currency}`;
	const recurrence = schedule ? recurrenceFromScheduleLike(schedule) : null;
	const cadence =
		recurrence && schedule
			? recurrenceSentence(recurrence, schedule.startDate)
			: frequencyLabel(preview.cadence);
	const parts = [name, amount, cadence];
	if (accountName) parts.push(accountName);
	return parts.filter(Boolean).join(" · ");
}

/**
 * Review tab with bulk schedule creation. Each creatable row gets a checkbox
 * and shows the schedule name, amount, cadence, and account the server preview
 * would create. Confident payment purposes and established repetition start
 * checked; the user can uncheck. One action creates selected schedules
 * sequentially; per-row results render inline.
 */
export function ReviewTab({
	views,
	readOnly,
	rows,
	onShowMore,
	onOpen,
}: {
	views: ReviewRowView[];
	readOnly: boolean;
	rows: number;
	onShowMore: () => void;
	onOpen: (key: string) => void;
}) {
	const scope = useUserScope();
	const cache = serverQueryClient();
	const accounts = useSavedAccounts();
	const rendered = useMemo(() => views.slice(0, rows), [views, rows]);
	const targetIds = useMemo(
		() =>
			rendered
				.map((view) => patternScheduleTarget(view.row)?.id ?? "")
				.filter(Boolean),
		[rendered],
	);
	const { byFindingId: previews } = usePatternToNewSchedulePreviews(
		readOnly ? [] : targetIds,
	);
	const [touched, setTouched] = useState<Set<string>>(new Set());
	const [selected, setSelected] = useState<Set<string>>(new Set());
	const [results, setResults] = useState<Map<string, RowScheduleResult>>(
		new Map(),
	);
	const [creating, setCreating] = useState(false);

	const rowSchedule = (view: ReviewRowView) => {
		const target = patternScheduleTarget(view.row);
		const preview = target ? previews.get(target.id) : undefined;
		const creatable =
			!readOnly &&
			!!target &&
			target.status === "active" &&
			!target.dismissed &&
			!!preview &&
			preview.creatable &&
			!preview.existingScheduleId;
		const key = view.row.key;
		const checked = creatable
			? touched.has(key)
				? selected.has(key)
				: isPreselectedForSchedule(view.row)
			: false;
		const accountId =
			preview?.schedule?.sourceAccountId ?? preview?.accountId ?? "";
		const accountName =
			accounts?.find((account) => account.id === accountId)?.name ??
			accountId;
		return { target, preview, creatable, checked, accountName };
	};

	const selectedTargets = rendered
		.map((view) => ({ view, ...rowSchedule(view) }))
		.filter((entry) => entry.checked && entry.creatable && !!entry.target);

	const toggle = (key: string, next: boolean) => {
		setTouched((previous) => new Set(previous).add(key));
		setSelected((previous) => {
			const copy = new Set(previous);
			if (next) copy.add(key);
			else copy.delete(key);
			return copy;
		});
	};

	const createSelected = async () => {
		if (!selectedTargets.length || creating) return;
		if (scope.status !== "ready") return;
		setCreating(true);
		try {
			for (const entry of selectedTargets) {
				const key = entry.view.row.key;
				const id = entry.target!.id;
				try {
					const result = await createPatternToNewScheduleForFinding(scope, id);
					setResults((previous) => {
						const copy = new Map(previous);
						copy.set(key, {
							status: "created",
							scheduleName: result.value.name,
						});
						return copy;
					});
					setSelected((previous) => {
						const copy = new Set(previous);
						copy.delete(key);
						return copy;
					});
				} catch (error) {
					setResults((previous) => {
						const copy = new Map(previous);
						copy.set(key, rowResultFromError(error));
						return copy;
					});
				}
			}
			await invalidatePatternToNewScheduleQueries(cache, scope);
		} finally {
			setCreating(false);
		}
	};

	if (views.length === 0) {
		return <p className="m-0 text-sm text-muted-foreground">No patterns need review.</p>;
	}
	return (
		<div className="space-y-2">
			{!readOnly && (
				<div className="flex flex-wrap items-center gap-2">
					<Button
						type="button"
						variant="default"
						size="sm"
						disabled={creating || selectedTargets.length === 0}
						onClick={() => void createSelected().catch(() => undefined)}
					>
						{creating
							? "Creating…"
							: `Create ${selectedTargets.length} ${selectedTargets.length === 1 ? "schedule" : "schedules"}`}
					</Button>
				</div>
			)}
			<ul className="m-0 list-none space-y-2 p-0">
				{rendered.map((view) => {
					const { row, title, summary } = view;
					const schedule = rowSchedule(view);
					const result = results.get(row.key);
					return (
						<li key={row.key} className="space-y-1">
							<div className="flex items-start gap-2">
								{!readOnly &&
									(schedule.creatable ? (
										<Checkbox
											className="mt-1"
											checked={schedule.checked}
											disabled={creating}
											aria-label={`Create schedule for ${title}`}
											onCheckedChange={(next) => toggle(row.key, next === true)}
										/>
									) : (
										<span
											className="mt-1 size-4 shrink-0"
											aria-hidden="true"
										/>
									))}
								<button
									type="button"
									aria-label={`Review ${title}`}
									onClick={() => onOpen(row.key)}
									className={cn(
										itemVariants({ variant: "outline" }),
										"min-w-0 flex-1 text-left",
									)}
								>
									<span className="flex flex-1 flex-col gap-1">
										<span className="line-clamp-1 text-sm leading-snug font-medium">
											{title}
										</span>
										<span className="text-sm text-muted-foreground">
											{summary.cadence} · {summary.recorded} recorded
										</span>
										{summary.amount && (
											<span
												className={
													summary.amount.inflow
														? "text-xs font-semibold text-success-text"
														: "text-xs font-semibold"
												}
											>
												{summary.amount.text} · {summary.amount.direction}
											</span>
										)}
										<span className="flex flex-wrap gap-1 pt-1">
											{view.chips.map((chip) => (
												<Badge key={chip.key} variant={chip.tone}>
													{chip.label}
												</Badge>
											))}
										</span>
										{schedule.creatable && schedule.preview && (
											<span className="text-xs text-muted-foreground">
												{scheduleInfoLine(schedule.preview, schedule.accountName)}
											</span>
										)}
									</span>
									<ChevronRight
										size={16}
										aria-hidden="true"
										className="flex-none text-muted-foreground"
									/>
								</button>
							</div>
							{result && (
								<div className="pl-6">
									<RowResultLine result={result} />
								</div>
							)}
						</li>
					);
				})}
			</ul>
			{views.length > rows && (
				<Button type="button" variant="secondary" size="sm" onClick={onShowMore}>
					Show more patterns
				</Button>
			)}
		</div>
	);
}

function rowResultFromError(error: unknown): RowScheduleResult {
	if (error instanceof ApiHttpError && error.status === 409) {
		return { status: "already-scheduled" };
	}
	return {
		status: "failed",
		message:
			error instanceof Error
				? error.message
				: "The schedule could not be created.",
	};
}
