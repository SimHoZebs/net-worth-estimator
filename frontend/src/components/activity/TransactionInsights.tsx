import { useEffect, useRef, useState } from "react";
import { Check, Info, Link2, Repeat, Sparkles, Wallet, X } from "lucide-react";
import type { AnalysisFinding } from "@/api/generated/model/analysisFinding.ts";
import { providerLabel } from "@/domain/analysisFindings.ts";
import { dateLabel, money } from "@/domain/format.ts";
import type { Transaction } from "@/domain/model.ts";
import type { SettleCandidateRow } from "@/api/generated/model/settleCandidateRow.ts";
import {
	statementSuggestionKey,
	type StatementPaymentSuggestion,
} from "@/domain/statementPayment.ts";
import { StatementPaymentSuggestion as StatementPaymentSuggestionView } from "./StatementPaymentSuggestion.tsx";
import {
	directionLabel,
	frequencyLabel,
	groupRecurringPatterns,
	patternTitle,
	type RecurringPattern,
} from "@/domain/recurringPatterns.ts";
import {
	useDismissAnalysisFinding,
	useReviewAnalysisFinding,
} from "@/state/analyses.ts";
import { Alert, AlertDescription } from "@/components/ui/alert.tsx";
import { Badge } from "@/components/ui/badge.tsx";
import { Button } from "@/components/ui/button.tsx";
import {
	Empty,
	EmptyContent,
	EmptyHeader,
	EmptyMedia,
	EmptyTitle,
} from "@/components/ui/empty.tsx";

import { Field, FieldLabel, FieldError } from "@/components/ui/field.tsx";
import { Input } from "@/components/ui/input.tsx";
import {
	Select,
	SelectContent,
	SelectItem,
	SelectTrigger,
	SelectValue,
} from "@/components/ui/select.tsx";
import { answerInput, durationInput } from "../analysis/analysisAnswer.ts";
import {
	ExistingScheduleLink,
	FORECAST_SCHEDULE_EYEBROW,
	FORECAST_SCHEDULE_LINK_HEADING,
	ForecastScheduleButtons,
	NewScheduleDialog,
} from "../analysis/RecurringPatterns.tsx";

export type InsightSuggestion =
	| {
			kind: "hold";
			holdRow: Transaction;
			candidates: SettleCandidateRow[];
			priority: number;
	  }
	| { kind: "bnpl"; finding: AnalysisFinding; priority: number }
	| {
			kind: "recurring";
			pattern: RecurringPattern;
			priority: number;
	  }
	| {
			kind: "statement";
			match: StatementPaymentSuggestion;
			priority: number;
	  };

function isPendingBnpl(finding: AnalysisFinding): boolean {
	if (finding.kind !== "bnpl") return false;
	if (finding.dismissed) return false;
	if (finding.stale) return false;
	if (finding.status === "withdrawn") return false;
	return !finding.review || !finding.review.decision;
}

/**
 * A merge that would silently drop a competing claim. When the hold and the
 * chosen posted charge claim different occurrences, merging must wait until
 * the owner releases one claim first. A shared occurrence or an unclaimed
 * posted charge keeps the current move path.
 */
export function voidMergeConflict(
	holdRow: Pick<Transaction, "claimScheduleId" | "claimOccurrenceDate">,
	candidate:
		| Pick<SettleCandidateRow, "claimScheduleId" | "claimOccurrenceDate">
		| null
		| undefined,
): boolean {
	return Boolean(
		holdRow.claimScheduleId &&
		holdRow.claimOccurrenceDate &&
		candidate?.claimScheduleId &&
		candidate?.claimOccurrenceDate &&
		(candidate.claimScheduleId !== holdRow.claimScheduleId ||
			candidate.claimOccurrenceDate !== holdRow.claimOccurrenceDate),
	);
}

/**
 * A confirmed plan still missing its length stays in the queue: the
 * detail step collects it. Findings with a duration are facts and leave.
 */
function needsDuration(finding: AnalysisFinding): boolean {
	if (finding.kind !== "bnpl") return false;
	if (finding.review?.decision !== "confirmed") return false;
	if (finding.review.duration) return false;
	if (finding.dismissed) return false;
	if (finding.stale) return false;
	return finding.status !== "withdrawn";
}

