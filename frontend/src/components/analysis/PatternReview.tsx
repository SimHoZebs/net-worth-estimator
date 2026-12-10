import { Fragment, useMemo, useState, type ReactNode } from "react";
import { ArrowDownLeft, ArrowUpRight } from "lucide-react";
import type { AnalysisFinding } from "@/api/generated/model/analysisFinding.ts";
import type { Account, Transaction } from "@/domain/model.ts";
import { ApiHttpError } from "@/api/http.ts";
import {
	emptyPatternReviewContext,
	groupPatternReviews,
	patternMemberTransactions,
	patternScheduleTarget,
	reviewBusinessKey,
	reviewDirection,
	reviewPurposeLabel,
	reviewStateBadge,
	reviewSummary,
	reviewTitle,
	type PatternReviewContext,
	type PatternReviewRow,
	type PatternReviewSummary,
	type PatternReviewTab,
} from "@/domain/patternReview.ts";
import {
	recurringActionTarget,
	type RecurringPattern,
} from "@/domain/recurringPatterns.ts";
import type { PaymentPattern } from "@/domain/paymentFindings.ts";
import { dateLabel, exactMoney } from "@/domain/format.ts";
import {
	createPatternToNewScheduleForFinding,
	invalidatePatternToNewScheduleQueries,
	useDismissAnalysisFinding,
	usePatternToNewSchedulePreviews,
	useReviewAnalysisFinding,
} from "@/state/analyses.ts";
import { serverQueryClient } from "@/state/serverQuery.ts";
import { useUserScope } from "@/state/useUserScope.ts";
import { useSavedAccounts, useSavedTransactions } from "@/state/savedState.ts";
import { Badge } from "@/components/ui/badge.tsx";
import { Button } from "@/components/ui/button.tsx";
import { Checkbox } from "@/components/ui/checkbox.tsx";
import { Dialog } from "@/components/ui/dialog.tsx";
import { WideDialogContent } from "@/components/ui/wide-dialog-content.tsx";
import { TableCell, TableRow } from "@/components/ui/table.tsx";
import { answerInput } from "./analysisAnswer.ts";
import { transactionAmountStyles } from "@/components/activity/activityStyles.ts";
import {
	TransactionGroupHeader,
	TransactionTable,
} from "@/components/activity/TransactionTable.tsx";
import { TransactionItemRow } from "@/components/activity/TransactionItem.tsx";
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

const NO_TRANSACTIONS: Transaction[] = [];
const NO_ACCOUNTS: Account[] = [];

const forecastScheduleTitles = {
	eyebrow: FORECAST_SCHEDULE_EYEBROW,
	heading: FORECAST_SCHEDULE_LINK_HEADING,
};

const TABS: { id: PatternReviewTab; label: string; empty: string }[] = [
	{ id: "review", label: "Review", empty: "No patterns need review." },
	{ id: "saved", label: "Saved", empty: "No saved patterns." },
	{ id: "dismissed", label: "Dismissed", empty: "No dismissed patterns." },
];

/** One purpose badge; success tone marks a confirmed answer. */
function PatternPurposeBadge({ finding }: { finding: AnalysisFinding }) {
	const confirmed = finding.review?.decision === "confirmed";
	const state = reviewStateBadge(finding);
	return (
		<>
			<Badge variant={confirmed ? "success" : "secondary"}>
				{reviewPurposeLabel(finding)}
			</Badge>
			{state && <Badge variant="secondary">{state}</Badge>}
		</>
	);
}

/** One purpose badge per distinct purpose across payments; confirmed per anchor. */
function PatternPurposeBadges({ row }: { row: PatternReviewRow }) {
	const purposes = new Map<string, boolean>();
	const states = new Set<string>();
	for (const pattern of row.payments) {
		const label = reviewPurposeLabel(pattern.anchor);
		const confirmed = pattern.anchor.review?.decision === "confirmed";
		purposes.set(label, (purposes.get(label) ?? false) || confirmed);
		const state = reviewStateBadge(pattern.anchor);
		if (state) states.add(state);
	}
	return (
		<>
			{[...purposes].map(([label, confirmed]) => (
				<Badge key={label} variant={confirmed ? "success" : "secondary"}>
					{label}
				</Badge>
			))}
			{[...states].map((state) => (
				<Badge key={state} variant="secondary">
					{state}
				</Badge>
			))}
		</>
	);
}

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
	return (
		<div className="space-y-2">
			<div className="flex flex-wrap items-center gap-2">
				<PatternPurposeBadge finding={finding} />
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

/** Evidence cap in the dialog: show the newest, count the rest. */
const PAYMENTS_CAP = 12;

function PatternEvidenceRow({
	transaction,
	inflow,
}: {
	transaction: Transaction;
	inflow: boolean;
}) {
	const DirectionIcon = inflow ? ArrowDownLeft : ArrowUpRight;
	return (
		<TransactionItemRow
			readOnly
			icon={<DirectionIcon size={16} aria-hidden="true" />}
			businessKey={transaction.recognizedBusinessKey}
			tone={inflow ? "inflow" : "outflow"}
			title={transaction.name}
			slots={{ subtitle: dateLabel(transaction.startDate, true) }}
			amount={
				transaction.amountKnown ? (
					<strong className={transactionAmountStyles({ positive: inflow })}>
						{transaction.amount === 0
							? exactMoney(0)
							: `${inflow ? "+" : "−"}${exactMoney(transaction.amount)}`}
					</strong>
				) : (
					<strong
						className={transactionAmountStyles({ positive: inflow })}
						title="Amount varies"
					>
						{inflow ? "+" : "−"}Varies
					</strong>
				)
			}
		/>
	);
}

/** Newest-first member transactions, date as subtitle, capped with a count. */
function PatternPayments({
	members,
	inflow,
}: {
	members: Transaction[];
	inflow: boolean;
}) {
	const sorted = useMemo(
		() => [...members].sort((a, b) => b.startDate.localeCompare(a.startDate)),
		[members],
	);
	const shown = sorted.slice(0, PAYMENTS_CAP);
	const rest = sorted.length - shown.length;
	return (
		<section className="space-y-2" aria-label="Payments">
			<p className="m-0 text-xs font-semibold">Payments</p>
			{shown.length === 0 ? (
				<p className="m-0 text-xs text-muted-foreground">
					No recorded payments.
				</p>
			) : (
				<TransactionTable caption="Payments behind this pattern, newest first.">
					{shown.map((transaction) => (
						<PatternEvidenceRow
							key={transaction.id}
							transaction={transaction}
							inflow={inflow}
						/>
					))}
				</TransactionTable>
			)}
			{rest > 0 && (
				<p className="m-0 text-xs text-muted-foreground">
					{rest} more {rest === 1 ? "payment" : "payments"} not shown
				</p>
			)}
		</section>
	);
}

function PatternReviewDialog({
	row,
	names,
	readOnly,
	members,
	context,
	onClose,
}: {
	row: PatternReviewRow;
	names: Map<string, string>;
	readOnly: boolean;
	members: Transaction[];
	context: PatternReviewContext;
	onClose: () => void;
}) {
	const visibility = useDismissAnalysisFinding();
	const title = useMemo(() => reviewTitle(row, names), [row, names]);
	const summary = useMemo(
		() => reviewSummary(row, members, context),
		[row, members, context],
	);
	const inflow = reviewDirection(row) === "inflow";
	// One schedule action targets one active member; repetition first, then purpose.
	const scheduleTarget = useMemo(() => patternScheduleTarget(row), [row]);
	const scheduleFindingId = scheduleTarget?.id;
	const { byFindingId: schedulePreviews } = usePatternToNewSchedulePreviews(
		scheduleFindingId ? [scheduleFindingId] : [],
	);
	const nextExpected =
		(scheduleFindingId
			? schedulePreviews.get(scheduleFindingId)?.upcoming?.[0]?.date
			: null) ?? null;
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
						{summary.amount && (
							<p
								className={`m-0 text-sm font-semibold ${summary.amount.inflow ? "text-success-text" : ""}`}
							>
								{summary.amount.text} {summary.amount.note}
							</p>
						)}
						<p className="m-0 text-xs text-muted-foreground">
							{[summary.cadence, summary.accountName]
								.filter(Boolean)
								.join(" · ")}
						</p>
						{nextExpected && (
							<p className="m-0 text-xs text-muted-foreground">
								Next expected {dateLabel(nextExpected, true)}
							</p>
						)}
					</div>
					<PatternPayments members={members} inflow={inflow} />
					<div className="space-y-3 rounded-lg border border-border p-3">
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
						{row.repetition.length === 0 && scheduleTarget ? (
							<ForecastScheduleActions
								findingId={scheduleTarget.id}
								title={title}
								names={names}
								readOnly={readOnly}
								titles={forecastScheduleTitles}
							/>
						) : null}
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
				</div>
			</WideDialogContent>
		</Dialog>
	);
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

export interface ReviewRowView {
	row: PatternReviewRow;
	title: string;
	summary: PatternReviewSummary;
}

interface PatternReviewRowRenderProps {
	view: ReviewRowView;
	onOpen: (key: string) => void;
	/** Shared table context for account names and member evidence. */
	context: PatternReviewContext;
	/** Leading content before the icon (e.g. bulk-create checkbox). */
	leading?: ReactNode;
	/** Inline result rendered as a full-width row under this row. */
	result?: ReactNode;
}

/** One shared pattern row for every tab. */
export function PatternReviewRowItem({
	view,
	onOpen,
	context,
	leading,
	result,
}: PatternReviewRowRenderProps) {
	const { row, title } = view;
	const summary = view.summary;
	const inflow = reviewDirection(row) === "inflow";
	const DirectionIcon = inflow ? ArrowDownLeft : ArrowUpRight;
	const members = patternMemberTransactions(row, context);
	const businessKey = reviewBusinessKey(members);
	return (
		<Fragment>
			<TransactionItemRow
				icon={<DirectionIcon size={16} aria-hidden="true" />}
				businessKey={businessKey}
				tone={inflow ? "inflow" : "outflow"}
				title={title}
				leading={leading}
				slots={{
					subtitle: summary.subtitle,
					badges:
						row.payments.length > 0 ? (
							<PatternPurposeBadges row={row} />
						) : undefined,
				}}
				amount={
					summary.amount ? (
						<>
							<strong className={transactionAmountStyles({ positive: inflow })}>
								{summary.amount.text}
							</strong>
							<small className="block text-xs text-muted-foreground">
								{summary.amount.note}
							</small>
						</>
					) : null
				}
				actionLabel={`Review ${title}`}
				onSelect={() => onOpen(row.key)}
			/>
			{result && (
				<TableRow>
					<TableCell colSpan={2} className="pt-0 pb-3">
						{result}
					</TableCell>
				</TableRow>
			)}
		</Fragment>
	);
}

interface PatternReviewRowListProps {
	views: ReviewRowView[];
	onOpen: (key: string) => void;
	context: PatternReviewContext;
	caption: string;
	/** Leading content per row (e.g. bulk-create checkbox, Review tab only). */
	leadingFor?: (view: ReviewRowView) => ReactNode;
	/** Inline per-row result (Review tab only). */
	resultFor?: (view: ReviewRowView) => ReactNode;
}

/** Shared grouped list: Money in first, then Money out, in-group order kept. */
export function PatternReviewRowList({
	views,
	onOpen,
	context,
	caption,
	leadingFor,
	resultFor,
}: PatternReviewRowListProps) {
	const inflow = views.filter((view) => reviewDirection(view.row) === "inflow");
	const outflow = views.filter(
		(view) => reviewDirection(view.row) !== "inflow",
	);
	const renderRow = (view: ReviewRowView) => (
		<PatternReviewRowItem
			key={view.row.key}
			view={view}
			onOpen={onOpen}
			context={context}
			leading={leadingFor?.(view)}
			result={resultFor?.(view)}
		/>
	);
	return (
		<TransactionTable caption={caption}>
			{inflow.length > 0 && (
				<>
					<TransactionGroupHeader>Money in</TransactionGroupHeader>
					{inflow.map(renderRow)}
				</>
			)}
			{outflow.length > 0 && (
				<>
					<TransactionGroupHeader>Money out</TransactionGroupHeader>
					{outflow.map(renderRow)}
				</>
			)}
		</TransactionTable>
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
	const savedTransactions = useSavedTransactions() ?? NO_TRANSACTIONS;
	const savedAccounts = useSavedAccounts() ?? NO_ACCOUNTS;
	const context = useMemo<PatternReviewContext>(
		() => ({
			transactionsById: new Map(
				savedTransactions.map((transaction) => [transaction.id, transaction]),
			),
			accounts: savedAccounts,
		}),
		[savedTransactions, savedAccounts],
	);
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
				summary: reviewSummary(
					row,
					patternMemberTransactions(row, context),
					context,
				),
			})),
		[groups, names, context],
	);
	const openView = useMemo(
		() =>
			openKey
				? (rowViews.find((view) => view.row.key === openKey) ?? null)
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
						context={context}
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
								<>
									<PatternReviewRowList
										views={entryRows.slice(0, rows)}
										onOpen={(key) => setOpenKey(key)}
										context={context}
										caption={
											tab === "saved" ? "Saved patterns" : "Dismissed patterns"
										}
									/>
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
								</>
							)}
						</TabsContent>
					);
				})}
			</Tabs>
			{openView && (
				<PatternReviewDialog
					row={openView.row}
					names={names}
					readOnly={readOnly}
					members={patternMemberTransactions(openView.row, context)}
					context={context}
					onClose={() => setOpenKey(null)}
				/>
			)}
		</section>
	);
}