function isActionablePattern(pattern: RecurringPattern): boolean {
	const anchor = pattern.anchor;
	if (pattern.confirmed) return false;
	if (anchor.review?.decision) return false;
	if (anchor.dismissed) return false;
	if (anchor.stale) return false;
	return anchor.status !== "withdrawn";
}

/**
 * Quiet suggestion queue for one transaction. BNPL leads; a repeating
 * pattern follows. Confirmed facts stay in the detail body; only open
 * questions enter the queue. Mirrors the transaction-insights prototype
 * structure while using the app style and backend authority.
 */
export function buildInsightSuggestions({
	findings,
	transactionId,
	holdRow,
	candidates,
	statementMatches = [],
}: {
	findings: AnalysisFinding[];
	transactionId: string;
	/** Settling a hold is an action too, not just a badge. */
	holdRow?: Transaction;
	/** Server-ranked posted charges for this hold. */
	candidates?: SettleCandidateRow[];
	/** Exact remaining-balance matches for this card payment, suggestion only. */
	statementMatches?: StatementPaymentSuggestion[];
}): InsightSuggestion[] {
	const suggestions: InsightSuggestion[] = [];
	for (const match of statementMatches) {
		suggestions.push({ kind: "statement", match, priority: 0 });
	}
	// Settling a hold is an action too, not just a badge. The server owns
	// eligibility and answers candidates only for servable holds, so the
	// queue reacts to the returned list alone and never rechecks the
	// row's lifecycle.
	if (holdRow?.id === transactionId && candidates?.length) {
		suggestions.push({
			kind: "hold",
			holdRow,
			candidates,
			priority: 0,
		});
	}
	const bnpl = findings.find(
		(finding) =>
			finding.transactionId === transactionId &&
			(isPendingBnpl(finding) || needsDuration(finding)),
	);
	if (bnpl) {
		suggestions.push({ kind: "bnpl", finding: bnpl, priority: 1 });
	}
	for (const pattern of groupRecurringPatterns(findings)) {
		const touchesCurrent =
			pattern.findings.some(
				(finding) => finding.transactionId === transactionId,
			) || pattern.anchor.transactionId === transactionId;
		if (!touchesCurrent) continue;
		if (!isActionablePattern(pattern)) continue;
		suggestions.push({ kind: "recurring", pattern, priority: 2 });
	}
	return suggestions.sort((a, b) => a.priority - b.priority);
}

export function TransactionInsightsTrigger({
	count,
	onClick,
}: {
	count: number;
	onClick: () => void;
}) {
	if (!count) return null;
	return (
		<Button
			type="button"
			variant="link"
			onClick={onClick}
			aria-label={`Review ${count} suggestion${count === 1 ? "" : "s"}`}
		>
			<Sparkles size={14} aria-hidden="true" />
			<span>Review suggestions</span>
			<Badge variant="secondary">{count}</Badge>
		</Button>
	);
}

function suggestionKey(suggestion: InsightSuggestion): string {
	if (suggestion.kind === "hold") return `hold-${suggestion.holdRow.id}`;
	if (suggestion.kind === "statement")
		return statementSuggestionKey(suggestion.match);
	return suggestion.kind === "bnpl"
		? suggestion.finding.id
		: suggestion.pattern.anchor.id;
}

function suggestionEvidence(suggestion: InsightSuggestion): string {
	if (suggestion.kind === "statement") return suggestion.match.evidence ?? "";
	if (suggestion.kind === "hold") {
		const first = suggestion.candidates[0];
		if (!first) return "A posted charge matches this hold.";
		if (suggestion.candidates.length === 1)
			return `${first.name} for ${money(first.amount)} on ${dateLabel(first.date, true)} matches this hold.`;
		return `${suggestion.candidates.length} posted charges match this hold. Pick the one it posted as.`;
	}
	if (suggestion.kind === "bnpl") {
		const reasons = (suggestion.finding.evidence ?? [])
			.map((item) => item.reason)
			.filter(Boolean);
		if (reasons.length) return reasons.join(" ");
		return `${providerLabel(suggestion.finding.provider)} appears in the bank record.`;
	}
	const pattern = suggestion.pattern;
	const evidenceCount = pattern.findings.length;
	return `${frequencyLabel(pattern.cadence)} · ${directionLabel(pattern.anchor.role)} · ${evidenceCount} recorded ${evidenceCount === 1 ? "payment" : "payments"}.`;
}