/**
 * Review tab with bulk schedule creation. Each creatable row gets a leading
 * checkbox and starts unchecked; the user checks rows to create. One action
 * creates selected schedules
 * sequentially; per-row results render inline.
 */
export function ReviewTab({
	views,
	readOnly,
	rows,
	onShowMore,
	onOpen,
	context = emptyPatternReviewContext,
}: {
	views: ReviewRowView[];
	readOnly: boolean;
	rows: number;
	onShowMore: () => void;
	onOpen: (key: string) => void;
	context?: PatternReviewContext;
}) {
	const scope = useUserScope();
	const cache = serverQueryClient();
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
		// Rows start unchecked; the server preview above is the sole
		// creatability gate, and the user checks rows explicitly.
		const checked = creatable && touched.has(key) && selected.has(key);
		return { target, preview, creatable, checked };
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
		return (
			<p className="m-0 text-sm text-muted-foreground">
				No patterns need review.
			</p>
		);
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
			<PatternReviewRowList
				views={rendered}
				onOpen={onOpen}
				context={context}
				caption="Patterns needing review"
				leadingFor={
					readOnly
						? undefined
						: (view) => {
								const schedule = rowSchedule(view);
								if (!schedule.creatable)
									return (
										<span className="size-4 shrink-0" aria-hidden="true" />
									);
								return (
									<Checkbox
										checked={schedule.checked}
										disabled={creating}
										aria-label={`Create schedule for ${view.title}`}
										onClick={(event) => event.stopPropagation()}
										onCheckedChange={(next) =>
											toggle(view.row.key, next === true)
										}
									/>
								);
							}
				}
				resultFor={(view) => {
					const result = results.get(view.row.key);
					return result ? <RowResultLine result={result} /> : null;
				}}
			/>
			{views.length > rows && (
				<Button
					type="button"
					variant="secondary"
					size="sm"
					onClick={onShowMore}
				>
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