export function TransactionInsightsPanel({
	suggestions,
	names,
	readOnly,
	onDone,
	onMergeHold,
	onApplyStatement,
	onChooseStatement,
	onDismissStatement,
}: {
	suggestions: InsightSuggestion[];
	names: Map<string, string>;
	readOnly: boolean;
	onDone: () => void;
	/** Merge a vanished hold into its posted charge, then remove the hold. */
	onMergeHold?: (candidateId: string) => Promise<boolean>;
	/** Apply an amount of the card payment to a statement. */
	onApplyStatement?: (
		statementId: string,
		amount: number,
	) => Promise<boolean> | boolean;
	/** Move the payment to another issued statement. */
	onChooseStatement?: (statementId: string) => Promise<boolean> | boolean;
	/** Defer a statement suggestion without changing any statement. */
	onDismissStatement?: () => Promise<boolean> | boolean;
}) {
	const review = useReviewAnalysisFinding();
	const dismiss = useDismissAnalysisFinding();
	const [handled, setHandled] = useState<string[]>([]);
	const [phase, setPhase] = useState<"question" | "details">("question");
	const [durationCount, setDurationCount] = useState("");
	const [durationUnit, setDurationUnit] = useState<"weeks" | "months">(
		"months",
	);
	const [error, setError] = useState<string | null>(null);
	const [holdCandidateId, setHoldCandidateId] = useState("");
	const [holdSaving, setHoldSaving] = useState(false);
	const [holdError, setHoldError] = useState<string | null>(null);
	const [ruleDialog, setRuleDialog] = useState<"new" | "existing" | null>(null);
	// The forecast create dialog and the inline link view are keyed by
	// finding id so acceptance can refresh the queue without unmounting
	// either. Preview data follows the id, never a stale anchor object.
	const [dialogFinding, setDialogFinding] = useState<{
		id: string;
		title: string;
	} | null>(null);
	const createButtonRef = useRef<HTMLButtonElement>(null);
	const linkButtonRef = useRef<HTMLButtonElement>(null);
	const doneButtonRef = useRef<HTMLButtonElement>(null);
	const durationRef = useRef<HTMLInputElement>(null);
	// Focus to restore once the question view commits after a rule view
	// closes. Applied in an effect below, not requestAnimationFrame: the
	// closing view unmounts the focused button, the hosting sheet's
	// focus management then claims the popup, and a frame callback can
	// lose that race (or fire before the new buttons mount).
	const pendingFocusRef = useRef<"new" | "existing" | null>(null);

	const open = suggestions.filter(
		(suggestion) => !handled.includes(suggestionKey(suggestion)),
	);
	const active = open[0] ?? null;
	const activeKey = active ? suggestionKey(active) : null;

	// Reset the step when the queue head changes. The link view stays
	// mounted across the refetch boundary via dialogFinding.
	useEffect(() => {
		// oxlint-disable-next-line react/set-state-in-effect -- keyed reset of the step state when the queue head changes; the link view intentionally stays mounted.
		setPhase(
			active?.kind === "bnpl" && active.finding.review?.decision
				? "details"
				: "question",
		);
		setError(null);
		setDurationCount("");
		setDurationUnit("months");
		setHoldCandidateId(
			active?.kind === "hold"
				? (active.candidates[0]?.transactionId ?? "")
				: "",
		);
		setHoldError(null);
		// Keyed reset: re-run only when the queue head changes.
		// eslint-disable-next-line react-hooks/exhaustive-deps
	}, [activeKey]);

	useEffect(() => {
		if (phase === "details" && active?.kind === "bnpl")
			durationRef.current?.focus();
	}, [phase, active]);

	const markHandled = (suggestion: InsightSuggestion) => {
		setHandled((previous) => [...previous, suggestionKey(suggestion)]);
		setPhase("question");
		setError(null);
		setDurationCount("");
		setDurationUnit("months");
		setRuleDialog(null);
		setDialogFinding(null);
		setHoldCandidateId("");
		setHoldError(null);
	};

	// A statement match leaves the queue only when the server confirms the
	// change. An exact remaining-balance match stays a question until the
	// owner applies an amount explicitly.
	const applyStatement = async (statementId: string, amount: number) => {
		if (!onApplyStatement || active?.kind !== "statement") return false;
		const ok = await onApplyStatement(statementId, amount);
		if (ok) markHandled(active);
		return ok;
	};
	const chooseStatement = async (statementId: string) => {
		if (!onChooseStatement) return false;
		return onChooseStatement(statementId);
	};
	const dismissStatement = async () => {
		if (!onDismissStatement || active?.kind !== "statement") return false;
		const ok = await onDismissStatement();
		if (ok) markHandled(active);
		return ok;
	};
	// Derived from the live queue only; the panel-level rules below stay
	// mounted by id.
	const shown: InsightSuggestion | null = active;
	const closeRuleDialog = (kind: "new" | "existing") => {
		pendingFocusRef.current = kind;
		setRuleDialog(null);
		setDialogFinding(null);
	};

	// Restore focus after the view swap commits, when the invoking
	// button (or the Done fallback) is mounted again. Fall back only
	// when the target ref itself is unset: focus() returns undefined,
	// so chaining with ?? would always evaluate the fallback.
	useEffect(() => {
		const pending = pendingFocusRef.current;
		if (!pending || ruleDialog) return;
		pendingFocusRef.current = null;
		const target = pending === "new" ? createButtonRef : linkButtonRef;
		(target.current ?? doneButtonRef.current)?.focus();
	}, [ruleDialog]);
	const newScheduleDialog = (
		<>
			{ruleDialog === "new" && dialogFinding && (
				<NewScheduleDialog
					key={dialogFinding.id}
					findingId={dialogFinding.id}
					title={dialogFinding.title}
					readOnly={readOnly}
					eyebrow={FORECAST_SCHEDULE_EYEBROW}
					onClose={() => closeRuleDialog("new")}
				/>
			)}
		</>
	);

	// Link to an existing schedule swaps the panel content instead of
	// opening a dialog over this sheet. Rendered ahead of every queue
	// branch so it stays mounted, keyed by finding id, even when a
	// refresh changes or removes the active suggestion.
	if (ruleDialog === "existing" && dialogFinding) {
		return (
			<ExistingScheduleLink
				key={dialogFinding.id}
				findingId={dialogFinding.id}
				title={dialogFinding.title}
				names={names}
				readOnly={readOnly}
				heading={FORECAST_SCHEDULE_LINK_HEADING}
				onClose={() => closeRuleDialog("existing")}
			/>
		);
	}

	if (!shown) {
		return (
			<>
				<Empty aria-live="polite">
					<EmptyHeader>
						<EmptyMedia variant="icon">
							<Check aria-hidden="true" />
						</EmptyMedia>
						<EmptyTitle>All caught up</EmptyTitle>
					</EmptyHeader>
					<EmptyContent>
						<Button
							ref={doneButtonRef}
							type="button"
							variant="default"
							onClick={onDone}
						>
							Done
						</Button>
					</EmptyContent>
				</Empty>
				{newScheduleDialog}
			</>
		);
	}

	if (shown.kind === "statement") {
		const done = handled.filter((key) =>
			suggestions.some((item) => suggestionKey(item) === key),
		).length;
		return (
			<>
				<StatementPaymentSuggestionView
					key={shown.match.statementId}
					suggestion={shown.match}
					position={done + 1}
					total={Math.max(done + open.length, 1)}
					readOnly={readOnly}
					busy={review.isPending || dismiss.isPending}
					error={error}
					onApply={applyStatement}
					onChooseStatement={onChooseStatement ? chooseStatement : undefined}
					onDismiss={onDismissStatement ? dismissStatement : undefined}
					onError={setError}
				/>
				{newScheduleDialog}
			</>
		);
	}

	const busy = review.isPending || dismiss.isPending || holdSaving;
	const isBnpl = shown.kind === "bnpl";
	const isHold = shown.kind === "hold";
	const holdPending = shown.kind === "hold" && shown.holdRow.pending === true;
	const Icon = isHold ? Link2 : isBnpl ? Wallet : Repeat;
	const doneCount = handled.filter((key) =>
		suggestions.some((item) => suggestionKey(item) === key),
	).length;
	const dotCount = Math.max(doneCount + open.length, 1);
	const litCount = open.length === 0 ? dotCount : doneCount + 1;
	const position = doneCount + 1;
	const total = Math.max(doneCount + open.length, 1);
	const shownPosition = Math.min(position, total);
	const kicker = isHold
		? `${holdPending ? "Pending hold" : "Vanished hold"} · ${shownPosition} of ${total}`
		: isBnpl
			? `Payment plan · ${shownPosition} of ${total}`
			: `Repeating payment · ${shownPosition} of ${total}`;
	const question = isHold
		? "Did this hold post as one of these charges?"
		: isBnpl
			? `Is this a buy now, pay later payment from ${providerLabel(shown.finding.provider)}?`
			: "Add this repeating payment to your forecast?";
	const findingId =
		shown.kind === "bnpl"
			? shown.finding.id
			: shown.kind === "recurring"
				? shown.pattern.anchor.id
				: "";
	const runId =
		shown.kind === "bnpl"
			? shown.finding.runId
			: shown.kind === "recurring"
				? shown.pattern.anchor.runId
				: "";
	const revision =
		shown.kind === "bnpl"
			? shown.finding.feedbackRevision
			: shown.kind === "recurring"
				? shown.pattern.anchor.feedbackRevision
				: 0;
	const detailsPattern = shown.kind === "recurring" ? shown.pattern : null;
	const patternTitleText = detailsPattern
		? patternTitle(detailsPattern, names)
		: (dialogFinding?.title ?? "");
	const selectedHold =
		shown.kind === "hold"
			? (shown.candidates.find(
					(candidate) => candidate.transactionId === holdCandidateId,
				) ??
				shown.candidates[0] ??
				null)
			: null;
	const holdCandidateLabel = (value: string | null): string => {
		if (!value) return "Choose the posted charge";
		const candidate =
			shown.kind === "hold"
				? (shown.candidates.find(
						(candidate) => candidate.transactionId === value,
					) ?? null)
				: null;
		if (!candidate) return "Unknown charge";
		return `${candidate.name} — ${money(candidate.amount)} on ${dateLabel(candidate.date, true)}`;
	};
	const movesHoldClaim = Boolean(
		shown.kind === "hold" &&
		shown.holdRow.claimScheduleId &&
		shown.holdRow.claimOccurrenceDate &&
		!selectedHold?.claimScheduleId,
	);
	const holdConflict =
		shown.kind === "hold" && voidMergeConflict(shown.holdRow, selectedHold);

	const answer = (action: "confirm" | "reject") => {
		if (busy || readOnly || isHold) return;
		setError(null);
		review.mutate(
			answerInput({ id: findingId, runId, feedbackRevision: revision }, action),
			{
				onSuccess: () => {
					if (action === "confirm") {
						setPhase("details");
					} else if (active) markHandled(active);
				},
				onError: () => setError("Your answer could not be saved."),
			},
		);
	};

	const snooze = () => {
		if (busy || readOnly) return;
		if (isHold) {
			if (active) markHandled(active);
			return;
		}
		setError(null);
		dismiss.mutate(
			{ id: findingId, dismissed: true },
			{
				onSuccess: () => {
					if (active) markHandled(active);
				},
				onError: () => setError("The suggestion could not be deferred."),
			},
		);
	};

	const mergeHold = async () => {
		if (shown.kind !== "hold" || busy || readOnly) return;
		if (!holdCandidateId || !onMergeHold) {
			setHoldError("Pick the posted charge first.");
			return;
		}
		setHoldError(null);
		setHoldSaving(true);
		const merged = await onMergeHold(holdCandidateId);
		setHoldSaving(false);
		if (merged) markHandled(shown);
		else setHoldError("The hold could not be merged. Try again.");
	};

	const saveDuration = (event?: { preventDefault?: () => void }) => {
		event?.preventDefault?.();
		if (busy || readOnly || isHold) return;
		const count = Number(durationCount);
		if (!Number.isInteger(count) || count < 1 || count > 5200) {
			setError("Check the plan length.");
			return;
		}
		setError(null);
		review.mutate(
			durationInput(
				{ id: findingId, runId, feedbackRevision: revision },
				{ count, unit: durationUnit },
			),
			{
				onSuccess: () => {
					if (active) markHandled(active);
				},
				onError: () =>
					setError("The plan length could not be saved. Try again."),
			},
		);
	};

	return (
		<div aria-live="polite">
			<div className="mb-8 flex gap-2" aria-hidden="true">
				{Array.from({ length: dotCount }, (_, index) => (
					<span
						key={index}
						className={`h-0.5 flex-1 rounded-full ${index < litCount ? "bg-success-text" : "bg-border"}`}
					/>
				))}
			</div>
			<div className="mb-5 grid size-11 place-items-center rounded-xl bg-success-bg text-success-text">
				<Icon size={21} aria-hidden="true" />
			</div>
			<p className="mb-2 type-eyebrow">{kicker}</p>
			<h3 className="m-0 mb-3 text-xl leading-snug font-bold tracking-tight">
				{question}
			</h3>
			<Alert>
				<Info size={15} aria-hidden="true" />
				<AlertDescription>{suggestionEvidence(shown)}</AlertDescription>
			</Alert>

			{shown.kind === "hold" ? (
				<div className="grid gap-3">
					{shown.candidates.length > 1 && (
						<Field>
							<FieldLabel htmlFor="suggestedPostedCharge">Posted as</FieldLabel>
							<Select
								value={holdCandidateId}
								onValueChange={(value) => {
									if (value !== null) setHoldCandidateId(value);
								}}
							>
								<SelectTrigger
									id="suggestedPostedCharge"
									aria-label="Posted as"
								>
									<SelectValue placeholder="Choose the posted charge">
										{(value: string | null) => holdCandidateLabel(value)}
									</SelectValue>
								</SelectTrigger>
								<SelectContent>
									{shown.candidates.map((candidate) => (
										<SelectItem
											key={candidate.transactionId}
											value={candidate.transactionId}
										>
											{candidate.name} — {money(candidate.amount)} on{" "}
											{dateLabel(candidate.date, true)}
										</SelectItem>
									))}
								</SelectContent>
							</Select>
						</Field>
					)}
					{movesHoldClaim && shown.holdRow.claimScheduleId && (
						<p className="m-0 text-xs leading-relaxed text-muted-foreground">
							The posted charge records the occurrence of{" "}
							{names.get(shown.holdRow.claimScheduleId) ?? "its rule"} on{" "}
							{dateLabel(shown.holdRow.claimOccurrenceDate ?? "", true)}.
						</p>
					)}
					{holdConflict && (
						<p className="m-0 text-xs leading-relaxed text-muted-foreground">
							This hold and the posted charge record different occurrences.
							Release one claim before merging so no claim is lost.
						</p>
					)}
					{!movesHoldClaim &&
						!holdConflict &&
						shown.holdRow.claimScheduleId &&
						selectedHold?.claimScheduleId && (
							<p className="m-0 text-xs leading-relaxed text-muted-foreground">
								The posted charge already records an occurrence. Its claim
								stays; this hold's claim is cleared with the hold.
							</p>
						)}
					<p className="m-0 text-xs leading-relaxed text-muted-foreground">
						The posted charge keeps its amount and date.{" "}
						{shown.holdRow.pending
							? "This removes the hold record."
							: "This clears the vanished hold record."}
					</p>
				</div>
			) : phase === "question" && isBnpl ? (
				<div className="grid grid-cols-2 gap-2">
					<Button
						type="button"
						variant="secondary"
						disabled={busy || readOnly}
						onClick={() => answer("reject")}
					>
						<X size={16} aria-hidden="true" /> No
					</Button>
					<Button
						type="button"
						variant="default"
						disabled={busy || readOnly}
						onClick={() => answer("confirm")}
					>
						<Check size={16} aria-hidden="true" /> Yes
					</Button>
				</div>
			) : isBnpl ? (
				<form onSubmit={(event) => saveDuration(event)} className="grid gap-4">
					<div className="grid grid-cols-2 gap-3">
						<Field className="min-w-0">
							<FieldLabel htmlFor="plan-length">Plan length</FieldLabel>
							<Input
								id="plan-length"
								ref={durationRef}
								type="number"
								inputMode="numeric"
								min={1}
								max={5200}
								step={1}
								required
								value={durationCount}
								onChange={(event) => setDurationCount(event.target.value)}
							/>
						</Field>
						<Field>
							<FieldLabel htmlFor="plan-unit">Unit</FieldLabel>
							<Select
								value={durationUnit}
								onValueChange={(value) => {
									if (value === "weeks" || value === "months")
										setDurationUnit(value);
								}}
							>
								<SelectTrigger id="plan-unit" aria-label="Unit">
									<SelectValue>
										{(value: string | null) =>
											value === "weeks"
												? "Weeks"
												: value === "months"
													? "Months"
													: "Unit"
										}
									</SelectValue>
								</SelectTrigger>
								<SelectContent>
									<SelectItem value="weeks">Weeks</SelectItem>
									<SelectItem value="months">Months</SelectItem>
								</SelectContent>
							</Select>
						</Field>
					</div>
					<p className="m-0 text-xs leading-relaxed text-muted-foreground">
						Enter the full plan length. The bank charge alone does not establish
						the total, count, or due dates.
					</p>
				</form>
			) : (
				<div className="grid gap-2">
					<p className="m-0 text-xs leading-relaxed text-muted-foreground">
						Create a forecast schedule or link payments to an existing schedule.
						Saving records your acceptance of the pattern. Recorded payments
						stay unchanged.
					</p>
					<ForecastScheduleButtons
						title={patternTitleText}
						readOnly={readOnly}
						createRef={createButtonRef}
						linkRef={linkButtonRef}
						onCreate={() => {
							if (!detailsPattern) return;
							setDialogFinding({
								id: detailsPattern.anchor.id,
								title: patternTitle(detailsPattern, names),
							});
							setRuleDialog("new");
						}}
						onLink={() => {
							if (!detailsPattern) return;
							setDialogFinding({
								id: detailsPattern.anchor.id,
								title: patternTitle(detailsPattern, names),
							});
							setRuleDialog("existing");
						}}
						after={
							<Button
								type="button"
								variant="secondary"
								size="sm"
								disabled={busy || readOnly}
								onClick={() => answer("reject")}
							>
								Not repeating
							</Button>
						}
					/>
				</div>
			)}

			{(error ??
				holdError ??
				(review.isError || dismiss.isError
					? "Your answer could not be saved."
					: null)) && (
				<FieldError>
					{error ??
						holdError ??
						(review.isError || dismiss.isError
							? "Your answer could not be saved."
							: null)}
				</FieldError>
			)}

			<div className="mt-8 flex flex-wrap items-center justify-between gap-3 border-t border-border pt-4">
				{shown.kind === "hold" ? (
					<>
						<Button
							type="button"
							variant="ghost"
							size="sm"
							disabled={busy || readOnly}
							onClick={snooze}
						>
							Keep hold
						</Button>
						<Button
							type="button"
							variant="default"
							size="sm"
							disabled={busy || readOnly || !selectedHold || holdConflict}
							onClick={() => void mergeHold()}
						>
							{holdSaving ? "Merging…" : "Merge and remove hold"}
						</Button>
					</>
				) : phase === "question" ? (
					<>
						<Button
							type="button"
							variant="ghost"
							size="sm"
							disabled={busy || readOnly}
							onClick={snooze}
						>
							Not now
						</Button>
						<span className="text-xs font-semibold text-muted-foreground">
							{open.length} to review
						</span>
					</>
				) : isBnpl ? (
					<>
						<span className="text-xs font-semibold text-muted-foreground">
							{open.length} to review
						</span>
						<Button
							type="button"
							variant="default"
							size="sm"
							disabled={busy || readOnly || !durationCount}
							onClick={() => saveDuration()}
						>
							{busy ? "Saving…" : "Save"}
						</Button>
					</>
				) : (
					<>
						<Button
							type="button"
							variant="ghost"
							size="sm"
							onClick={() => {
								const advanceId =
									dialogFinding?.id ?? detailsPattern?.anchor.id ?? null;
								if (advanceId)
									setHandled((previous) =>
										previous.includes(advanceId)
											? previous
											: [...previous, advanceId],
									);
								setDialogFinding(null);
								setPhase("question");
								setError(null);
								setRuleDialog(null);
							}}
						>
							Continue
						</Button>
						<span className="text-xs font-semibold text-muted-foreground">
							{open.length} to review
						</span>
					</>
				)}
			</div>

			{newScheduleDialog}
		</div>
	);
}
